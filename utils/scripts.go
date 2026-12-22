// Package utils holds the shell scripts a system setup runs.
package utils

import "embed"

// Scripts are install-req.sh, the shell helpers it sources, and the
// confs of the requirements a setup installs.
//
//go:embed sh/install-req.sh sh/print.sh sh/guard.sh
//go:embed conf/docker.conf conf/tailscale.conf
var Scripts embed.FS
