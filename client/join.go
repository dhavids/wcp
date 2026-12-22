package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"wcp/utils/backend"
	"wcp/utils/cipher"
	"wcp/utils/config"
	"wcp/utils/host"
)

// joinBundle is what a join line hands a new device: everything it needs
// to act as user on the server.
type joinBundle struct {
	Host  string `json:"host"`
	User  string `json:"user"`
	Token string `json:"token"`
	Key   string `json:"key"`
}

// runAdd handles `wcp add <user> [--port N] [--login] [--host URL]` on
// the server machine: it creates the account in whichever install
// wcp admin finds and prints a join line for the user's first device.
// --login also signs this machine in as that user.
func runAdd(args []string) int {
	args, target, err := parseAdminTarget(args)
	if err != nil {
		printError(err.Error())
		return 2
	}
	usage := "usage: wcp add user <username> [--port N] [--login] [--host <url>]"
	port, login, user := defaultServePort, false, ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--port":
			if i+1 >= len(args) {
				printError("--port needs a value")
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 || n > 65535 {
				printError("--port takes a number from 1 to 65535")
				return 2
			}
			port = n
		case "--login":
			login = true
		default:
			if user != "" || strings.HasPrefix(args[i], "-") {
				printError(usage)
				return 2
			}
			user = args[i]
		}
	}
	if user == "" {
		printError(usage)
		return 2
	}
	if err := config.ValidateUsername(user); err != nil {
		printError(err.Error())
		return 1
	}

	routes := target.routes()
	hostURL := target.joinHost(routes, func() string { return tailnetHostURL(port) })
	if hostURL == "" {
		printError("Tailscale is not up - the join line needs this machine's " +
			"tailnet address, or pass the address devices use with --host")
		return 1
	}
	bundle := joinBundle{Host: hostURL, User: user}

	if bundle.Token, err = target.issueToken(user, true); err != nil {
		printError(err.Error())
		return 1
	}
	if bundle.Key, err = newStoredKey(); err != nil {
		printError(err.Error())
		return 1
	}
	var life time.Duration
	line, err := sealInvite(bundle, func(sealed []byte) (code string, err error) {
		code, life, err = target.storeInvite(hostURL, user, bundle.Token, sealed)
		return code, err
	})
	if err != nil {
		printError(err.Error())
		return 1
	}
	printInfo(fmt.Sprintf("created %s in %s", user, target.label()))
	if login {
		if err := storeLogin(bundle); err != nil {
			printError(err.Error())
			return 1
		}
		printInfo("this machine is signed in as " + user)
	}
	if hostURL == tailnetHostURL(port) && !serverListening(host.TailnetIP(), port) {
		printWarn("no server is answering yet - start it with wcp setup server -d")
	}
	printJoinLine(line, life)
	printTailnetJoinLine(line, hostURL, routes.Tailnet)
	return 0
}

// runJoin handles `wcp join <line>`: it fetches the bundle the line
// names, decrypts it with the line's key and signs this device in.
func runJoin(args []string) int {
	if len(args) != 1 {
		printError("usage: wcp join <host>/<user>/<code>-<key>")
		return 2
	}
	hostURL, user, code, key, err := parseJoinLine(args[0])
	if err != nil {
		printError(err.Error())
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), backend.RetrieveMaxTime)
	defer cancel()
	sealed, err := backend.TakeInvite(ctx, hostURL, user, code)
	if errors.Is(err, backend.ErrNotFound) {
		printError("This join line is no longer valid. Ask for a new one.")
		return 1
	}
	if err != nil {
		printError(err.Error())
		return 1
	}
	plain, err := cipher.Decrypt(string(sealed), key)
	if err != nil {
		printError("could not open the join bundle - the line may be incomplete")
		return 1
	}
	var bundle joinBundle
	if err := json.Unmarshal(plain, &bundle); err != nil || bundle.User != user {
		printError("the join bundle is not valid")
		return 1
	}

	if bundle.Key == "" {
		if bundle.Key, _ = config.ReadStoredKey(); bundle.Key == "" {
			printWarn("this line has no key - run wcp get key on another " +
				"device, then wcp set key <key> here")
		}
	}
	if err := storeLogin(bundle); err != nil {
		printError(err.Error())
		return 1
	}
	printInfo(fmt.Sprintf("signed in as %s on %s", user, bundle.Host))
	if signedInToSeveral() {
		printInfo("Added. wcp list hosts lists your servers.")
	}
	// Ask for the routes where the line itself answered: on a network
	// that blocks the server's public name, the tailnet still works
	refreshRoutes(hostURL, bundle.User, bundle.Token)
	return checkLogin(bundle.User, bundle.Token)
}

// runInvite handles `wcp invite [--web] [--expires <time>]`: it prints
// a join line that signs another device in as this device's user, or
// with --web a link that signs a browser in. A newer invite replaces
// it.
func runInvite(args []string) int {
	web, asked, err := inviteOptions(args)
	if err != nil {
		printError(err.Error())
		return 2
	}
	if _, err := storedWcpHost(&Flags{}); err != nil {
		printError(err.Error())
		return 1
	}
	hostURL := publicWcpHost(&Flags{})
	user, token, err := requireStoredLogin()
	if err != nil {
		printError(err.Error())
		return 1
	}
	key, err := config.ReadStoredKey()
	if err != nil {
		printError(err.Error())
		return 1
	}
	if key == "" {
		printError("this device has no stored key to pass on - run wcp set key first")
		return 1
	}

	// The line names the public address; the request takes the route
	// this device's other requests take
	sendTo, err := resolveWcpHost(&Flags{})
	if err != nil {
		printError(err.Error())
		return 1
	}
	bundle := joinBundle{Host: hostURL, User: user, Token: token, Key: key}
	var life time.Duration
	line, err := sealInvite(bundle, func(sealed []byte) (code string, err error) {
		ctx, cancel := context.WithTimeout(context.Background(), backend.RetrieveMaxTime)
		defer cancel()
		code, life, err = backend.CreateInvite(ctx, sendTo, user, token, sealed, asked)
		return code, err
	})
	if err != nil {
		printError(err.Error())
		return 1
	}
	if asked > life {
		printWarn("the server gave it only " + lifeText(life))
	}
	if web {
		// The browser link puts the code and key after "#", which
		// browsers never send to the server
		code := line[strings.LastIndex(line, "/")+1:]
		printInfo("open in the browser to sign in (works once, for " +
			lifeText(life) + "):")
		fmt.Println(strings.TrimSuffix(hostURL, "/") + "/" + user + "#join=" + code)
		return 0
	}
	printJoinLine(line, life)
	printTailnetJoinLine(line, hostURL, config.ReadStoredRoutes().Tailnet)
	return 0
}

// Helpers

// inviteOptions reads `wcp invite`'s flags; life 0 leaves the server's
// default.
func inviteOptions(args []string) (web bool, life time.Duration, err error) {
	usage := errors.New("usage: wcp invite [--web] [--expires <time, e.g. 2h>]")
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--web":
			web = true
		case args[i] == "--expires" && i+1 < len(args):
			if life, err = parseLife(args[i+1]); err != nil {
				return false, 0, err
			}
			i++
		default:
			return false, 0, usage
		}
	}
	return web, life, nil
}

// lifeText says a join line's life the way people do: "30 minutes",
// "2 hours", "90 minutes".
func lifeText(life time.Duration) string {
	minutes := int(life.Round(time.Minute).Minutes())
	switch {
	case minutes%60 == 0 && minutes > 60:
		return fmt.Sprintf("%d hours", minutes/60)
	case minutes == 60:
		return "1 hour"
	case minutes == 1:
		return "1 minute"
	}
	return fmt.Sprintf("%d minutes", minutes)
}

// sealInvite encrypts bundle with a fresh throwaway key, stores it with
// store (which returns the join code), and returns the join line.
func sealInvite(bundle joinBundle, store func([]byte) (string, error)) (string, error) {
	plain, err := json.Marshal(bundle)
	if err != nil {
		return "", err
	}
	key, err := config.GenKey(config.DefaultKeyLen)
	if err != nil {
		return "", err
	}
	sealed, err := cipher.Encrypt(plain, key)
	if err != nil {
		return "", err
	}
	code, err := store([]byte(sealed))
	if err != nil {
		return "", err
	}
	hostPart := strings.TrimSuffix(strings.TrimPrefix(bundle.Host, "http://"), "/")
	return fmt.Sprintf("%s/%s/%s-%s", hostPart, bundle.User, code, key), nil
}

// parseJoinLine splits <host>/<user>/<code>-<key> into its parts; a host
// without a scheme is plain http, which is what tailnet servers use.
func parseJoinLine(line string) (hostURL, user, code, key string, err error) {
	line = strings.TrimSpace(line)
	parts := strings.Split(line, "/")
	n := len(parts)
	bad := errors.New("not a join line - expected <host>/<user>/<code>-<key>")
	if n < 3 {
		return "", "", "", "", bad
	}
	code, key, ok := strings.Cut(parts[n-1], "-")
	if !ok || code == "" || key == "" || parts[n-2] == "" {
		return "", "", "", "", bad
	}
	hostURL = strings.Join(parts[:n-2], "/")
	if !strings.Contains(hostURL, "://") {
		hostURL = "http://" + hostURL
	}
	return hostURL, parts[n-2], code, key, nil
}

// storeLogin saves bundle as this device's host, user, token and key.
func storeLogin(bundle joinBundle) error {
	// Keep the login being replaced as its own saved server
	if err := config.SaveActiveProfile(); err != nil {
		return err
	}
	if err := config.WriteStoredHost(bundle.Host); err != nil {
		return err
	}
	if err := config.WriteStoredUser(bundle.User); err != nil {
		return err
	}
	if err := config.WriteStoredToken(bundle.Token); err != nil {
		return err
	}
	if bundle.Key == "" {
		os.Remove(config.KeyPath())
	} else if err := config.WriteStoredKey(bundle.Key); err != nil {
		return err
	}
	// The new server reports its own routes once signed in
	if err := config.DeleteStoredRoutes(); err != nil {
		return err
	}
	_, err := config.AddActiveProfile()
	return err
}

// serverListening reports whether something accepts connections on
// ip:port.
func serverListening(ip string, port int) bool {
	addr := net.JoinHostPort(ip, strconv.Itoa(port))
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func printJoinLine(line string, life time.Duration) {
	printInfo("on the device to sign in (works once, for " + lifeText(life) + "):")
	fmt.Println("wcp join " + line)
}

// printTailnetJoinLine prints line again by the server's tailnet route,
// for a device on a network that blocks the public name; the code is
// the same, so either line works once.
func printTailnetJoinLine(line, hostURL, tailnet string) {
	if tailnet == "" || tailnet == hostURL {
		return
	}
	hostPart := strings.TrimSuffix(strings.TrimPrefix(hostURL, "http://"), "/")
	tailPart := strings.TrimSuffix(strings.TrimPrefix(tailnet, "http://"), "/")
	printInfo("or over the tailnet:")
	fmt.Println("wcp join " + tailPart + strings.TrimPrefix(line, hostPart))
}
