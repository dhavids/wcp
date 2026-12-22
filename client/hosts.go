package main

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"wcp/utils/config"
)

// runHosts handles `wcp hosts`: lists the servers this device is
// signed in to, * marking the one in use.
func runHosts(args []string) int {
	if len(args) > 0 {
		printError("usage: wcp list hosts")
		return 2
	}
	profiles, active, err := config.ListProfiles()
	if err != nil {
		printError(err.Error())
		return 1
	}
	if len(profiles) == 0 {
		printInfo("Not signed in to any server.")
		return 0
	}
	for _, p := range profiles {
		mark, route := " ", ""
		if p.N == active {
			mark = "*"
			route = activeRoute(p)
		}
		fmt.Printf("%d%s %-10s %s @ %s%s\n", p.N, mark,
			serverName(p.Host, profiles), p.User, p.Host, route)
	}
	return 0
}

// runSwitch handles `wcp switch <n|name|url>`: makes another saved
// server the one every command, wcpc/wcpp and the hotkeys use.
func runSwitch(args []string) int {
	if len(args) != 1 {
		printError("usage: wcp switch <number|name|url> (wcp list hosts lists them)")
		return 2
	}
	profiles, _, err := config.ListProfiles()
	if err != nil {
		printError(err.Error())
		return 1
	}
	p, err := pickProfile(profiles, args[0])
	if err != nil {
		printError(err.Error())
		return 1
	}
	if err := config.ActivateProfile(p.N); err != nil {
		printError(err.Error())
		return 1
	}
	printInfo(fmt.Sprintf("Now using %s for wcp.", serverName(p.Host, profiles)))
	return 0
}

// runLeave handles `wcp leave [n|name|url]`: signs this device out of
// a server, the active one by default, and moves to the next if any.
func runLeave(args []string) int {
	if len(args) > 1 {
		printError("usage: wcp leave [number|name|url]")
		return 2
	}
	profiles, active, err := config.ListProfiles()
	if err != nil {
		printError(err.Error())
		return 1
	}
	if len(profiles) == 0 {
		printInfo("Not signed in to any server.")
		return 0
	}
	target := strconv.Itoa(active)
	if len(args) == 1 {
		target = args[0]
	}
	p, err := pickProfile(profiles, target)
	if err != nil {
		printError(err.Error())
		return 1
	}
	if err := config.RemoveProfile(p.N); err != nil {
		printError(err.Error())
		return 1
	}
	printInfo(fmt.Sprintf("Signed out of %s.", serverName(p.Host, profiles)))

	if p.N != active {
		return 0
	}
	for _, next := range profiles {
		if next.N == p.N {
			continue
		}
		if err := config.ActivateProfile(next.N); err != nil {
			printError(err.Error())
			return 1
		}
		printInfo("Now using " + serverName(next.Host, profiles) + ".")
		return 0
	}
	return 0
}

// Helpers

// pickProfile finds the profile arg names: its number, its full URL,
// or a part of its name or URL, such as a port, that matches only it.
func pickProfile(profiles []config.Profile, arg string) (config.Profile, error) {
	if n, err := strconv.Atoi(arg); err == nil {
		for _, p := range profiles {
			if p.N == n {
				return p, nil
			}
		}
	}

	var matches []config.Profile
	for _, p := range profiles {
		if strings.TrimSuffix(p.Host, "/") == strings.TrimSuffix(arg, "/") {
			return p, nil
		}
		name := serverName(p.Host, profiles)
		if strings.Contains(p.Host, arg) || strings.Contains(name, arg) {
			matches = append(matches, p)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return config.Profile{}, fmt.Errorf(
			"no server matches %q (wcp list hosts lists them)", arg,
		)
	}
	return config.Profile{}, fmt.Errorf(
		"%q matches more than one server - use its number (wcp list hosts)", arg,
	)
}

// serverName is a short name for host: an IP's first two parts, else
// the name up to its first dot, with the port added when another saved
// server would get the same name.
func serverName(host string, profiles []config.Profile) string {
	name, port := shortHost(host)
	for _, p := range profiles {
		other, _ := shortHost(p.Host)
		if p.Host != host && other == name && port != "" {
			return name + ":" + port
		}
	}
	return name
}

func shortHost(host string) (name, port string) {
	u, err := url.Parse(host)
	if err != nil || u.Hostname() == "" {
		return host, ""
	}
	name = u.Hostname()
	if ip := net.ParseIP(name); ip != nil && ip.To4() != nil {
		parts := strings.Split(name, ".")
		return parts[0] + "." + parts[1], u.Port()
	}
	name, _, _ = strings.Cut(name, ".")
	return name, u.Port()
}

// shortName is host's short name without the other saved servers.
func shortName(host string) string {
	name, _ := shortHost(host)
	return name
}

// activeServerName names the server in use, for messages that should
// say which one they mean.
func activeServerName() string {
	profiles, active, err := config.ListProfiles()
	if err != nil {
		return ""
	}
	for _, p := range profiles {
		if p.N == active {
			return serverName(p.Host, profiles)
		}
	}
	return ""
}

// printMiss says what is not on the server in use. On a device with
// several servers it names the server, asks if it is the right one
// and lists them, * marking the one in use.
func printMiss(what string) {
	if !signedInToSeveral() {
		printError(what + " is not on this server.")
		return
	}
	printError(fmt.Sprintf("%s is not on %s. Is this the right server?",
		what, activeServerName()))
	runHosts(nil)
}

// signedInToSeveral reports whether this device has more than one
// saved server.
func signedInToSeveral() bool {
	profiles, _, err := config.ListProfiles()
	return err == nil && len(profiles) > 1
}

// activeRoute refreshes the active server's routes and says which one
// requests go to, naming it when it isn't the stored host.
func activeRoute(p config.Profile) string {
	refreshRoutes(p.Host, p.User, p.Token)
	host, err := resolveWcpHost(&Flags{})
	name := routeName(host)
	switch {
	case err != nil || name == "":
		return ""
	case host == p.Host:
		return " (" + name + ")"
	}
	return fmt.Sprintf(" (via %s %s)", name, host)
}
