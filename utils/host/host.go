// Package host is wcp-host's HTTP backend and admin tool: the server
// binary and `wcp admin` run it, and so can the client binary itself.
package host

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"wcp/utils/config"
	"wcp/utils/index"
	"wcp/utils/rtlog"
)

// defaultDataDir is where per-user indexes and blobs live absent a
// `-data-dir` override — a plain directory on the box in bare-metal
// mode, a volume mount point in Docker mode (see scratch.md's Server
// install & setup section).
const defaultDataDir = "/var/lib/wcp"

// version is the calling binary's release tag, set by Run.
var version = "dev"

// Public functions

// Run dispatches to the admin subcommands `wcp admin` calls, or
// starts the HTTP server by default. buildVersion is the calling
// binary's release tag.
func Run(args []string, buildVersion string) int {
	version = buildVersion
	if len(args) > 0 {
		switch args[0] {
		case "--add-user":
			return runAddUser(args[1:])
		case "--new-token":
			return runNewToken(args[1:])
		case "--list-users":
			return runListUsers(args[1:])
		case "--set-retention":
			return runSetRetention(args[1:])
		case "--set-quota":
			return runSetQuota(args[1:])
		case "--show-log":
			return runShowLog(args[1:])
		case "--set-routes":
			return runSetRoutes(args[1:])
		case "--set-debug":
			return runSetDebug(args[1:])
		case "--setup":
			return runSetup(args[1:])
		case "--version":
			fmt.Println(version)
			return 0
		case "--help", "-h":
			fmt.Print(helpText())
			return 0
		}
	}
	return runServe(args)
}

// Helpers

// newMux opens the store in dataDir and returns the server's routes,
// behind the limit on failed guesses.
func newMux(dataDir string) (http.Handler, error) {
	store, err := index.NewStore(dataDir)
	if err != nil {
		return nil, err
	}
	a := &api{store: store, dataDir: dataDir, log: openServerLog(dataDir)}
	go flushTalliesEvery(a.log)
	mux := http.NewServeMux()
	a.routes(mux)
	return a.logRequests(a.limitGuesses(mux)), nil
}

// serveHTTP serves mux on ln with limits on idle and slow clients. A
// request's body has no time limit, since a big upload over a slow
// link can take minutes; its headers must arrive within 20 seconds.
func serveHTTP(ln net.Listener, mux http.Handler) error {
	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 20 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
	return server.Serve(ln)
}

// serveFlagSet builds the default (no subcommand) mode's flags —
// shared between runServe, which parses them, and helpText, which
// only reads their names/defaults so the two can never drift apart.
func serveFlagSet() (fs *flag.FlagSet, dataDir, addr *string) {
	fs = flag.NewFlagSet("server", flag.ContinueOnError)
	dataDir = fs.String("data-dir", defaultDataDir, "data directory (indexes + blobs)")
	addr = fs.String("addr", ":8081", "address to listen on")
	return fs, dataDir, addr
}

func runServe(args []string) int {
	fs, dataDir, addr := serveFlagSet()
	if err := fs.Parse(args); err != nil {
		return 2
	}

	if err := LockDataDir(*dataDir, "server on "+*addr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	mux, err := newMux(*dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	ln, err := listenWhenReady(*addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	log.Printf("server: listening on %s (data dir %s)", *addr, *dataDir)
	openServerLog(*dataDir).Event("listening", map[string]any{"addr": *addr})
	flushOnStop(*dataDir)
	if err := serveHTTP(ln, mux); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// runShowLog backs `server --show-log`: prints the request log's last
// lines readably, and with --follow keeps printing new ones.
func runShowLog(args []string) int {
	fs := flag.NewFlagSet("server --show-log", flag.ContinueOnError)
	dataDir := fs.String("data-dir", defaultDataDir, "data directory (indexes + blobs)")
	lines := fs.Int("lines", 20, "how many of the last lines to print")
	follow := fs.Bool("follow", false, "keep printing new lines")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	path := filepath.Join(*dataDir, serverLogName)
	err := rtlog.Tail(os.Stdout, path, *lines, *follow)
	if os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "server: no log yet at %s — it starts with the server\n", path)
		return 1
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// addUserFlagSet builds `--add-user`'s flags — shared with helpText.
func addUserFlagSet() (fs *flag.FlagSet, dataDir *string) {
	fs = flag.NewFlagSet("server --add-user", flag.ContinueOnError)
	dataDir = fs.String("data-dir", defaultDataDir, "data directory (indexes + blobs)")
	return fs, dataDir
}

// runAddUser backs `server --add-user <name>`: creates the user and
// prints their access token. An existing user is refused.
func runAddUser(args []string) int {
	user, store, code := userCommand("--add-user", args)
	if store == nil {
		return code
	}
	if store.HasUser(user) {
		fmt.Fprintf(os.Stderr,
			"server: user %q already exists -- wcp admin reset %s issues a new "+
				"token\n", user, user)
		return 1
	}
	if err := store.CreateUser(user); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("created user %q\n", user)
	return printToken(store.NewToken(user))
}

// runNewToken backs `server --new-token <name>`: replaces an existing
// user's access token and prints the new one.
func runNewToken(args []string) int {
	user, store, code := userCommand("--new-token", args)
	if store == nil {
		return code
	}
	if !store.HasUser(user) {
		fmt.Fprintf(os.Stderr, "server: no user %q -- use --add-user\n", user)
		return 1
	}
	return printToken(store.ResetToken(user))
}

// runListUsers backs `server --list-users`: one line per user with
// their storage use and cap.
func runListUsers(args []string) int {
	fs, dataDir := addUserFlagSet()
	if err := fs.Parse(args); err != nil {
		return 2
	}
	store, err := index.NewStore(*dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	users, err := store.Users()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	window, err := readRetention(*dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	for _, user := range users {
		used, err := store.TotalUsage(user, window, time.Now())
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		quota, err := store.Quota(user)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("%-16s %8.1f MB of %.0f MB\n", user,
			float64(used)/(1<<20), float64(quota)/(1<<20))
	}
	if len(users) == 0 {
		fmt.Println("no users yet")
	}
	return 0
}

// userCommand parses a one-username admin command, returning a nil
// store and the exit code when parsing or validation fails.
func userCommand(name string, args []string) (string, *index.Store, int) {
	fs, dataDir := addUserFlagSet()
	if err := fs.Parse(args); err != nil {
		return "", nil, 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintf(os.Stderr, "server %s needs exactly one username\n", name)
		return "", nil, 1
	}
	user := fs.Arg(0)
	if err := config.ValidateUsername(user); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return "", nil, 1
	}
	store, err := index.NewStore(*dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return "", nil, 1
	}
	return user, store, 0
}

// printToken prints a newly issued token on the "token:" line wcp
// admin reads back.
func printToken(token string, err error) int {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("token: %s\n", token)
	return 0
}

// setRetentionFlagSet builds `--set-retention`'s flags — shared with
// helpText.
func setRetentionFlagSet() (fs *flag.FlagSet, dataDir *string) {
	fs = flag.NewFlagSet("server --set-retention", flag.ContinueOnError)
	dataDir = fs.String("data-dir", defaultDataDir, "data directory (indexes + blobs)")
	return fs, dataDir
}

// runSetRetention backs `server --set-retention <days>` — the
// server-wide temp-index window behind `wcp admin retention`.
func runSetRetention(args []string) int {
	fs, dataDir := setRetentionFlagSet()
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(
			os.Stderr, "server --set-retention needs a number of days, e.g. 1 or 7d",
		)
		return 1
	}

	window, err := parseRetention(fs.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := writeRetention(*dataDir, window); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("temp codes now last %s\n", dayWord(index.RetentionDays(window)))
	return 0
}

// setQuotaFlagSet builds `--set-quota`'s flags — shared with
// helpText.
func setQuotaFlagSet() (fs *flag.FlagSet, dataDir *string) {
	fs = flag.NewFlagSet("server --set-quota", flag.ContinueOnError)
	dataDir = fs.String("data-dir", defaultDataDir, "data directory (indexes + blobs)")
	return fs, dataDir
}

// runSetQuota backs `server --set-quota <user> <size>` — overrides
// one user's total storage cap, raised or lowered, behind `wcp admin
// quota`.
func runSetQuota(args []string) int {
	fs, dataDir := setQuotaFlagSet()
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 2 {
		fmt.Fprintln(
			os.Stderr, "server --set-quota needs a username and a size, e.g. 2gb",
		)
		return 1
	}

	user, sizeArg := fs.Arg(0), fs.Arg(1)
	if err := config.ValidateUsername(user); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	size, err := parseSize(sizeArg)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	store, err := index.NewStore(*dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := store.SetQuota(user, size); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("quota for %q set to %s (%d bytes)\n", user, sizeArg, size)
	return 0
}
