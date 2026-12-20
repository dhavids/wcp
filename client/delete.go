package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"wcp/utils/backend"
	"wcp/utils/code"
	"wcp/utils/config"
)

// rmUsage is rm's usage line.
const rmUsage = "usage: wcp rm [-y] <code>... (a temp, p or s code, or buffer)"

// runRm handles `wcp rm [-y] <code>...` — deletes the user's own
// entries from the server, asking first for permanent ones unless -y.
func runRm(args []string) int {
	yes, codes := false, []string{}
	for _, arg := range args {
		switch arg {
		case "-y", "--yes":
			yes = true
		case "-h", "--help":
			fmt.Println(rmUsage)
			return 0
		default:
			codes = append(codes, arg)
		}
	}
	if len(codes) == 0 {
		printError(rmUsage)
		return 1
	}

	host, err := config.ReadStoredHost()
	if err != nil || host == "" {
		printError("no wcp-host endpoint configured — run wcp join first")
		return 1
	}
	user, token, err := requireStoredLogin()
	if err != nil {
		printError(err.Error())
		return 1
	}

	bare, err := ownCodes(codes, user)
	if err != nil {
		printError(err.Error())
		return 1
	}
	if !yes && !confirmPermanent(bare) {
		return 1
	}

	failed := 0
	for _, c := range bare {
		ctx, cancel := context.WithTimeout(context.Background(), backend.RetrieveMaxTime)
		err := backend.DeleteWcpHost(ctx, host, user, token, c)
		cancel()
		switch {
		case errors.Is(err, backend.ErrNotFound):
			printError(fmt.Sprintf("there is no %s on this server", c))
			failed++
		case err != nil:
			printError(err.Error())
			failed++
		default:
			printInfo("deleted " + c)
		}
	}
	if failed > 0 {
		return 1
	}
	return 0
}

// Helpers

// ownCodes lowercases codes and strips "<user>/", refusing anything
// that is not a code or belongs to someone else.
func ownCodes(codes []string, user string) ([]string, error) {
	out := make([]string, 0, len(codes))
	for _, c := range codes {
		owner, bare, hasUser := code.SplitWcpHostCode(c)
		if hasUser && owner != user {
			return nil, fmt.Errorf("%s is %s's. Only your own codes work here.", c, owner)
		}
		bare = strings.ToLower(bare)
		if bare, _, _ = strings.Cut(bare, "-"); bare != "buffer" && !code.IsWcpHostCode(bare) {
			return nil, fmt.Errorf("%q is not a wcp code (%s)", c, rmUsage)
		}
		out = append(out, bare)
	}
	return out, nil
}

// confirmPermanent asks before deleting permanent codes, which nothing
// else ever removes; it reports whether to go ahead.
func confirmPermanent(codes []string) bool {
	var perm []string
	for _, c := range codes {
		if strings.HasPrefix(c, "p") {
			perm = append(perm, c)
		}
	}
	if len(perm) == 0 {
		return true
	}
	if !isTerminal(os.Stdin) {
		printError("deleting " + strings.Join(perm, ", ") +
			" is for good — add -y to confirm")
		return false
	}

	fmt.Fprintf(os.Stderr, "delete %s for good? [y/N] ", strings.Join(perm, ", "))
	answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	if answer != "y" && answer != "yes" {
		printInfo("nothing deleted")
		return false
	}
	return true
}
