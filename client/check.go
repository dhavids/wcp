package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"wcp/utils/backend"
	"wcp/utils/code"
	"wcp/utils/config"
)

// checkUsage is check's usage line.
const checkUsage = "usage: wcp list codes [temp|perm|<day>] [all|range <a>-<b>]"

// runCheck handles `wcp check [temp|perm|<day>] [all|range <a>-<b>]` —
// lists wcp-host entries, temp codes grouped by day, then the server's
// day count. Plain `wcp check` lists every temp and permanent entry.
func runCheck(args []string) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Println(checkUsage)
		return 0
	}

	kinds, day, rest, err := checkTarget(args)
	if err != nil {
		printError(err.Error())
		return 1
	}
	mode, from, to, err := checkMode(rest)
	if err != nil {
		printError(err.Error())
		return 1
	}

	stored, err := config.ReadStoredHost()
	if err != nil || stored == "" {
		printError("Not signed in to a server. Run wcp join <line> first.")
		return 1
	}
	user, token, err := requireStoredLogin()
	if err != nil {
		printError(err.Error())
		return 1
	}
	host, _ := resolveWcpHost(&Flags{})
	defer refreshRoutes(host, user, token)
	key, err := config.ReadStoredKey()
	if err != nil {
		printError(err.Error())
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), backend.RetrieveMaxTime)
	defer cancel()
	if len(args) == 0 {
		printBufferRow(ctx, host, user, token, key)
	}
	var info backend.WcpHostDay
	for _, kind := range kinds {
		rows, got, err := backend.CheckWcpHost(ctx, host, user, token, kind, mode, from, to)
		if err != nil {
			printError(err.Error())
			return 1
		}
		info = got
		if kind == "perm" {
			printPermRows(rows, key, len(kinds) > 1)
		} else {
			printTempRows(rows, key, day, info.Today)
		}
	}

	// Day numbers are per server, so name it on a device with several
	where := ""
	if signedInToSeveral() {
		where = " on " + activeServerName()
	}
	if info.Today > 0 {
		fmt.Printf("\ntoday is day %d%s · temp codes last %s\n",
			info.Today, where, dayCount(info.RetentionDays))
	}
	return 0
}

// Helpers

// checkTarget reads check's optional first argument: temp, perm or a
// day number; none means every kind.
func checkTarget(args []string) (kinds []string, day int, rest []string, err error) {
	if len(args) == 0 {
		return []string{"temp", "perm"}, 0, nil, nil
	}
	switch args[0] {
	case "all", "range":
		return []string{"temp", "perm"}, 0, args, nil
	case "temp":
		return []string{"temp"}, 0, args[1:], nil
	case "perm", "permanent":
		return []string{"perm"}, 0, args[1:], nil
	}
	day, convErr := strconv.Atoi(args[0])
	if convErr != nil || day < 1 {
		return nil, 0, nil, fmt.Errorf(
			"check wants temp, perm or a day number, got %q (%s)", args[0], checkUsage,
		)
	}
	return []string{"temp"}, day, args[1:], nil
}

// checkMode parses the optional "all" / "range <a>-<b>" argument that
// follows check's target; none means all.
func checkMode(rest []string) (mode string, from, to int, err error) {
	if len(rest) == 0 {
		return "all", 0, 0, nil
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
				"check range needs one <a>-<b> argument, e.g. 2-10",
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
		return 0, 0, fmt.Errorf("check range wants <a>-<b>, e.g. 2-10")
	}
	from, err1 := strconv.Atoi(parts[0])
	to, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return 0, 0, fmt.Errorf("check range's bounds must be whole numbers")
	}
	return from, to, nil
}

// printTempRows prints temp entries under a heading per day — only
// onlyDay's when it is set — with older t codes first under their own.
func printTempRows(
	rows []backend.WcpHostCheckRow, key string, onlyDay, today int,
) {
	heading, shown := "", 0
	for _, row := range rows {
		day, _, ok := code.ParseDayCode(row.Code)
		if onlyDay > 0 && day != onlyDay {
			continue
		}
		next := "older codes"
		if ok {
			next = dayHeading(day, today)
		}
		if next != heading {
			heading = next
			fmt.Println(heading)
		}
		when := row.UploadedAt.Local().Format("15:04")
		if !ok {
			when = row.UploadedAt.Local().Format("2006-01-02 15:04")
		}
		printRow(row, key, when)
		shown++
	}
	if shown == 0 && onlyDay > 0 {
		printInfo(fmt.Sprintf("no temp codes on day %d", onlyDay))
	} else if shown == 0 {
		printInfo("no temp codes")
	}
}

// printBufferRow prints the buffer's pushes, newest first, or that it
// is empty. Servers before v0.1.3 can't list the buffer, so it is left
// out there.
func printBufferRow(ctx context.Context, host, user, token, key string) {
	rows, _, err := backend.CheckWcpHost(ctx, host, user, token, "buffer", "all", 0, 0)
	if err != nil {
		return
	}
	if len(rows) == 0 {
		fmt.Printf("  %-6s %s\n\n", "buffer", "empty")
		return
	}
	today := time.Now().Format("2006-01-02")
	for _, row := range rows {
		when := row.UploadedAt.Local()
		shown := when.Format("2006-01-02 15:04")
		if when.Format("2006-01-02") == today {
			shown = when.Format("15:04")
		}
		printRow(row, key, shown)
	}
	fmt.Println()
}

// printPermRows prints permanent entries, under a heading when other
// kinds are listed too.
func printPermRows(rows []backend.WcpHostCheckRow, key string, headed bool) {
	if len(rows) == 0 {
		if !headed {
			printInfo("no permanent codes")
		}
		return
	}
	if headed {
		fmt.Println("permanent")
	}
	for _, row := range rows {
		printRow(row, key, row.UploadedAt.Local().Format("2006-01-02 15:04"))
	}
}

// printRow prints one entry: code, name in a fixed-width column, size
// and when it was uploaded.
func printRow(row backend.WcpHostCheckRow, key, when string) {
	name, size := openLabel(row, key)
	// Servers before v0.1.2 send no size
	shown := ""
	if size > 0 || row.Label != "" {
		shown = humanSize(int(size))
	}
	fmt.Printf("  %-6s %s  %7s  %s\n", row.Code, fitName(name), shown, when)
}

// dayHeading names a day: its number and date, marking today and
// yesterday. Without the server's day count it names the number only.
func dayHeading(day, today int) string {
	if today == 0 {
		return fmt.Sprintf("day %d", day)
	}
	date := time.Now().UTC().AddDate(0, 0, day-today).Format("Mon 2 Jan")
	switch day {
	case today:
		return fmt.Sprintf("day %d · today", day)
	case today - 1:
		return fmt.Sprintf("day %d · yesterday, %s", day, date)
	}
	return fmt.Sprintf("day %d · %s", day, date)
}

// dayCount formats a count of days, e.g. "1 day" or "7 days".
func dayCount(days int) string {
	if days == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", days)
}
