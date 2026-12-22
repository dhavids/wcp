package main

import (
	"fmt"
	"sort"
	"strings"
)

// wcp's help comes from one entry per topic: a kind (inbox, server) or
// a setting (key, hotkey). wcp -h is built from every topic's rows, and
// wcp help <topic> or wcp <kind> -h prints one topic in full, so the
// two can never say different things.

// Help groups, in the order wcp -h prints them.
const (
	groupUsage    = "Usage:"
	groupCommands = "Commands: wcp <action> <kind> [args]; wcp <kind> <action> works too."
	groupSettings = "Settings:"
	groupServer   = "On a server:"
)

// Help layout: rows put their text at helpTextCol, options at
// optionTextCol, and nothing goes past helpWidth.
const (
	helpWidth     = 80
	helpTextCol   = 33
	optionTextCol = 25
)

// helpRow is one line of help: how to type it and what it does.
type helpRow struct {
	group, use, what string
}

// helpTopic is everything wcp says about one kind or setting.
type helpTopic struct {
	name string
	// aliases are other words that find it: a kind's other spellings,
	// and commands that belong to it
	aliases []string
	title   string
	rows    []helpRow
	// more is what the rows have no room for
	more string
	// options are the long names of the shared options it takes
	options []string
}

// helpOption is one shared option.
type helpOption struct {
	short, long, arg, what string
}

// helpOptions are the options the shared parser takes, in wcp -h order.
var helpOptions = []helpOption{
	{"", "--host", "<url>", "talk to this server instead of the stored one"},
	{"-e", "--each", "", "with several files, a code for each, not one zip"},
	{"-p", "--permanent", "", "keep it permanently, as a p code"},
	{"-w", "--share", "", "share it as a public s code with a throwaway key, " +
		"for anyone to fetch for 24h"},
	{"", "--once", "", "a share that works for one download, then is gone"},
	{"-c", "--clipboard", "", "upload the clipboard: text, or an image as " +
		"clipboard.png"},
	{"-k", "--key-len", "<n>", "encryption key length, 12 to 64 (default 12)"},
	{"-l", "--link", "", "print the full URL instead of the short code"},
	{"-f", "--force", "", "upload words that are short or look like a command"},
	{"", "--copy", "", "copy the code even when output is redirected"},
	{"-n", "--no-copy", "", "do not copy the code to the clipboard"},
	{"-o", "--output", "<path>", "save a fetched file at this path (a folder " +
		"keeps its name)"},
	{"-d", "--download-dir", "<dir>", "save a fetched file in this folder " +
		"instead of the download folder (made if missing)"},
	{"-u", "--unzip", "", "extract a fetched .zip into a folder beside it"},
	{"-x", "--to-clipboard", "", "put a code's text or image on the " +
		"clipboard, saving nothing"},
	{"", "--full", "", "with get draft, show all of it, not head and tail"},
	{"-v", "--version", "", "print this build's version"},
	{"-h", "--help", "", "show this help (wcp <kind> -h: that kind's)"},
}

// helpTopics are wcp's help topics, in the order wcp -h prints their rows.
var helpTopics = []helpTopic{
	{
		name: "upload", title: "upload: send a file, text or stdin, get a code",
		rows: []helpRow{
			{groupUsage, "wcp <file>", "upload a file"},
			{groupUsage, "wcp <file|folder>...", "upload several as one zip code " +
				"(-e: a code each)"},
			{groupUsage, "wcp some words here", "upload text"},
			{groupUsage, "echo text | wcp", "upload stdin"},
			{groupUsage, "wcp", "read stdin; use this for multi-line text"},
		},
		more: "Every upload is encrypted and prints a short code, also put on " +
			"the clipboard. Words under 10 characters, or that look like a " +
			"command, need -f.",
		options: []string{"--each", "--permanent", "--share", "--once",
			"--clipboard", "--key-len", "--link", "--force", "--copy",
			"--no-copy", "--host"},
	},
	{
		name: "fetch", aliases: []string{"retrieve"},
		title: "fetch: get what a code holds",
		rows: []helpRow{
			{groupUsage, "wcp <code>", "fetch; falls back to uploading on a miss"},
			{groupUsage, "wcp . <code|url>", "fetch; errors on a miss"},
			{groupUsage, "wcp <code|url> -o <path>", "fetch and save at a path " +
				"(relative to this folder; a folder keeps the name)"},
			{groupUsage, "wcp <user>/<code>", "fetch a code another user holds"},
		},
		more: "Text prints; a file saves in the download folder (wcp get " +
			"download-path) unless -o or -d says where.",
		options: []string{"--output", "--download-dir", "--unzip",
			"--to-clipboard", "--host"},
	},
	{
		name: "codes", aliases: []string{"code", "share"},
		title: "codes: the codes you uploaded",
		rows: []helpRow{
			{groupCommands, "list codes [temp|perm|<day>]", "your codes by day, " +
				"and today's day number"},
			{groupCommands, "rm code <code>... [-y]", "delete your own codes " +
				"(asks first for p codes); wcp rm <code> works too"},
			{groupCommands, "share <code>", "share one of your codes: a new s " +
				"code and key"},
		},
		more: "Temp codes are a day number and letters (1a, 20c) and last as " +
			"many days as the server keeps them; p codes stay; s codes are " +
			"shares anyone can open. list codes all, or range <a>-<b>, shows " +
			"more than the last few days.",
	},
	{
		name: "inbox", aliases: []string{"post"},
		title: "inbox: what other users and request links send you",
		rows: []helpRow{
			{groupCommands, "list inbox", "what others sent you"},
			{groupCommands, "open inbox <n> [-u]", "open one; a file goes in " +
				"<download path>/inbox, or at -o <path> (-u: unzip it)"},
			{groupCommands, "keep inbox <n> [-p]", "move it to a temp (or " +
				"permanent) code"},
			{groupCommands, "rm inbox <n>...", "delete from your inbox"},
			{groupCommands, "post <user> <file|text>", "send to another user's " +
				"inbox, sealed for them"},
		},
		more: "Items are sealed to your inbox key, so only your devices can " +
			"open them; the web page's Inbox shows them too.",
		options: []string{"--output", "--download-dir", "--unzip"},
	},
	{
		name: "requests", aliases: []string{"request"},
		title: "requests: links that let anyone send you files",
		rows: []helpRow{
			{groupCommands, "add request [--note <text>] [--expires 24h] " +
				"[--max 100mb]", "a one-time link anyone can use to send files " +
				"to your inbox, without a login"},
			{groupCommands, "list requests", "your open links"},
			{groupCommands, "rm request <code>", "close a link"},
		},
		more: "A link closes when its upload arrives. --expires takes hours or " +
			"days (24h, 7d); --max caps the upload's size.",
	},
	{
		name: "hosts", aliases: []string{"host", "join", "switch", "leave",
			"invite"},
		title: "hosts: the servers this device is signed in to",
		rows: []helpRow{
			{groupCommands, "add host <line>", "sign this device in with a join " +
				"line (wcp join <line> works too)"},
			{groupCommands, "list hosts", "the servers this device is signed in to"},
			{groupCommands, "switch <n|name|url>", "use another of them (hotkeys " +
				"follow)"},
			{groupCommands, "leave [n|name|url]", "sign this device out of one"},
			{groupCommands, "invite [--web] [--expires 2h]", "a join line for " +
				"another of your devices, or a link that signs a browser in " +
				"(works once, for 30 minutes or --expires, up to 24h)"},
			{groupSettings, "set host <url> | get host | clear host", "the " +
				"server this device talks to"},
		},
	},
	{
		name:  "draft",
		title: "draft: text gathered on this device, to upload as one",
		rows: []helpRow{
			{groupCommands, "add draft <text>", "add text (or stdin, or the " +
				"clipboard) to your draft"},
			{groupCommands, "get draft [--full]", "show it"},
			{groupCommands, "send draft | clear draft", "upload it as one code, " +
				"or empty it"},
		},
		options: []string{"--full"},
	},
	{
		name: "buffer", aliases: []string{"wcpc", "wcpp", "wcpv"},
		title: "buffer: one slot on your server that your devices share",
		rows: []helpRow{
			{groupUsage, "wcpc [<file>]", "push the clipboard (text or an " +
				"image), or a file, to your buffer"},
			{groupUsage, "wcpp | wcpv [<n> | <code>]", "pull the buffer, an " +
				"older push (2 to 5, or b2 to b5) or a code; wcpv puts text " +
				"and images on the clipboard"},
			{groupCommands, "send buffer [<file>]", "the same as wcpc"},
			{groupCommands, "get buffer [<n> | <code>]", "the same as wcpp"},
		},
		more: "The four pushes before the newest stay as b2 to b5. The " +
			"hotkeys (wcp help hotkey) push and pull it too.",
		options: []string{"--output", "--download-dir", "--host"},
	},
	{
		name:  "queue",
		title: "queue: uploads waiting for a server that didn't answer",
		rows: []helpRow{
			{groupCommands, "list queue", "uploads waiting for an unreachable " +
				"server"},
			{groupCommands, "send queue | drop queue <n|all>", "retry them now, " +
				"or give up on them"},
		},
		more: "wcp retries the queue by itself each time it runs.",
	},
	{
		name: "debug", aliases: []string{"log"},
		title: "debug: logs to see what wcp did and how long it took",
		rows: []helpRow{
			{groupCommands, "set debug <time> | clear debug", "log each " +
				"command's steps with their times for a while (e.g. 10m, at " +
				"most 24h); get debug says whether it is on"},
			{groupCommands, "get log [n] [-f]", "print the debug log (-f keeps " +
				"printing)"},
			{groupCommands, "send log [-1 | all]", "send the debug log (-1: the " +
				"older one; all: every wcp log, zipped) as a temp code"},
		},
		more: "The log keeps times, sizes and the shape of each request; " +
			"codes and keys are left out.",
	},
	{
		name: "update", aliases: []string{"uninstall", "stop"},
		title: "update: keep wcp current, stop it, or remove it",
		rows: []helpRow{
			{groupCommands, "update [beta]", "self-update to the latest release " +
				"(beta: the newest test build); from a repo clone (./wcp " +
				"update), copies this build instead"},
			{groupCommands, "uninstall", "remove wcp and the wcpc/wcpp/wcpv " +
				"aliases"},
			{groupCommands, "stop [client]", "stop the hotkey daemon; stop alone " +
				"also stops this machine's server"},
		},
		more: "wcp update leaves an installed server alone: it has its own " +
			"copy, moved by wcp update server.",
	},
	{
		name:  "key",
		title: "key: the key that encrypts your uploads",
		rows: []helpRow{
			{groupSettings, "set key [<key>]", "store a key (20+ characters); " +
				"with none, make one"},
			{groupSettings, "get key | clear key", "print or forget it"},
		},
		more: "Every device you use needs the same key; a join line carries it.",
	},
	{
		name: "user", aliases: []string{"users"},
		title: "user: the name this device uploads as",
		rows: []helpRow{
			{groupSettings, "set user <name>", "store a username, checked " +
				"against the server once a token is set too"},
			{groupSettings, "get user | clear user", "print or forget it"},
		},
		more: "A join line sets it. On a server, wcp add user <name> creates " +
			"one and wcp list users lists them (wcp help server).",
	},
	{
		name:  "token",
		title: "token: this device's access token for the server",
		rows: []helpRow{
			{groupSettings, "set token <token>", "store the server access token " +
				"(a join line sets it); checked like set user"},
			{groupSettings, "get token | clear token", "print or forget it"},
		},
	},
	{
		name:  "keychain",
		title: "keychain: keep the token and key sealed by the OS",
		rows: []helpRow{
			{groupSettings, "set keychain on|off", "seal the token and key with " +
				"the OS keychain (off by default; needs your desktop session, " +
				"so not for SSH-only machines)"},
			{groupSettings, "get keychain", "say whether it is on"},
		},
	},
	{
		name:  "download-path",
		title: "download-path: where fetched files are saved",
		rows: []helpRow{
			{groupSettings, "set download-path <dir>", "always save fetched files " +
				"here"},
			{groupSettings, "get download-path", "print it (or the default)"},
			{groupSettings, "clear download-path", "back to the default"},
		},
		more: "The default is your Downloads folder, else ~/wcp. Inbox files go " +
			"in its inbox folder; -o and -d choose another place for one fetch.",
	},
	{
		name:  "hotkey",
		title: "hotkey: global keys that push and pull the buffer",
		rows: []helpRow{
			{groupSettings, "set hotkey copy|clip|paste on [combo]", "enable one " +
				"(defaults: copy ctrl+alt+c, clip ctrl+alt+b, paste ctrl+alt+v)"},
			{groupSettings, "set hotkey copy|clip|paste|all off", "disable one, " +
				"or all (all on enables all three)"},
			{groupSettings, "get hotkey | clear hotkey", "each one's state and " +
				"combo, or reset every combo"},
		},
		more: "copy copies the selection and pushes it to the buffer, clip " +
			"pushes the clipboard as it is, paste pulls the buffer onto the " +
			"clipboard. A combo another action holds is refused.",
	},
	{
		name:  "history",
		title: "history: the commands wcp ran",
		rows: []helpRow{
			{groupSettings, "get history [n]", "the last n commands (default 5)"},
		},
	},
	{
		name:  "server",
		title: "server: run a wcp server on this machine",
		rows: []helpRow{
			{groupServer, "setup server [-d] [--host <ip>] [--port N]", "host a " +
				"server on this machine's tailnet IP, or on --host; -d keeps it " +
				"running and starts it with the machine (wcp setup server -h " +
				"lists every option)"},
			{groupServer, "rm server [--purge-data]", "stop it starting with the " +
				"machine (the data stays unless --purge-data)"},
			{groupServer, "get server", "the server installed here: what it " +
				"runs, its version, and whether it answers"},
			{groupServer, "start | stop | restart server", "start, stop or restart " +
				"it (says the sudo or admin-shell command when it needs one)"},
			{groupServer, "update server [beta] [--force]", "move it to this " +
				"wcp's version (beta: allow a test build)"},
			{groupServer, "add user <name> [--login]", "create a user, print a " +
				"join line (--host <url>: the address in it)"},
			{groupServer, "list users", "the server's users"},
		},
		more: "Here -d means keep running, and --host is the address to listen " +
			"on. Run as root on Linux, setup server makes the system server, " +
			"with --public-host for a Cloudflare Tunnel. The server keeps its " +
			"own copy of wcp, so wcp update leaves it be.",
	},
	{
		name:  "admin",
		title: "admin: manage the server installed on this machine",
		rows: []helpRow{
			{groupServer, "admin " + strings.Join(adminCommands, "|"),
				"manage it (wcp help admin)"},
		},
		more: adminUsage,
	},
}

// Public functions

// Usage returns wcp -h's text, built from every topic.
func Usage() string {
	var b strings.Builder
	b.WriteString("wcp - send files, text and stdin between machines with a " +
		"short code;\nalso a clipboard across machines (wcpc/wcpp/wcpv).\n")
	for _, group := range []string{groupUsage, groupCommands, groupSettings,
		groupServer} {
		b.WriteString("\n" + group + "\n")
		for _, topic := range helpTopics {
			b.WriteString(formatRows(topic.rows, group))
		}
	}
	b.WriteString("\nOptions:\n")
	for _, option := range helpOptions {
		b.WriteString(formatOption(option))
	}
	names := make([]string, len(helpTopics))
	for i, topic := range helpTopics {
		names[i] = topic.name
	}
	b.WriteString("\nMore on one (wcp help <topic>, or wcp <kind> -h):\n")
	b.WriteString(indent(wrap(strings.Join(names, ", "), helpWidth-2), "  "))
	b.WriteString("\nEnv: WCP_KEY_LEN, WCP_NO_COPY=1\n")
	return b.String()
}

// TopicHelp returns one topic's full help.
func TopicHelp(topic *helpTopic) string {
	var b strings.Builder
	b.WriteString(topic.title + "\n\n")
	b.WriteString(formatRows(topic.rows, ""))
	if topic.more != "" {
		more := topic.more
		if !strings.Contains(more, "\n") {
			more = wrap(more, helpWidth)
		}
		b.WriteString("\n" + strings.TrimRight(more, "\n") + "\n")
	}
	if len(topic.options) > 0 {
		b.WriteString("\nOptions:\n")
		for _, long := range topic.options {
			if option := findOption(long); option != nil {
				b.WriteString(formatOption(*option))
			}
		}
	}
	return b.String()
}

// Helpers

// runHelp handles `wcp help [<topic> | all]`.
func runHelp(args []string) int {
	switch {
	case len(args) == 0:
		fmt.Print(Usage())
		return 0
	case len(args) == 1 && args[0] == "all":
		for i := range helpTopics {
			if i > 0 {
				fmt.Println()
			}
			fmt.Print(TopicHelp(&helpTopics[i]))
		}
		return 0
	case len(args) == 1:
		if topic := findTopic(args[0]); topic != nil {
			fmt.Print(TopicHelp(topic))
			return 0
		}
	}
	printError("no help on " + strings.Join(args, " ") + " - wcp -h lists the " +
		"topics")
	return 2
}

// helpAsked reports whether args ask for help with -h or --help, and
// prints it: the topic its words name, or wcp -h. wcp setup server -h
// is left to setup, which lists its own options.
func helpAsked(args []string) bool {
	var words []string
	asked := false
	for _, arg := range args {
		if arg == "--" {
			break
		}
		switch {
		case arg == "-h" || arg == "--help":
			asked = true
		case !strings.HasPrefix(arg, "-"):
			words = append(words, arg)
		}
	}
	if !asked {
		return false
	}
	if len(words) >= 2 && words[0] == "setup" && words[1] == "server" {
		return false
	}
	if topic := topicFor(words); topic != nil {
		fmt.Print(TopicHelp(topic))
	} else {
		fmt.Print(Usage())
	}
	return true
}

// topicFor picks the topic words are about: a kind or setting among
// them first (open inbox is about inbox), else any word with a topic.
func topicFor(words []string) *helpTopic {
	for _, word := range words {
		if kindNames[word] != "" || verbTargets[word] || word == "history" {
			if topic := findTopic(word); topic != nil {
				return topic
			}
		}
	}
	for _, word := range words {
		if topic := findTopic(word); topic != nil {
			return topic
		}
	}
	return nil
}

// findTopic returns the topic named name, or nil.
func findTopic(name string) *helpTopic {
	for i := range helpTopics {
		topic := &helpTopics[i]
		if topic.name == name {
			return topic
		}
		for _, alias := range topic.aliases {
			if alias == name {
				return topic
			}
		}
	}
	return nil
}

// findOption returns the option whose long name is long, or nil.
func findOption(long string) *helpOption {
	for i := range helpOptions {
		if helpOptions[i].long == long {
			return &helpOptions[i]
		}
	}
	return nil
}

// formatRows lays out rows of group (every row for ""), the text
// wrapped at helpTextCol.
func formatRows(rows []helpRow, group string) string {
	var b strings.Builder
	for _, row := range rows {
		if group != "" && row.group != group {
			continue
		}
		b.WriteString(layout("  "+row.use, row.what, helpTextCol))
	}
	return b.String()
}

// formatOption lays out one option, its text wrapped at optionTextCol.
func formatOption(option helpOption) string {
	names := "      " + option.long
	if option.short != "" {
		names = "  " + option.short + ", " + option.long
	}
	if option.arg != "" {
		names += " " + option.arg
	}
	return layout(names, option.what, optionTextCol)
}

// layout puts text beside left from column col, wrapped; a left too
// wide for that gets the text on the lines below it.
func layout(left, text string, col int) string {
	lines := strings.Split(wrap(text, helpWidth-col), "\n")
	pad := strings.Repeat(" ", col)
	var b strings.Builder
	if len(left) < col-1 {
		b.WriteString(left + pad[len(left):] + lines[0] + "\n")
		lines = lines[1:]
	} else {
		b.WriteString(left + "\n")
	}
	for _, line := range lines {
		if line != "" {
			b.WriteString(pad + line + "\n")
		}
	}
	return b.String()
}

// wrap breaks text into lines of at most width characters at spaces.
func wrap(text string, width int) string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		switch {
		case line == "":
			line = word
		case len(line)+1+len(word) > width:
			lines = append(lines, line)
			line = word
		default:
			line += " " + word
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n") + "\n"
}

// indent puts prefix before every line of text.
func indent(text, prefix string) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i := range lines {
		lines[i] = prefix + lines[i]
	}
	return strings.Join(lines, "\n") + "\n"
}

// topicNames lists the topics' names and aliases, sorted, for tests and
// messages.
func topicNames() []string {
	var names []string
	for _, topic := range helpTopics {
		names = append(names, topic.name)
		names = append(names, topic.aliases...)
	}
	sort.Strings(names)
	return names
}
