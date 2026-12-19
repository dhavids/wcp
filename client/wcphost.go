package main

import (
	"context"
	"fmt"
	"strings"

	"wcp/utils/backend"
	"wcp/utils/code"
	"wcp/utils/config"
)

// resolveWcpHost picks the wcp-host endpoint to talk to: --host wins,
// else the stored default (`wcp set host <url>`), else an error —
// there's no public default the way catbox/litterbox have one, since
// this is self-hosted.
func resolveWcpHost(f *Flags) (string, error) {
	if f.Host != "" {
		return f.Host, nil
	}
	stored, err := config.ReadStoredHost()
	if err != nil {
		return "", err
	}
	if stored == "" {
		return "", fmt.Errorf(
			"no wcp-host endpoint configured — pass --host or run wcp set host <url>",
		)
	}
	return stored, nil
}

// requireStoredUser returns the locally stored username, erroring if
// none is set — every wcp-host operation needs one, there's no
// anonymous mode.
func requireStoredUser() (string, error) {
	user, err := config.ReadStoredUser()
	if err != nil {
		return "", err
	}
	if user == "" {
		return "", fmt.Errorf("no username configured — run wcp set user <name> first")
	}
	return user, nil
}

// runHostVerb handles `wcp get/set/clear host`.
func runHostVerb(verb string, rest []string) int {
	switch verb {
	case "set":
		if len(rest) != 1 {
			printError("set host needs exactly one URL")
			return 1
		}
		return doSetHost(rest[0])
	case "get":
		if len(rest) > 0 {
			printError("get host takes no arguments")
			return 1
		}
		return doGetHost()
	default:
		if len(rest) > 0 {
			printError("clear host takes no arguments")
			return 1
		}
		return doClearHost()
	}
}

func doSetHost(url string) int {
	if err := config.WriteStoredHost(url); err != nil {
		printError(err.Error())
		return 1
	}
	printInfo("host set to " + url)
	return 0
}

func doGetHost() int {
	host, err := config.ReadStoredHost()
	if err != nil {
		printError(err.Error())
		return 1
	}
	if host == "" {
		printError("no host is set on this machine")
		return 1
	}
	fmt.Println(host)
	return 0
}

func doClearHost() int {
	existed, err := config.HasStoredHost()
	if err != nil {
		printError(err.Error())
		return 1
	}
	if err := config.DeleteStoredHost(); err != nil {
		printError(err.Error())
		return 1
	}
	if existed {
		printInfo("host cleared")
	} else {
		printInfo("no host was set")
	}
	return 0
}

// looksLikeWcpHostTarget reports whether actual (already split off
// any "-key" suffix) addresses a wcp-host code — either explicitly
// ("<user>/<code>", unambiguous since a catbox/litterbox code never
// contains "/") or a bare P/T/W code, resolved against the stored
// default user.
func looksLikeWcpHostTarget(actual string) bool {
	_, bareCode, hasUser := code.SplitWcpHostCode(actual)
	return hasUser || code.IsWcpHostCode(bareCode)
}

// resolveWcpHostTarget splits actual into the user+code a wcp-host
// retrieval needs — an explicit "<user>/<code>", or a bare code
// resolved against the stored default user.
func resolveWcpHostTarget(actual string) (user, bareCode string, err error) {
	user, bareCode, hasUser := code.SplitWcpHostCode(actual)
	if hasUser {
		return user, bareCode, nil
	}
	user, err = requireStoredUser()
	if err != nil {
		return "", "", err
	}
	return user, bareCode, nil
}

// retrieveWcpHostCode fetches a P/T/W code from the configured
// wcp-host server, then hands the body through the same decrypt/
// plain decision every other retrieval uses.
func retrieveWcpHostCode(f *Flags, actual, encKey, outFile string, sink outputSink) int {
	host, err := resolveWcpHost(f)
	if err != nil {
		printError(err.Error())
		return 1
	}
	user, bareCode, err := resolveWcpHostTarget(actual)
	if err != nil {
		printError(err.Error())
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), backend.RetrieveMaxTime)
	defer cancel()
	body, err := backend.RetrieveWcpHost(ctx, host, user, bareCode)
	if err != nil {
		printError(fmt.Sprintf("no such code '%s/%s'", user, bareCode))
		return 1
	}

	url := strings.TrimSuffix(host, "/") + "/" + user + "/" + bareCode
	return handleRetrievedBody(f, body, encKey, outFile, "text/plain", url, sink)
}

// retrieveWcpHostBuffer fetches user's single buffer slot —
// `wcpp`/`wcpv`'s no-code retrieval.
func retrieveWcpHostBuffer(f *Flags, sink outputSink) int {
	host, err := resolveWcpHost(f)
	if err != nil {
		printError(err.Error())
		return 1
	}
	user, err := requireStoredUser()
	if err != nil {
		printError(err.Error())
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), backend.RetrieveMaxTime)
	defer cancel()
	body, err := backend.RetrieveWcpHostBuffer(ctx, host, user)
	if err != nil {
		printError(fmt.Sprintf("%s's buffer is empty or unreachable", user))
		return 1
	}

	url := strings.TrimSuffix(host, "/") + "/" + user + "/buffer"
	return handleRetrievedBody(f, body, "", f.OutFile, "text/plain", url, sink)
}
