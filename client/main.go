// Command wcp uploads a file, some text, or stdin, and prints back a
// short code; given a code, it retrieves instead. The same binary also
// answers to wcpc/wcpp/wcpv, chosen by argv[0] — see dispatch.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	"wcp/utils/backend"
	"wcp/utils/clipboard"
	"wcp/utils/host"
	"wcp/utils/rtlog"
)

// minArgTextLen is the shortest text typed as arguments that uploads
// without -f.
const minArgTextLen = 10

// commandWords are wcp's command names, which typed alone or with
// wrong arguments are a mistake rather than text to upload.
var commandWords = map[string]bool{
	"check": true, "serve": true, "add": true, "admin": true, "join": true,
	"invite": true, "stop": true, "help": true, "version": true, "rm": true,
	"hosts": true, "switch": true, "leave": true, "share": true, "queue": true,
	"post": true, "inbox": true, "request": true, "debug": true, "log": true,
	"list": true, "keep": true, "open": true, "send": true, "drop": true,
	"update": true, "uninstall": true, "start": true, "restart": true,
	"setup": true,
}

func main() {
	// The server's own copy of wcp runs it as wcp --server <its flags>
	if len(os.Args) > 1 && os.Args[1] == "--server" {
		os.Exit(host.Run(os.Args[2:], version))
	}
	rc := dispatch(os.Args)
	tellNewInbox()
	os.Exit(rc)
}

// Helpers

// dispatch picks a mode from argv[0]'s basename, the same way
// busybox/toybox multiplex one binary under several names.
func dispatch(args []string) int {
	mode := strings.TrimSuffix(filepath.Base(args[0]), ".exe")
	backend.Agent = "wcp/" + version
	start := time.Now()
	rtlog.Debug("start", "mode", mode, "version", version, "os", runtime.GOOS)
	if !isHotkeyDaemonArgs(args[1:]) && !targetsHotkeyVerb(args[1:]) {
		maybeHealHotkeyDaemon()
		rtlog.Debug("hotkey.heal", "ms", rtlog.Ms(start))
	}
	if len(args) < 2 || args[1] != "queue" {
		queued := time.Now()
		kickQueue()
		rtlog.Debug("queue.kick", "ms", rtlog.Ms(queued))
	}
	switch mode {
	case "wcpc":
		return rtlog.Track(
			entryPoint(), "wcpc", args, func() int { return runWcpc(args[1:]) },
		)
	case "wcpp":
		return rtlog.Track(
			entryPoint(), "wcpp", args, func() int { return runWcpp(args[1:]) },
		)
	case "wcpv":
		return rtlog.Track(
			entryPoint(), "wcpv", args, func() int { return runWcpv(args[1:]) },
		)
	default:
		return runWcp(args[1:])
	}
}

// runWcp is the full CLI's entry point once argv[0] has been resolved to
// the default mode.
func runWcp(args []string) int {
	if helpAsked(args) {
		return 0
	}
	args = route(args)
	if len(args) > 0 {
		switch args[0] {
		case "help":
			return runHelp(args[1:])
		case "version":
			if len(args) == 1 {
				fmt.Println(version)
				return 0
			}
		case routeWcpc:
			return rtlog.Track(
				entryPoint(), "wcpc", args, func() int { return runWcpc(args[1:]) },
			)
		case routeWcpp:
			return rtlog.Track(
				entryPoint(), "wcpp", args, func() int { return runWcpp(args[1:]) },
			)
		case routeDraft:
			full := len(args) > 1 && args[1] == "--full"
			return showBuffer(full)
		case routeDraftAdd, routeDraftSend, routeDraftClear:
			return runDraft(args)
		case routeServer:
			return rtlog.Track(entryPoint(), args[1]+" server", args, func() int {
				return runServer(args[1], args[2:])
			})
		case routeUpdate:
			return rtlog.Track(entryPoint(), "update", args, func() int {
				return doUpdate(len(args) > 1)
			})
		case routeUninstall:
			return rtlog.Track(
				entryPoint(), "uninstall", args, func() int { return doUninstall() },
			)
		case "serve":
			// how an installed per-user server starts; nobody types it
			if len(args) > 1 && args[1] == "--background" {
				return runServe(args[1:])
			}
		case routeAddUser:
			return runAdd(args[1:])
		case "join":
			return runJoin(args[1:])
		case "invite":
			return runInvite(args[1:])
		case "admin":
			return runAdmin(args[1:])
		case "stop":
			return runStop(args[1:])
		case routeQueue:
			return runQueue(args[1:])
		case "post":
			return rtlog.Track(entryPoint(), "post", args, func() int {
				return runPost(args[1:])
			})
		case routeInbox:
			return rtlog.Track(entryPoint(), "inbox", args, func() int {
				return runInbox(args[1:])
			})
		case routeRequest:
			return rtlog.Track(entryPoint(), "request", args, func() int {
				return runRequest(args[1:])
			})
		case routeHosts:
			return runHosts(args[1:])
		case routeDebug:
			return runDebug(args[1:])
		case routeLog:
			return rtlog.Track(entryPoint(), "log", args, func() int {
				return runLog(args[1:])
			})
		case "share":
			return rtlog.Track(entryPoint(), "share", args, func() int {
				return runShare(args[1:])
			})
		case "switch":
			return runSwitch(args[1:])
		case "leave":
			return runLeave(args[1:])
		case "rm":
			return rtlog.Track(entryPoint(), "rm", args, func() int {
				return runRm(args[1:])
			})
		case routeCodes:
			return rtlog.Track(entryPoint(), "check", args, func() int {
				return runCheck(args[1:])
			})
		}
	}
	if isVerbCommand(args) {
		return runVerb(args)
	}

	f, err := ParseArgs(args)
	if err != nil {
		printError(err.Error())
		return 1
	}
	if f.Help {
		fmt.Print(Usage())
		return 0
	}
	if f.Version {
		fmt.Println(version)
		return 0
	}
	if f.HotkeyDaemon {
		return runHotkeyDaemonMode()
	}
	if f.Paste {
		return rtlog.Track(
			entryPoint(), "paste", args, func() int { return runPasteUpload(f) },
		)
	}
	if f.CodeToClipboard {
		if len(f.Args) != 1 {
			printError("-x takes one code to put on the clipboard")
			return 1
		}
		return rtlog.Track(entryPoint(), "to-clipboard", args, func() int {
			return explicitRetrieve(f, f.Args[0], "", "", stdoutSink)
		})
	}

	if len(f.Args) > 0 && f.Args[0] == "." {
		return rtlog.Track(
			entryPoint(), "retrieve", args, func() int { return runExplicitDot(f) },
		)
	}
	if f.OutFile != "" && len(f.Args) == 1 {
		return rtlog.Track(entryPoint(), "retrieve", args, func() int {
			return explicitRetrieve(f, f.Args[0], "", f.OutFile, stdoutSink)
		})
	}
	if len(f.Args) == 1 && !fileExists(f.Args[0]) {
		var handled bool
		rc := rtlog.Track(entryPoint(), "retrieve", args, func() int {
			ok, code := implicitRetrieve(f, f.Args[0], stdoutSink)
			handled = ok
			return code
		})
		if handled {
			return rc
		}
	}

	return rtlog.Track(entryPoint(), "upload", args, func() int { return doUpload(f) })
}

// isHotkeyDaemonArgs reports whether args is the daemon re-exec
// itself — the self-heal check must not run from inside the daemon's
// own process, or it'd just be checking that it's alive from within
// itself.
func isHotkeyDaemonArgs(args []string) bool {
	for _, a := range args {
		if a == "--hotkey-daemon" {
			return true
		}
	}
	return false
}

// targetsHotkeyVerb reports whether args is `get/set/clear hotkey
// ...` — the hotkey subsystem manages its own daemon lifecycle
// directly, so the generic self-heal check skips these to avoid an
// odd restart-then-immediately-reconfigure sequence.
func targetsHotkeyVerb(args []string) bool {
	return len(args) >= 2 && args[1] == "hotkey" &&
		(args[0] == "get" || args[0] == "set" || args[0] == "clear")
}

// runDraft runs add, send or clear draft, whose handler form is one of
// route's draft words and the rest of the command.
func runDraft(args []string) int {
	f, err := ParseArgs(args[1:])
	if err != nil {
		printError(err.Error())
		return 1
	}
	name := "draft-add"
	switch args[0] {
	case routeDraftSend:
		f.Send, name = true, "draft-send"
	case routeDraftClear:
		f.ClearBuffer, name = true, "draft-clear"
	default:
		f.Accumulate = true
	}
	return rtlog.Track(entryPoint(), name, args, func() int {
		return runBufferAction(f, readAllStdin)
	})
}

// runPasteUpload handles -c/--clipboard: upload whatever is on the local
// clipboard right now as a normal upload that prints a code, unlike
// wcpc below, which always targets the wcp-host buffer slot. If that
// clipboard text is itself a path to a real file (e.g. the user
// copied a filepath on purpose), upload the file it names instead of
// the literal path string — that's the documented way to get a file
// into -c/the copy hotkey. A clipboard image goes up as clipboard.png.
func runPasteUpload(f *Flags) int {
	if len(f.Args) > 0 {
		printError("-c/--clipboard takes no arguments (it uploads the clipboard)")
		return 1
	}
	text, err := clipboard.Paste()
	if err != nil || text == "" {
		// No text: a screenshot or copied picture goes up as a PNG file
		image, imageErr := clipboard.PasteImage()
		if len(image) > 0 {
			return uploadBytes(f, image, "clipboard.png")
		}
		if err != nil || errors.Is(imageErr, clipboard.ErrNoTool) {
			printError("-c could not read the clipboard; " + clipboard.Hint())
			return 1
		}
		printError("-c: the clipboard holds no text or image")
		return 1
	}
	if candidate := strings.TrimSpace(text); isUploadableFile(candidate) {
		return uploadFile(f, candidate)
	}
	return uploadStdin(f, strings.NewReader(text))
}

// isUploadableFile reports whether path names a real, regular file —
// used to tell "clipboard holds a filepath" apart from "clipboard
// holds text that happens to contain slashes."
func isUploadableFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// runExplicitDot handles `wcp . <code|url> [key]`, including a key
// carried in a URL fragment (#key).
func runExplicitDot(f *Flags) int {
	rest := f.Args[1:]
	if len(rest) == 0 {
		printError(". needs a code or URL, e.g. wcp . b0ojyr4")
		return 1
	}
	target, key := rest[0], ""
	if len(rest) > 1 {
		key = rest[1]
	}
	if i := strings.Index(target, "#"); i >= 0 {
		key = target[i+1:]
		target = target[:i]
	}
	return explicitRetrieve(f, target, key, f.OutFile, stdoutSink)
}

// doUpload decides, from the positional args alone, whether this is a
// file, stdin, or text upload. Words that together name a file, as an
// unquoted name with spaces splits into, upload that file.
func doUpload(f *Flags) int {
	joined := strings.Join(f.Args, " ")
	switch {
	case len(f.Args) == 0:
		return uploadFromStdin(f)
	case isBundle(f.Args):
		return uploadBundle(f, f.Args)
	case fileExists(joined):
		return uploadFile(f, joined)
	default:
		if looksLikeWcpHostTarget(joined) && !f.Force {
			printMiss(fmt.Sprintf("%q", joined))
			printInfo("To upload it as text: wcp -f " + joined)
			return 1
		}
		if reason := notTextReason(joined); reason != "" && !f.Force {
			printError(reason + ", so it was not uploaded - to upload it as text: wcp -f " +
				joined)
			return 1
		}
		if looksLikeFileName(joined) {
			printWarn(fmt.Sprintf("no file named %q here - uploading it as text", joined))
		}
		if name := cutLinkParam(joined); name != "" {
			printWarn("the link ends in " + name + "= - the shell may have cut " +
				"it at an &; put the whole link in quotes")
		}
		emitted, exitCode := uploadText(f, joined, "")
		if exitCode == 0 {
			printInfo(emitted)
		}
		return exitCode
	}
}

// notTextReason says why words typed as arguments look like a mistake
// rather than text to upload, or "" when they look like text.
func notTextReason(text string) string {
	first, _, _ := strings.Cut(text, " ")
	command := len([]rune(text)) <= maxCommandLen()
	switch {
	case command && (first == "get" || first == "set" || first == "clear"):
		return fmt.Sprintf("%q is not a wcp command (wcp %s takes %s)",
			text, first, verbTargetList())
	case command && commandWords[first] && findTopic(first) != nil:
		return fmt.Sprintf("%q is not a wcp command (wcp help %s)", text,
			findTopic(first).name)
	case command && commandWords[first]:
		return fmt.Sprintf("%q is not a wcp command (see wcp -h)", text)
	case len([]rune(text)) < minArgTextLen:
		return fmt.Sprintf("%q is under %d characters, which is often a typo",
			text, minArgTextLen)
	}
	return ""
}

// cutLinkParam names the last query parameter of text when text is one
// web link that ends in that parameter with no value, as a link typed
// unquoted does when the shell cuts it at an &; "" otherwise.
func cutLinkParam(text string) string {
	link, err := url.Parse(text)
	if err != nil || strings.ContainsAny(text, " \n") ||
		(link.Scheme != "http" && link.Scheme != "https") ||
		!strings.HasSuffix(link.RawQuery, "=") {
		return ""
	}
	params := strings.Split(strings.TrimSuffix(link.RawQuery, "="), "&")
	return params[len(params)-1]
}

// looksLikeFileName reports whether text is one line ending in an
// extension with a letter in it, like "shot 2.png" but not "version 1.2".
func looksLikeFileName(text string) bool {
	ext := strings.TrimPrefix(filepath.Ext(text), ".")
	if strings.ContainsAny(text, "\n") || len(ext) == 0 || len(ext) > 5 {
		return false
	}
	return strings.IndexFunc(ext, unicode.IsLetter) >= 0 &&
		strings.IndexFunc(ext, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}) < 0
}

func uploadFromStdin(f *Flags) int {
	if isTerminal(os.Stdin) {
		printInfo("reading stdin - paste or type, then Ctrl-D to send (Ctrl-C cancels)")
	}
	data, err := readAllStdin()
	if err != nil {
		printError(err.Error())
		return 1
	}
	if len(data) == 0 {
		printError("nothing on stdin - nothing to upload")
		return 1
	}
	return uploadStdin(f, bytes.NewReader(data))
}

// runWcpc reads the local clipboard and pushes it to the configured
// wcp-host server's single buffer slot (unlike -c/--clipboard, a normal
// upload that prints a code).
// wcpp/wcpv (no code) pull this same slot back down on another
// machine.
func runWcpc(args []string) int {
	f, err := ParseArgs(args)
	if err != nil {
		printError(err.Error())
		return 1
	}
	if f.Help {
		fmt.Print(TopicHelp(findTopic("buffer")))
		return 0
	}
	if f.Version {
		fmt.Println(version)
		return 0
	}
	if len(f.Args) > 0 {
		// An unquoted name with spaces arrives as several words
		path := strings.Join(f.Args, " ")
		if !isUploadableFile(path) {
			printError(fmt.Sprintf("wcpc: no file named %q - wcpc alone pushes the "+
				"clipboard, wcpc <file> pushes that file", path))
			return 1
		}
		return pushFileToBuffer(f, path)
	}
	return pushClipboardToWcpHostBuffer(f)
}

// runWcpp pulls the configured wcp-host server's buffer — the
// counterpart to `wcpc`'s push — and prints it to stdout. With a
// number or code, it pulls that instead.
func runWcpp(args []string) int {
	f, err := ParseArgs(args)
	if err != nil {
		printError(err.Error())
		return 1
	}
	if f.Help {
		fmt.Print(TopicHelp(findTopic("buffer")))
		return 0
	}
	if f.Version {
		fmt.Println(version)
		return 0
	}
	if len(f.Args) > 0 && f.Args[0] != "1" {
		return explicitRetrieve(f, bufferCode(f.Args[0]), "", f.OutFile, stdoutSink)
	}
	return retrieveWcpHostBuffer(f, stdoutSink)
}

// runWcpv has two shapes. With a code, it's a normal retrieval, same
// as `wcp <code>`, except a plain-text result goes to the clipboard
// instead of stdout; anything else (a real file, carrying a wcp-name
// header) is saved exactly like `wcp <code>` would. With no code, it
// falls back to pulling the configured wcp-host server's buffer slot,
// same as `wcpp`.
func runWcpv(args []string) int {
	f, err := ParseArgs(args)
	if err != nil {
		printError(err.Error())
		return 1
	}
	f.ToClipboard = true
	if f.Help {
		fmt.Print(TopicHelp(findTopic("buffer")))
		return 0
	}
	if f.Version {
		fmt.Println(version)
		return 0
	}
	if len(f.Args) > 0 && f.Args[0] != "1" {
		return explicitRetrieve(f, bufferCode(f.Args[0]), "", f.OutFile, clipboardSink)
	}
	return retrieveWcpHostBuffer(f, clipboardSink)
}

// bufferCode turns "2" to "5", an older buffer push, into its code b2
// to b5; anything else is returned as given.
func bufferCode(arg string) string {
	if len(arg) == 1 && arg >= "2" && arg <= "5" {
		return "b" + arg
	}
	return arg
}
