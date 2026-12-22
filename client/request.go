package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"wcp/utils/backend"
)

const requestUsage = "usage: wcp add request [--note <text>] [--expires 24h|7d] " +
	"[--max 100mb] | wcp list requests | wcp rm request <code>"

// runRequest handles `wcp request`: makes an upload link that lets
// someone without a login send one file to this user's inbox, lists
// the links, or closes one.
func runRequest(args []string) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Println(requestUsage)
		return 0
	}
	host, user, token, ok := postLogin()
	if !ok {
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), backend.RetrieveMaxTime)
	defer cancel()

	switch {
	case len(args) == 1 && args[0] == "list":
		return listUploadLinks(ctx, host, user, token)
	case len(args) == 2 && args[0] == "rm":
		err := backend.DeleteWcpHost(ctx, host, user, token, "requests/"+args[1])
		if errors.Is(err, backend.ErrNotFound) {
			printError("There is no upload link " + args[1] + ". wcp list requests shows them.")
			return 1
		}
		if err != nil {
			printError(err.Error())
			return 1
		}
		printInfo("Closed upload link " + args[1] + ".")
		return 0
	}

	note, life, maxBytes, err := requestOptions(args)
	if err != nil {
		printError(err.Error())
		return 2
	}
	// Uploads are sealed to the inbox key, which the first use sets up
	if _, _, err := inboxKeys(ctx, host, user, token); err != nil {
		printError(err.Error())
		return 1
	}
	link, err := backend.CreateUploadLink(ctx, host, user, token, note, life, maxBytes)
	if err != nil {
		printError(err.Error())
		return 1
	}
	fmt.Printf("%s/%s/%s\n", strings.TrimSuffix(host, "/"), user, link.Code)
	printInfo(fmt.Sprintf("A one-time link anyone can use to send files to your inbox "+
		"(up to %s, until %s); see them with wcp list inbox", humanSize(int(link.MaxBytes)),
		link.Expires.Local().Format("2006-01-02 15:04")))
	return 0
}

// Helpers

// requestOptions reads `wcp request`'s flags; zero values leave the
// server's defaults (24 hours, its upload limit).
func requestOptions(
	args []string,
) (note string, life time.Duration, maxBytes int64, err error) {
	for i := 0; i < len(args); i++ {
		if i+1 >= len(args) {
			return "", 0, 0, errors.New(requestUsage)
		}
		value := args[i+1]
		switch args[i] {
		case "--note":
			note = value
		case "--expires":
			if life, err = parseLife(value); err != nil {
				return "", 0, 0, err
			}
		case "--max":
			if maxBytes, err = parseBytes(value); err != nil {
				return "", 0, 0, err
			}
		default:
			return "", 0, 0, errors.New(requestUsage)
		}
		i++
	}
	return note, life, maxBytes, nil
}

// listUploadLinks prints each upload link with what became of it.
func listUploadLinks(ctx context.Context, host, user, token string) int {
	links, err := backend.ListUploadLinks(ctx, host, user, token)
	if err != nil {
		printError(err.Error())
		return 1
	}
	if len(links) == 0 {
		printInfo("You have no upload links. wcp add request makes one.")
		return 0
	}
	for _, link := range links {
		state := "open until " + link.Expires.Local().Format("2006-01-02 15:04")
		switch {
		case !link.Used.IsZero():
			state = "used " + link.Used.Local().Format("2006-01-02 15:04")
		case time.Now().After(link.Expires):
			state = "expired"
		}
		fmt.Printf("  %-8s %-27s %s\n", link.Code, state, link.Note)
	}
	return 0
}

// parseLife reads a link's lifetime: hours ("12h"), days ("7d") or any
// Go duration.
func parseLife(text string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(text, "d"); ok {
		n, err := strconv.Atoi(days)
		if err == nil && n > 0 {
			return time.Duration(n) * 24 * time.Hour, nil
		}
	}
	life, err := time.ParseDuration(text)
	if err != nil || life <= 0 {
		return 0, fmt.Errorf("%q is not a time like 12h or 7d", text)
	}
	return life, nil
}

// parseBytes reads a size like 100mb, 2gb or 500kb.
func parseBytes(text string) (int64, error) {
	units := []struct {
		suffix string
		factor int64
	}{{"gb", 1 << 30}, {"mb", 1 << 20}, {"kb", 1 << 10}, {"b", 1}}
	lower := strings.ToLower(text)
	for _, u := range units {
		if number, ok := strings.CutSuffix(lower, u.suffix); ok {
			n, err := strconv.ParseFloat(number, 64)
			if err != nil || n <= 0 {
				break
			}
			return int64(n * float64(u.factor)), nil
		}
	}
	return 0, fmt.Errorf("%q is not a size like 100mb", text)
}
