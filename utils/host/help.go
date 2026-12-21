package host

import (
	"bytes"
	"flag"
	"fmt"
)

// subcommand pairs one of server's modes with the flag set that
// serves it, read-only here — helpText never parses, so listing a
// subcommand has no side effects (it never starts the HTTP server or
// touches disk).
type subcommand struct {
	name        string
	description string
	flagSet     func() *flag.FlagSet
}

var subcommands = []subcommand{
	{
		"serve", "run the HTTP backend (default when no subcommand is given)",
		func() *flag.FlagSet { fs, _, _ := serveFlagSet(); return fs },
	},
	{
		"--add-user <name>", "provision a new user and print their access token",
		func() *flag.FlagSet { fs, _ := addUserFlagSet(); return fs },
	},
	{
		"--new-token <name>", "replace a user's access token and print the new one",
		func() *flag.FlagSet { fs, _ := addUserFlagSet(); return fs },
	},
	{
		"--list-users", "list users with their storage use and cap",
		func() *flag.FlagSet { fs, _ := addUserFlagSet(); return fs },
	},
	{
		"--set-retention <days>", "set how many days temp codes last, e.g. 1 or 7d",
		func() *flag.FlagSet { fs, _ := setRetentionFlagSet(); return fs },
	},
	{
		"--set-quota <user> <size>", "override one user's total storage cap (e.g. 2gb)",
		func() *flag.FlagSet { fs, _ := setQuotaFlagSet(); return fs },
	},
	{
		"--set-routes", "record the public and tailnet addresses devices use",
		func() *flag.FlagSet { fs, _, _, _ := setRoutesFlagSet(); return fs },
	},
	{
		"--set-debug", "log every request with its time for a while",
		func() *flag.FlagSet { fs, _, _ := setDebugFlagSet(); return fs },
	},
	{
		"--setup", "generate bare metal or Docker install files",
		func() *flag.FlagSet { fs, _, _, _, _, _, _ := setupFlagSet(); return fs },
	},
	{
		"--version", "print this build's version",
		func() *flag.FlagSet {
			return flag.NewFlagSet("server --version", flag.ContinueOnError)
		},
	},
}

// Public functions

// helpText renders a consolidated reference across every subcommand,
// pulling each one's flags straight from the same constructor the
// real CLI parses with — the one place `build.go` captures from to
// keep DEV.md's flags table from drifting out of sync with the real
// server binary.
func helpText() string {
	buf := &bytes.Buffer{}
	fmt.Fprintln(buf, "server: wcp-host's HTTP backend and admin tool")
	fmt.Fprintln(buf)
	for _, sc := range subcommands {
		fmt.Fprintf(buf, "server %s\n", sc.name)
		fmt.Fprintf(buf, "    %s\n", sc.description)
		fs := sc.flagSet()
		fs.SetOutput(buf)
		fs.PrintDefaults()
		fmt.Fprintln(buf)
	}
	return buf.String()
}
