package host

import "fmt"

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

// Dockerfile returns the Dockerfile that builds the server image, for
// the release workflow (go run build.go --dockerfile).
func Dockerfile() string {
	return dockerfileTemplate
}

// renderSystemdUnit builds the bare-metal unit file's content,
// pointing ExecStart at the already-installed binary so setup never
// needs to copy itself anywhere.
func renderSystemdUnit(execPath, dataDir, addr string) string {
	return fmt.Sprintf(`[Unit]
Description=wcp-host server
Wants=network-online.target
After=network-online.target tailscaled.service

[Service]
ExecStart=%s -data-dir %s -addr %s
Restart=on-failure
RestartSec=5
DynamicUser=yes
StateDirectory=wcp

[Install]
WantedBy=multi-user.target
`, execPath, dataDir, addr)
}

// renderComposeFile builds the Docker mode compose file, pulling image
// or building from source when image is "". Data lives at /data inside
// the container, backed by hostDir when given, else a named volume. The
// container shares the host's network and listens on addr itself, so it
// can wait for a Tailscale address that is not up yet at boot.
func renderComposeFile(container, addr, image, hostDir string) string {
	source := "build: ."
	if image != "" {
		source = "image: " + image
	}
	mount, volumes := "wcp-data:/data", "\nvolumes:\n  wcp-data:\n"
	if hostDir != "" {
		mount, volumes = hostDir+":/data", ""
	}
	return fmt.Sprintf(`services:
  %s:
    %s
    container_name: %s
    restart: unless-stopped
    network_mode: host
    volumes:
      - %s
    command: ["-data-dir", "/data", "-addr", %q]
%s`, container, source, container, mount, addr, volumes)
}
