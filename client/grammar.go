package main

import (
	"strings"
)

// wcp's commands read `wcp <action> <kind> [args]`, or `wcp <kind>
// <action> [args]`, the same way round as owrap's. route rewrites them
// into the forms the handlers read, which are the older commands; those
// still work for now, and say their new form when used.

// Internal first words route gives the buffer slot's commands, which
// run as wcpc and wcpp rather than through runWcp's own switch; they
// can't be typed, so text never lands here.
const (
	routeWcpc   = "\x00wcpc"
	routeWcpp   = "\x00wcpp"
	routeDraft  = "\x00draft"
	routeServer = "\x00server"
)

// kindNames maps each kind's spellings to the one route uses.
var kindNames = map[string]string{
	"code": "code", "codes": "code",
	"inbox":   "inbox",
	"request": "request", "requests": "request",
	"host": "host", "hosts": "host",
	"queue": "queue",
	"user":  "user", "users": "user",
	"log":    "log",
	"debug":  "debug",
	"draft":  "draft",
	"buffer": "buffer",
	"server": "server",
}

// routeActions are the actions route handles itself; get, set and clear
// on other kinds go on to the identity verbs.
var routeActions = map[string]bool{
	"list": true, "rm": true, "keep": true, "open": true, "add": true,
	"send": true, "get": true, "set": true, "clear": true, "drop": true,
	"start": true, "stop": true, "restart": true, "update": true,
	"setup": true,
}

// route returns the handler form of args, and the new form to suggest
// when args used an old one ("" otherwise).
func route(args []string) (routed []string, newForm string) {
	if len(args) == 0 {
		return args, ""
	}
	typed := args
	// <kind> <action> reads the same as <action> <kind>
	if len(args) >= 2 && kindNames[args[0]] != "" && routeActions[args[1]] {
		args = append([]string{args[1], args[0]}, args[2:]...)
	}
	action, kind, rest := args[0], "", args[1:]
	if len(args) >= 2 {
		kind = kindNames[args[1]]
	}
	if kind != "" {
		rest = args[2:]
	}
	if routed := routeAction(action, kind, rest); routed != nil {
		return routed, ""
	}
	// wcp user set alice is set user alice; anything else stays as typed
	if isVerbCommand(args) {
		return args, ""
	}
	return typed, oldForm(typed)
}

// routeAction maps one action on one kind to its handler form, or nil
// when route has no such pair.
func routeAction(action, kind string, rest []string) []string {
	with := func(head ...string) []string { return append(head, rest...) }
	switch action + " " + kind {
	case "list code":
		return with("check")
	case "list ":
		// wcp list [temp|perm|<day>]; other words are text to upload
		if len(rest) == 0 || rest[0] == "temp" || rest[0] == "perm" ||
			isNumber(rest[0]) {
			return with("check")
		}
	case "list inbox":
		return with("inbox")
	case "list request":
		return with("request", "list")
	case "list host":
		return with("hosts")
	case "list queue":
		return with("queue")
	case "list user":
		return with("admin", "users")
	case "rm code":
		return with("rm")
	case "rm inbox":
		return with("inbox", "rm")
	case "rm request":
		return with("request", "rm")
	case "keep inbox":
		return with("inbox", "keep")
	case "open inbox":
		return with("inbox")
	case "add request":
		return with("request")
	case "add user":
		return with("add")
	case "add host":
		return with("join")
	case "add draft":
		return with("-a")
	case "get draft":
		return with(routeDraft)
	case "send draft":
		return with("-s")
	case "clear draft":
		return with("--clear")
	case "send buffer":
		return with(routeWcpc)
	case "get buffer":
		return with(routeWcpp)
	case "get log":
		return with("log")
	case "send log":
		return with("log", "send")
	case "send queue":
		return with("queue", "send")
	case "drop queue":
		return with("queue", "drop")
	case "get debug":
		return with("debug")
	case "set debug":
		return with("debug")
	case "clear debug":
		return with("debug", "off")
	case "get server", "start server", "stop server", "restart server",
		"update server", "setup server", "rm server":
		return with(routeServer, action)
	}
	switch action {
	case "update":
		switch {
		case len(rest) == 0:
			return []string{"--update"}
		case len(rest) == 1 && rest[0] == "beta":
			return []string{"--update", "--beta"}
		}
	case "uninstall":
		if len(rest) == 0 {
			return []string{"--uninstall"}
		}
	case "switch", "leave":
		// the kind is optional: wcp switch 2, wcp switch host 2
		if kind == "host" {
			return with(action)
		}
	case "share":
		if kind == "code" {
			return with("share")
		}
	}
	return nil
}

// oldForm names the new form of an older command, or "" when args are
// not one.
func oldForm(args []string) string {
	rest := strings.Join(args[1:], " ")
	join := func(words ...string) string {
		return strings.TrimSpace("wcp " + strings.Join(words, " "))
	}
	switch args[0] {
	case "check":
		return join("list codes", rest)
	case "hosts":
		return join("list hosts")
	case "inbox":
		if len(args) == 1 {
			return join("list inbox")
		}
		if isNumber(args[1]) {
			return join("open inbox", rest)
		}
	case "queue":
		if len(args) == 1 {
			return join("list queue")
		}
	case "log":
		if len(args) == 1 || args[1] != "send" {
			return join("get log", rest)
		}
	case "request":
		if len(args) == 1 || strings.HasPrefix(args[1], "-") {
			return join("add request", rest)
		}
	case "debug":
		switch {
		case len(args) == 1:
			return join("get debug")
		case args[1] == "off":
			return join("clear debug")
		case args[1] != "log":
			return join("set debug", rest)
		}
	case "add":
		if len(args) > 1 && !strings.HasPrefix(args[1], "-") {
			return join("add user", rest)
		}
	case "serve":
		return serveForm(args[1:])
	}
	return ""
}

// serveForm names the wcp setup server or wcp rm server form of wcp serve
// with args; "" for the form autostart runs, which nobody types.
func serveForm(args []string) string {
	words := []string{"wcp", "setup", "server"}
	for _, arg := range args {
		switch arg {
		case "--background":
			return ""
		case "--uninstall":
			return "wcp rm server"
		case "--install":
			words = append(words, "-d")
		default:
			words = append(words, arg)
		}
	}
	return strings.Join(words, " ")
}

// flagForm names the new form of an action wcp still takes as a flag,
// or "" for none.
func flagForm(f *Flags) string {
	switch {
	case f.Update && f.Beta:
		return "wcp update beta"
	case f.Update:
		return "wcp update"
	case f.Uninstall:
		return "wcp uninstall"
	case f.ClearBuffer:
		return "wcp clear draft"
	case f.Send:
		return "wcp send draft"
	case f.Accumulate && len(f.Args) == 0:
		return "wcp add draft (with text or stdin), or wcp get draft"
	case f.Accumulate:
		return "wcp add draft " + strings.Join(f.Args, " ")
	}
	return ""
}

// suggestForm tells the person the new form of the command they typed.
func suggestForm(form string) {
	if form != "" {
		printWarn("next time: " + form + " (the old form goes in a later release)")
	}
}

func isNumber(text string) bool {
	if text == "" {
		return false
	}
	for _, r := range text {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// maxCommandLen is the length of wcp's longest command phrase, an action
// and a kind such as "clear download-path". Text that starts with a
// command word but runs longer, like "list of things to buy", is text.
func maxCommandLen() int {
	longest := 0
	for word := range commandWords {
		longest = max(longest, len(word))
	}
	action, kind, target := 0, 0, 0
	for word := range routeActions {
		action = max(action, len(word))
	}
	for word := range kindNames {
		kind = max(kind, len(word))
	}
	// get, set and clear are the verbs verbTargets go with
	for word := range verbTargets {
		target = max(target, len(word))
	}
	return max(longest, action+1+kind, len("clear")+1+target)
}
