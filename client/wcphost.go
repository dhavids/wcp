package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"wcp/utils/backend"
	"wcp/utils/code"
	"wcp/utils/config"
)

// resolveWcpHost picks the wcp-host endpoint to talk to: --host wins,
// else the stored default (`wcp set host <url>`), else an error.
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

// requireStoredLogin returns the stored username and access token,
// erroring if either is missing.
func requireStoredLogin() (user, token string, err error) {
	user, err = requireStoredUser()
	if err != nil {
		return "", "", err
	}
	token, err = config.ReadStoredToken()
	if err != nil {
		return "", "", err
	}
	if token == "" {
		return "", "", fmt.Errorf(
			"not signed in — run wcp join <line> with a join line from " +
				"wcp add or wcp invite",
		)
	}
	return user, token, nil
}

// tokenFor returns the stored access token when user is the stored
// username, else "".
func tokenFor(user string) string {
	stored, err := config.ReadStoredUser()
	if err != nil || stored != user {
		return ""
	}
	token, _ := config.ReadStoredToken()
	return token
}

// runTokenVerb handles `wcp get/set/clear token`.
func runTokenVerb(verb string, rest []string) int {
	if verb == "set" && len(rest) != 1 {
		printError("set token needs exactly one token")
		return 1
	}
	if verb != "set" && len(rest) > 0 {
		printError(verb + " token takes no arguments")
		return 1
	}
	switch verb {
	case "set":
		return doSetToken(rest[0])
	case "get":
		token, err := config.ReadStoredToken()
		if err != nil {
			printError(err.Error())
			return 1
		}
		if token == "" {
			printError("no token is set on this machine")
			return 1
		}
		fmt.Println(token)
		return 0
	default:
		existed, err := config.DeleteStoredToken()
		if err != nil {
			printError(err.Error())
			return 1
		}
		if existed {
			printInfo("token cleared")
		} else {
			printInfo("no token was set")
		}
		return 0
	}
}

func doSetToken(token string) int {
	user, err := config.ReadStoredUser()
	if err != nil {
		printError(err.Error())
		return 1
	}
	if code := checkLogin(user, token); code != 0 {
		return code
	}
	if err := config.WriteStoredToken(token); err != nil {
		printError(err.Error())
		return 1
	}
	printInfo("token stored")
	return 0
}

// checkLogin confirms user and token against the stored wcp-host
// server, warning instead when any of the three isn't configured yet.
func checkLogin(user, token string) int {
	host, err := config.ReadStoredHost()
	if err != nil {
		printError(err.Error())
		return 1
	}
	if host == "" || user == "" || token == "" {
		printWarn("host, user or token not set yet — storing without checking")
		return 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), backend.RetrieveMaxTime)
	defer cancel()
	ok, err := backend.WcpHostUserExists(ctx, host, user, token)
	if err != nil {
		printError(err.Error())
		return 1
	}
	if !ok {
		printError(fmt.Sprintf(
			"%s rejected user %q with this token — check both, or reissue it "+
				"there (wcp admin reset %s)", host, user, user,
		))
		return 1
	}
	return 0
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
	old, _ := config.ReadStoredHost()
	if err := config.WriteStoredHost(url); err != nil {
		printError(err.Error())
		return 1
	}
	if old != "" && old != url {
		retargetQueue(old, url)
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
// any "-key" suffix) addresses a wcp-host code, either as
// "<user>/<code>" or as a bare code resolved against the stored user.
func looksLikeWcpHostTarget(actual string) bool {
	_, bareCode, _ := code.SplitWcpHostCode(actual)
	return code.IsWcpHostCode(bareCode)
}

// resolveWcpHostTarget splits actual into the user+code a wcp-host
// retrieval needs — an explicit "<user>/<code>", or a bare code
// resolved against the stored default user.
func resolveWcpHostTarget(actual string) (user, bareCode string, err error) {
	user, bareCode, hasUser := code.SplitWcpHostCode(actual)
	bareCode = strings.ToLower(bareCode)
	if hasUser {
		return user, bareCode, nil
	}
	user, err = requireStoredUser()
	if err != nil {
		return "", "", err
	}
	return user, bareCode, nil
}

// retrieveWcpHostCode fetches a p/t/s code from the configured
// wcp-host server, then hands the body through the same decrypt/
// plain decision every other retrieval uses.
func retrieveWcpHostCode(f *Flags, actual, encKey, outFile string, sink outputSink) int {
	_, exitCode := fetchWcpHostCode(f, actual, encKey, outFile, sink, false)
	return exitCode
}

// fetchWcpHostCode retrieves actual and hands it on like
// retrieveWcpHostCode. With missOK, a code the server doesn't have
// returns found=false and prints nothing, so the caller can treat the
// word as text instead.
func fetchWcpHostCode(
	f *Flags, actual, encKey, outFile string, sink outputSink, missOK bool,
) (found bool, exitCode int) {
	host, err := resolveWcpHost(f)
	if err != nil {
		printError(err.Error())
		return true, 1
	}
	user, bareCode, err := resolveWcpHostTarget(actual)
	if err != nil {
		printError(err.Error())
		return true, 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), backend.DownloadMaxTime)
	defer cancel()
	body, err := backend.RetrieveWcpHost(ctx, host, user, tokenFor(user), bareCode)
	if missOK && errors.Is(err, backend.ErrNotFound) {
		return false, 0
	}
	if errors.Is(err, backend.ErrNotFound) {
		printMiss(fmt.Sprintf("%q", user+"/"+bareCode))
		return true, 1
	}
	if err != nil {
		printError(err.Error())
		return true, 1
	}

	url := strings.TrimSuffix(host, "/") + "/" + user + "/" + bareCode
	return true, handleRetrievedBody(f, body, encKey, outFile, "text/plain", url, sink)
}

// retrieveWcpHostBuffer fetches user's single buffer slot —
// `wcpp`/`wcpv`'s no-code retrieval.
func retrieveWcpHostBuffer(f *Flags, sink outputSink) int {
	host, err := resolveWcpHost(f)
	if err != nil {
		printError(err.Error())
		return 1
	}
	user, token, err := requireStoredLogin()
	if err != nil {
		printError(err.Error())
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), backend.RetrieveMaxTime)
	defer cancel()
	body, err := backend.RetrieveWcpHostBuffer(ctx, host, user, token)
	if err != nil {
		if !signedInToSeveral() {
			printError("The buffer is empty, or the server can't be reached.")
			return 1
		}
		printError(fmt.Sprintf("The buffer on %s is empty, or it can't be reached. "+
			"Is this the right server?", activeServerName()))
		runHosts(nil)
		return 1
	}

	url := strings.TrimSuffix(host, "/") + "/" + user + "/buffer"
	return handleRetrievedBody(f, body, "", f.OutFile, "text/plain", url, sink)
}
