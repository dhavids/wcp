package host

import (
	"fmt"
	"strings"
)

// dockerfileTemplate is static — it only ever builds this same
// server binary, nothing per-install to substitute into it.
const dockerfileTemplate = `# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.27 AS build
ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build \
    -ldflags "-s -w -X main.version=$VERSION" -o /wcp-server ./server
RUN mkdir /data /empty-tmp

FROM scratch
COPY --from=build /wcp-server /wcp-server
COPY --from=build --chown=1000:1000 /data /data
COPY --from=build --chown=1000:1000 /empty-tmp /tmp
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

// renderComposeFile builds the Docker mode compose file, pulling image
// or building from source when image is "". Data lives at /data inside
// the container, backed by a named volume, and the container's port is
// published on addr's host part (all interfaces when addr has none).
func renderComposeFile(container, addr, image string) string {
	host, port, _ := strings.Cut(addr, ":")
	publish := port + ":" + port
	if host != "" {
		publish = host + ":" + publish
	}
	source := "build: ."
	if image != "" {
		source = "image: " + image
	}
	return fmt.Sprintf(`services:
  %s:
    %s
    container_name: %s
    restart: unless-stopped
    volumes:
      - wcp-data:/data
    ports:
      - "%s"
    command: ["-data-dir", "/data", "-addr", ":%s"]

volumes:
  wcp-data:
`, container, source, container, publish, port)
}
