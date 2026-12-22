package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"wcp/utils/config"
	"wcp/utils/rtlog"
)

// debugUsage is wcp debug's usage text.
const debugUsage = "usage: wcp set debug <time, e.g. 10m> | wcp get debug | " +
	"wcp clear debug; wcp get log prints the log and wcp send log sends it"

// runDebug handles `wcp debug`: it turns step-by-step timing logs on
// for a while, off, shows the state, or prints the log.
func runDebug(args []string) int {
	path := config.DebugLogPath()
	switch {
	case len(args) == 0:
		if until := rtlog.DebugUntil(); !until.IsZero() {
			fmt.Printf("debug is on until %s; log: %s\n", until.Format("15:04"), path)
		} else {
			fmt.Printf("debug is off; log: %s\n", path)
		}
		return 0
	case args[0] == "off" && len(args) == 1:
		if err := rtlog.SetDebug(time.Time{}); err != nil {
			printError(err.Error())
			return 1
		}
		printInfo("debug off; the log stays at " + path)
		return 0
	case args[0] == "log":
		return runDebugLog(path, args[1:])
	case len(args) == 1:
		return runDebugOn(args[0], path)
	}
	printError(debugUsage)
	return 2
}

// Helpers

// runDebugOn turns debug logging on for the time given, such as 10m.
func runDebugOn(given, path string) int {
	life, err := time.ParseDuration(given)
	if err != nil || life <= 0 || life > rtlog.DebugMax {
		printError("wcp set debug takes a time up to 24h, such as 1m, 10m or 2h; " +
			"got " + given)
		return 2
	}
	until := time.Now().Add(life)
	if err := rtlog.SetDebug(until); err != nil {
		printError(err.Error())
		return 1
	}
	printInfo(fmt.Sprintf("debug on until %s: every wcp command and the hotkey "+
		"daemon log their steps to %s. wcp get log shows them; wcp send log sends them.",
		until.Format("15:04"), path))
	return 0
}

// runDebugLog prints the last 40 (or n) lines of the debug log, and with
// -f keeps printing new ones.
func runDebugLog(path string, args []string) int {
	lines, follow := 40, false
	for _, arg := range args {
		switch n, err := strconv.Atoi(arg); {
		case arg == "-f" || arg == "--follow":
			follow = true
		case err == nil && n > 0:
			lines = n
		default:
			printError(debugUsage)
			return 2
		}
	}
	if _, err := os.Stat(path); err != nil && !follow {
		printInfo("the debug log is empty; turn it on with wcp set debug 10m")
		return 0
	}
	if err := rtlog.Tail(os.Stdout, path, lines, follow); err != nil {
		printError(strings.TrimPrefix(err.Error(), "open "))
		return 1
	}
	return 0
}
