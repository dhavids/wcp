package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"wcp/utils/backend"
	"wcp/utils/config"
)

// runCheck handles `wcp check temp|perm [all|range <from>-<to>]` —
// lists a wcp-host index entry per line: code, name (or "text" for a
// text upload), and its upload time.
func runCheck(args []string) int {
	if len(args) == 0 {
		printError("check needs a kind: wcp check temp|perm [all|range <from>-<to>]")
		return 1
	}

	kind, ok := checkKind(args[0])
	if !ok {
		printError(fmt.Sprintf("check's kind must be 'temp' or 'perm', got %q", args[0]))
		return 1
	}
	rest := args[1:]

	mode, from, to, err := checkMode(rest)
	if err != nil {
		printError(err.Error())
		return 1
	}

	host, err := config.ReadStoredHost()
	if err != nil {
		printError(err.Error())
		return 1
	}
	if host == "" {
		printError("no wcp-host endpoint configured — run wcp set host <url> first")
		return 1
	}
	user, token, err := requireStoredLogin()
	if err != nil {
		printError(err.Error())
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), backend.RetrieveMaxTime)
	defer cancel()
	rows, err := backend.CheckWcpHost(ctx, host, user, token, kind, mode, from, to)
	if err != nil {
		printError(err.Error())
		return 1
	}

	printCheckRows(rows)
	return 0
}

// Helpers

func checkKind(arg string) (kind string, ok bool) {
	switch arg {
	case "temp":
		return "temp", true
	case "perm", "permanent":
		return "perm", true
	default:
		return "", false
	}
}

// checkMode parses the optional "all" / "range <from>-<to>" argument
// pair that follows check's kind — bare (no argument) means the
// server's own condensed default view.
func checkMode(rest []string) (mode string, from, to int, err error) {
	if len(rest) == 0 {
		return "default", 0, 0, nil
	}

	switch rest[0] {
	case "all":
		if len(rest) > 1 {
			return "", 0, 0, fmt.Errorf("check all takes no further arguments")
		}
		return "all", 0, 0, nil
	case "range":
		if len(rest) != 2 {
			return "", 0, 0, fmt.Errorf(
				"check range needs one <from>-<to> argument, e.g. 2-10",
			)
		}
		from, to, err := parseRange(rest[1])
		if err != nil {
			return "", 0, 0, err
		}
		return "range", from, to, nil
	default:
		return "", 0, 0, fmt.Errorf(
			"unknown check option %q (want 'all' or 'range')", rest[0],
		)
	}
}

func parseRange(arg string) (from, to int, err error) {
	parts := strings.SplitN(arg, "-", 2)
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("check range wants <from>-<to>, e.g. 2-10")
	}
	from, err1 := strconv.Atoi(parts[0])
	to, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return 0, 0, fmt.Errorf("check range's bounds must be whole numbers")
	}
	return from, to, nil
}

// printCheckRows prints one line per entry — code, name (or "text"
// for a text upload), and its upload time.
func printCheckRows(rows []backend.WcpHostCheckRow) {
	if len(rows) == 0 {
		printInfo("nothing to show")
		return
	}
	for _, row := range rows {
		name := row.Filename
		if name == "" {
			name = "text"
		}
		fmt.Printf(
			"%s\t%s\t%s\n", row.Code, name, row.UploadedAt.Format("2006-01-02 15:04:05"),
		)
	}
}
