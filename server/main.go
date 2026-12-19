// Command server runs wcp-host's HTTP backend, and doubles as the
// admin tool `swcp` forwards into for provisioning users and
// server-wide config.
package main

import (
	"os"

	"wcp/utils/host"
)

// version is the release tag this binary was built from, stamped by the
// release workflow with -ldflags "-X main.version=<tag>".
var version = "dev"

func main() {
	os.Exit(host.Run(os.Args[1:], version))
}
