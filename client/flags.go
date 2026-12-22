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
	Unzip bool
	Link  bool
	Force bool
	// Accumulate, Send and ClearBuffer are add, send and clear draft,
	// set by runDraft rather than typed
	Accumulate  bool
	Send        bool
	ClearBuffer bool
	Full        bool
	Version     bool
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
		case "--full":
			f.Full = true
		case "-v", "--version":
			f.Version = true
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
