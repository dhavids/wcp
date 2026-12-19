package main

import "fmt"

// dockerfileTemplate is static — it only ever builds this same
// server binary, nothing per-install to substitute into it.
const dockerfileTemplate = `# syntax=docker/dockerfile:1
FROM golang:1.27 AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /wcp-server ./server

FROM scratch
COPY --from=build /wcp-server /wcp-server
USER 1000:1000
ENTRYPOINT ["/wcp-server"]
`

// renderSystemdUnit builds the bare-metal unit file's content,
// pointing ExecStart at the already-installed binary so setup never
// needs to copy itself anywhere.
func renderSystemdUnit(execPath, dataDir, addr string) string {
	return fmt.Sprintf(`[Unit]
Description=wcp-host server
After=network.target

[Service]
ExecStart=%s -data-dir %s -addr %s
Restart=on-failure
DynamicUser=yes
StateDirectory=wcp

[Install]
WantedBy=multi-user.target
`, execPath, dataDir, addr)
}

// renderComposeFile builds the Docker mode compose file. Data always
// lives at /data inside the container, backed by a named volume —
// the host-side data directory flag only matters in bare metal mode.
func renderComposeFile(container, addr string) string {
	return fmt.Sprintf(`services:
  %s:
    build: .
    container_name: %s
    restart: unless-stopped
    volumes:
      - wcp-data:/data
    command: ["-data-dir", "/data", "-addr", "%s"]

volumes:
  wcp-data:
`, container, container, addr)
}

// renderSwcpBareMetal builds the swcp dispatcher for bare metal
// mode — the binary is already on the host, so it's called directly.
func renderSwcpBareMetal(execPath, dataDir string) string {
	return fmt.Sprintf(`#!/bin/bash
# swcp: admin dispatcher for a bare-metal wcp-host install -- calls
# the server binary directly, no container to exec into.
exec %q -data-dir %q "$@"
`, execPath, dataDir)
}

// renderSwcpDocker builds the swcp dispatcher for Docker mode —
// forwards into the running container.
func renderSwcpDocker(container string) string {
	return fmt.Sprintf(`#!/bin/bash
# swcp: admin dispatcher for a Docker wcp-host install -- forwards
# into the running container.
exec docker exec %q /wcp-server "$@"
`, container)
}
