package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"wcp/utils/config"
)

// Flags holds every parsed command-line option plus the leftover
// positional arguments, mirroring the bash client's global flag set.
type Flags struct {
	Host    string
	Copy    bool
	NoCopy  bool
	OutFile string
	KeyLen  int
	Paste   bool
	Help    bool
	// Each uploads several files as a code each, not one zip
	Each bool
	// Unzip extracts a retrieved .zip into a folder beside it
	Unzip       bool
	Link        bool
	Force       bool
	Accumulate  bool
	Send        bool
	ClearBuffer bool
	Full        bool
	Update      bool
	// Beta takes --update to the newest release, betas included
	Beta      bool
	Version   bool
	Uninstall bool
	// NoStoredKey encrypts with a throwaway key: a share is fetched by
	// others, who never hold the stored key
	NoStoredKey bool
	Permanent   bool
	Share       bool
	// Once makes a share that works for one download
	Once         bool
	DownloadDir  string
	HotkeyDaemon bool
	// ToClipboard is set by wcpv: a received image also goes on the
	// clipboard
	ToClipboard bool
	// CodeToClipboard (-x) puts a retrieved code's content on the
	// clipboard instead of printing or saving it
	CodeToClipboard bool
	Args            []string
}

const usageText = `wcp - web-based sharing of files, text, and stdin via a short code;
also works as a clipboard across machines (wcpc/wcpp/wcpv).

Usage:
  wcp <file>                     upload a file
  wcp <file|folder>...           upload several as one zip code (-e: a code
                                 each)
  wcp some words here            upload text
  echo text | wcp                upload stdin
  wcp                            read stdin; use this for MULTI-LINE text
  wcp <code>                     retrieve; falls back to uploading on a miss
  wcp . <code|url>               retrieve; errors on a miss
  wcp <code|url> -o <path>       retrieve and save at a chosen path (relative
                                 to this folder; a folder keeps the name)
  wcp <user>/<code>              retrieve a wcp-host code someone else holds
  wcpc [<file>]                  push the clipboard (text or an image), or a
                                 file, to your buffer
  wcpp | wcpv [<n> | <code>]     pull the buffer, an older push (2 to 5, or
                                 b2 to b5) or a code; wcpv puts text and
                                 images on the clipboard

Commands: wcp <action> <kind> [args]; wcp <kind> <action> works too.
  list codes [temp|perm|<day>]   your codes by day, and today's day number
  list inbox | requests | hosts | queue
                                 what others sent you, your upload links, the
                                 servers this device is signed in to, uploads
                                 waiting for an unreachable server
  open inbox <n> [-u]            open one thing others sent you (-u: unzip it)
  keep inbox <n> [-p]            move it to a temp (or permanent) code
  rm code <code>... [-y]         delete your own codes (asks first for p
                                 codes); wcp rm <code> works too
  rm inbox <n>... | rm request <code>
                                 delete from your inbox, or close a link
  add request [--note <text>] [--expires 24h] [--max 100mb]
                                 a link anyone can use once to send you
                                 files, without a login; it lands in your inbox
  add host <line>                sign this device in with a join line
                                 (wcp join <line> works too)
  add draft <text>               add text (or stdin, or the clipboard) to your
                                 draft, to upload as one later
  get draft [--full] | send draft | clear draft
                                 show it, upload it as a code, or empty it
  send buffer [<file>]           the same as wcpc
  get buffer [<n> | <code>]      the same as wcpp
  send queue | drop queue <n|all>
                                 retry the waiting uploads now, or give up on them
  set debug <time> | clear debug
                                 log each command's steps with their times
                                 for a while (e.g. 10m, at most 24h); get
                                 debug says whether it is on
  get log [n] [-f]               print the debug log (-f keeps printing)
  send log [-1 | all]            send the debug log (-1: the older one; all:
                                 every wcp log, zipped) as a temp code
  share <code>                   share one of your codes: a new s code and key
  post <user> <file|text>        send to another user's inbox, sealed for them
  switch <n|name|url>            use another server you're signed in to
                                 (hotkeys follow)
  leave [n|name|url]             sign this device out of one
  invite [--web] [--expires 2h]  a join line for another of your devices, or a
                                 link that signs a browser in (works once, for
                                 30 minutes or --expires, up to 24h)
  stop [server|client]           stop this machine's server, hotkey daemon,
                                 or both
  update [beta]                  self-update to the latest release (beta: the
                                 newest test build); from a repo clone
                                 (./wcp update), copies this build instead
  uninstall                      remove wcp and the wcpc/wcpp/wcpv aliases

On a server:
  setup server [-d] [--host <ip>] [--port N]
                                 host a server on this machine's tailnet IP,
                                 or on --host; -d starts it with the machine
                                 (admin shell on Windows, sudo on macOS); as
                                 root on Linux, the system server, with
                                 --public-host for a Cloudflare Tunnel
                                 (wcp setup server -h lists its options)
  rm server [--purge-data]       stop it starting with the machine (the data
                                 stays unless --purge-data)
  get server                     the server installed here: what it runs,
                                 its version, and whether it answers
  start | stop | restart server  start, stop or restart it (says the sudo or
                                 admin-shell command when it needs one)
  update server [beta] [--force] move it to this wcp's version (beta: allow
                                 a test build); it keeps its own copy, so
                                 wcp update leaves it be
  add user <name> [--login]      create a user, print a join line
  list users                     the server's users
  admin users|reset|quota|retention|log   manage it

Options:
      --host <url>       use this wcp-host server instead of the stored one
  -e, --each             with several files, a code for each, not one zip
  -u, --unzip            extract a retrieved .zip into a folder beside it
  -p, --permanent        store permanently on the self-hosted backend
  -w, --share            share on the self-hosted backend as a public s code
                         with a throwaway key, for anyone to fetch for 24h
      --once             a share that works for one download, then is gone
  -c, --clipboard        upload the clipboard: text, or an image as clipboard.png
  -x, --to-clipboard <code>  put a code's text or image on the clipboard,
                         saving nothing
      --copy             copy the code even when output is redirected
  -n, --no-copy          do not copy the code to the clipboard
  -k, --key-len <n>      encryption key length, 12 to 64 (default 12)
  -l, --link             print the full URL instead of the short code
  -f, --force            upload words that are short or look like a command
      --full             with get draft, show all of it, not head and tail
  -v, --version          print this build's version
  -d, --download-dir <dir>  save a retrieved file here instead of the
                         default (created if missing; falls back to the
                         default and prints that path if it can't be
                         created)
  -h, --help             show this help

Settings (no options of their own):
  wcp set key [key]      store a key (20+ chars); with no value, generate one
  wcp get key            print the stored key
  wcp clear key          forget the stored key
  wcp set user <name>    store a username, checked against the configured
                         wcp-host server once a token is set too
  wcp get user           print the stored username
  wcp clear user         forget the stored username
  wcp set host <url>     store the wcp-host server to talk to
  wcp get host           print the stored host
  wcp clear host         forget the stored host
  wcp set token <token>  store the wcp-host access token (wcp join sets
                         it for you); checked like set user
  wcp get token          print the stored token
  wcp clear token        forget the stored token
  wcp set keychain on|off   seal the token and key with the OS keychain
                         (off by default; needs your desktop session, so
                         not for SSH-only machines)
  wcp get keychain       say whether the keychain is on
  wcp set download-path <dir>   always save retrieved files here
  wcp get download-path         print the stored path (or the default)
  wcp clear download-path       forget it, back to the default
  wcp set hotkey copy|clip|paste on [combo]   enable a global hotkey
                         (defaults: copy ctrl+alt+c, clip ctrl+alt+b, paste
                         ctrl+alt+v); copy copies the selection and pushes
                         it to the buffer, clip pushes the clipboard as it
                         is, paste pulls the buffer onto the clipboard
  wcp set hotkey copy|clip|paste off     disable it
  wcp set hotkey all on|off              all three at once
  wcp get hotkey         print each action's on/off state and combo
  wcp clear hotkey       reset every combo to its default
  wcp get history [n]    show the last n logged commands (default 5)

Env: WCP_KEY_LEN, WCP_NO_COPY=1
`

// Public functions

// ParseArgs reads flags out of args, leaving positional arguments in
// Flags.Args. Env var defaults are applied before any flag is read, so a
// flag always wins over its matching env var.
func ParseArgs(args []string) (*Flags, error) {
	f := &Flags{
		NoCopy: os.Getenv("WCP_NO_COPY") == "1",
		KeyLen: envInt("WCP_KEY_LEN", config.DefaultKeyLen),
	}

	i := 0
	for i < len(args) {
		arg := args[i]
		if arg == "--" {
			f.Args = append(f.Args, args[i+1:]...)
			break
		}

		name, inlineVal, hasInline := splitInline(arg)
		next := func() (string, error) {
			if hasInline {
				return inlineVal, nil
			}
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s needs a value", arg)
			}
			i++
			return args[i], nil
		}

		switch name {
		case "--host":
			v, err := next()
			if err != nil {
				return nil, err
			}
			f.Host = v
		case "--copy":
			f.Copy = true
		case "-n", "--no-copy":
			f.NoCopy = true
		case "-o", "--output":
			v, err := next()
			if err != nil {
				return nil, err
			}
			f.OutFile = v
		case "-d", "--download-dir":
			v, err := next()
			if err != nil {
				return nil, err
			}
			f.DownloadDir = v
		case "-k", "--key-len":
			v, err := next()
			if err != nil {
				return nil, err
			}
			n, convErr := strconv.Atoi(v)
			if convErr != nil {
				return nil, fmt.Errorf("--key-len must be a whole number from 12 to 64")
			}
			f.KeyLen = n
		case "-c", "--clipboard":
			f.Paste = true
		case "-x", "--to-clipboard":
			f.CodeToClipboard = true
		case "-h", "--help":
			f.Help = true
		case "-e", "--each":
			f.Each = true
		case "-u", "--unzip":
			f.Unzip = true
		case "-p", "--permanent":
			f.Permanent = true
		case "-w", "--share":
			f.Share = true
		case "--once":
			f.Share, f.Once = true, true
		case "-l", "--link":
			f.Link = true
		case "-f", "--force":
			f.Force = true
		case "-a", "--accumulate":
			f.Accumulate = true
		case "-s", "--send":
			f.Send = true
		case "--clear":
			f.ClearBuffer = true
		case "--full":
			f.Full = true
		case "--update":
			f.Update = true
		case "--beta":
			f.Beta = true
		case "-v", "--version":
			f.Version = true
		case "--uninstall":
			f.Uninstall = true
		case "--hotkey-daemon":
			// Internal: launched by the hotkey daemon's own autostart
			// entry/process spawn, not a user-facing flag (not in Usage).
			f.HotkeyDaemon = true
		default:
			// Text that starts with a dash goes after --
			if len(arg) > 1 && strings.HasPrefix(arg, "-") {
				return nil, fmt.Errorf("%s is not a wcp option (see wcp -h); "+
					"to upload it as text: wcp -- %s", arg, arg)
			}
			f.Args = append(f.Args, arg)
		}
		i++
	}

	return f, nil
}

// Usage returns the help text shown for -h/--help.
func Usage() string {
	return usageText
}

// Helpers

// splitInline splits "--flag=value" into ("--flag", "value", true); any
// other argument comes back as (arg, "", false).
func splitInline(arg string) (name, value string, ok bool) {
	if i := strings.Index(arg, "="); i > 0 && strings.HasPrefix(arg, "-") {
		return arg[:i], arg[i+1:], true
	}
	return arg, "", false
}

func envInt(name string, fallback int) int {
	v := os.Getenv(name)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}
