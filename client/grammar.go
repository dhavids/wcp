package main

// wcp's commands read `wcp <action> <kind> [args]`, or `wcp <kind>
// <action> [args]`, the same way round as owrap's. route rewrites them
// into the forms the handlers read, which start with an internal word
// that can't be typed, so only the documented forms reach a handler.

// Internal first words route gives; they can't be typed, so text never
// lands here.
const (
	routeWcpc       = "\x00wcpc"
	routeWcpp       = "\x00wcpp"
	routeDraft      = "\x00draft"
	routeDraftAdd   = "\x00draft-add"
	routeDraftSend  = "\x00draft-send"
	routeDraftClear = "\x00draft-clear"
	routeServer     = "\x00server"
	routeCodes      = "\x00codes"
	routeInbox      = "\x00inbox"
	routeRequest    = "\x00request"
	routeHosts      = "\x00hosts"
	routeQueue      = "\x00queue"
	routeLog        = "\x00log"
	routeDebug      = "\x00debug"
	routeAddUser    = "\x00add-user"
	routeUpdate     = "\x00update"
	routeUninstall  = "\x00uninstall"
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

// route returns the handler form of args; args that are no action and
// kind come back as typed.
func route(args []string) []string {
	if len(args) == 0 {
		return args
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
		return routed
	}
	// wcp user set alice is set user alice; anything else stays as typed
	if isVerbCommand(args) {
		return args
	}
	return typed
}

// routeAction maps one action on one kind to its handler form, or nil
// when route has no such pair.
func routeAction(action, kind string, rest []string) []string {
	with := func(head ...string) []string { return append(head, rest...) }
	switch action + " " + kind {
	case "list code":
		return with(routeCodes)
	case "list ":
		// wcp list [temp|perm|<day>]; other words are text to upload
		if len(rest) == 0 || rest[0] == "temp" || rest[0] == "perm" ||
			isNumber(rest[0]) {
			return with(routeCodes)
		}
	case "list inbox":
		return with(routeInbox)
	case "list request":
		return with(routeRequest, "list")
	case "list host":
		return with(routeHosts)
	case "list queue":
		return with(routeQueue)
	case "list user":
		return with("admin", "users")
	case "rm code":
		return with("rm")
	case "rm inbox":
		return with(routeInbox, "rm")
	case "rm request":
		return with(routeRequest, "rm")
	case "keep inbox":
		return with(routeInbox, "keep")
	case "open inbox":
		if len(rest) > 0 && isNumber(rest[0]) {
			return with(routeInbox)
		}
		return []string{routeInbox, "open"}
	case "add request":
		return with(routeRequest)
	case "add user":
		return with(routeAddUser)
	case "add host":
		return with("join")
	case "add draft":
		return with(routeDraftAdd)
	case "get draft":
		return with(routeDraft)
	case "send draft":
		return with(routeDraftSend)
	case "clear draft":
		return with(routeDraftClear)
	case "send buffer":
		return with(routeWcpc)
	case "get buffer":
		return with(routeWcpp)
	case "get log":
		return with(routeLog)
	case "send log":
		return with(routeLog, "send")
	case "send queue":
		return with(routeQueue, "send")
	case "drop queue":
		return with(routeQueue, "drop")
	case "get debug":
		return with(routeDebug)
	case "set debug":
		return with(routeDebug)
	case "clear debug":
		return with(routeDebug, "off")
	case "get server", "start server", "stop server", "restart server",
		"update server", "setup server", "rm server":
		return with(routeServer, action)
	}
	switch action {
	case "update":
		switch {
		case len(rest) == 0:
			return []string{routeUpdate}
		case len(rest) == 1 && rest[0] == "beta":
			return []string{routeUpdate, "beta"}
		}
	case "uninstall":
		if len(rest) == 0 {
			return []string{routeUninstall}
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
