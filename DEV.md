# wcp — dev notes

Internal only — this file is stripped out when `promote.sh` promotes
`dev` into `main` (same as `*_test.go` and `build.go`). If you're
looking for how to *use* wcp, see `README.md` instead.

This is the deploy runbook: what to do, in order, to stand up
`wcp-host` on a real box, start to finish.

## 1. Pick a deployment style, up front

Three styles, each with its own dependency on the server side —
`--setup`'s `-network` flag checks/wires the right one so step 2
doesn't need separate manual prep per style:

| Style | `-network` value | What it needs |
|---|---|---|
| Tailscale, direct | `tailscale` | `tailscale` installed and `tailscale up` already run on this box — `-network tailscale` checks both and binds `-addr` to the tailnet IP automatically. No VPS/domain/deploy.sh involved. |
| Raw public IP, no domain | `direct` | Nothing to install — just needs `-host-ip <this box's public IP>` so `--setup` can bind `0.0.0.0` and print the exact `ufw allow`/client `--host` lines. |
| Subdomain (real domain) | `domain` | Forces `-mode docker` (bare metal domain exposure isn't supported) and does nothing else locally — the actual dependency (`cloudflared`, the shared tunnel) lives on the **VPS**, wired by `deploy.sh` in step 4, not here. |

Leave `-network` unset to skip all of this and set `-addr` by hand —
useful for a dev box that isn't actually being exposed yet.

## 2. Install the server

Two scripts, same split as `guac`/`derp`'s own `setup-ssh.sh` +
`setup.sh` (right down to the `-g`/`-i`/`-e` GitHub-key flags):
`setup-ssh.sh` (bash, root) checks for `openssh-server`, creates a
sudo admin user, and optionally hardens SSH; `setup.sh` (run next, as
that user) installs whatever the style from step 1 needs (Docker,
Tailscale) via `utils/conf/*.conf`, then calls the `server` binary's
own `--setup`, which only *generates* files (unit/compose/`swcp`) and
never touches anything privileged on its own.

```
sudo bash setup-ssh.sh --user wcp -k ~/.ssh/id_ed25519.pub
# or, pulling a key straight from GitHub instead of -k:
sudo bash setup-ssh.sh --user wcp -g someuser -i a1b2c3d4
```

`--harden` additionally runs SSH hardening, reusing another
checkout's `harden.sh` (`--server-repo`, default `~/server`) rather
than forking 186 lines of security-sensitive script into this repo —
skip it entirely for a first pass, it's optional. `--only`/`--skip`/
`--start` (step names: `create-user`, `harden`) resume a run that
failed partway through.

Once that's done, SSH in as the new user and build (or download) the
`server` binary into this directory, then:

```
sudo bash setup.sh --mode bare --network tailscale
sudo bash setup.sh --mode bare --network direct --host-ip <public-ip>
sudo bash setup.sh --mode docker --network domain
```

`--only`/`--skip`/`--start` (step names: `install-req`, `generate`)
resume a run that failed partway through. Calling `./wcp-server --setup`
directly still works exactly as before for anyone who'd rather skip
the dependency step and do it by hand — see `server --help`'s
`--setup` section below for every flag that reaches it either way.

- **Bare metal** writes a systemd unit (pointing at the already-
  installed binary) and a `swcp` that calls the binary directly.
  Next steps it prints:
  ```
  sudo cp ./wcp-server.service /etc/systemd/system/
  sudo systemctl daemon-reload
  sudo systemctl enable --now wcp-server
  sudo cp ./swcp /usr/local/bin/swcp
  ```
- **Docker** writes a `Dockerfile`, `docker-compose.yml` (a named
  volume for `/data`, not a bind mount), and a `swcp` that dispatches
  via `docker exec`. Next steps it prints:
  ```
  docker compose up -d --build
  sudo cp ./swcp /usr/local/bin/swcp
  ```

To reverse this (stop the service, remove `swcp`), `sudo bash
teardown.sh --mode bare|docker`. `--purge-data` additionally deletes
every user's data (irreversible); `--remove-user --user <name>`
additionally deletes the admin account `setup-ssh.sh` created.

## 3. Provision users and server-wide config

Once the server's running, use `swcp` (wherever it got copied to) for
anything administrative — it forwards straight into the binary's own
subcommands, whether that means a direct call (bare metal) or a
`docker exec` (Docker):

```
swcp --add-user <name>      # prints the user's access token
swcp --new-token <name>     # replaces a lost or leaked token
swcp --set-retention 24h
```

Every request except fetching a `W` share code needs the user's
token. Hand it to the user once; on each of their machines:

```
wcp set host <url> && wcp set user <name> && wcp set token <token>
```

## 4. VPS wiring (public exposure, domain style only)

Skip this entirely for the `tailscale`/`direct` styles from step 1 —
only the `domain` style (subdomain, a real public hostname) needs
anything from this section.

Run `deploy.sh` on the **VPS** (not the box running `server`), as the
same `tunnel` user and under the same hardening checks `vps/update.sh`
uses for `guac`/`derp` in the `server` repo. Two copies exist, same
script: our own deployment uses the one bundled straight into that
repo at `server/wcp/deploy.sh` (no flag needed, resolves its own path
like `vps/update.sh` does); `wcp/deploy.sh` in *this* repo is the
portable copy for anyone who doesn't have that exact layout, taking
`--server-repo` to say where it is.

```
sudo bash server/wcp/deploy.sh --host-ip <this box's tailscale ip> -d <domain>
```

- Writes the `cloudflared` ingress fragment pointing at
  `<tailscale-ip>:8081`, routes DNS for `<subdomain>.<domain>`
  (`-s`, default `wcp`), and reconfigures the shared tunnel — mirrors
  `vps/update.sh`'s role for `guac`/`derp`.
- VPS-only: it never touches the box the server itself runs on.
  Bringing the server up (step 2) and exposing it publicly (this
  step) are two separate, independent actions.
- Needs that repo's shared tunnel already brought up
  (`derp/setup.sh --prepare`) — `deploy.sh` reuses its
  `cloudflared`/DNS tooling rather than its own copy.

## 5. Cutting a release

End users install the client via `install.sh`/`install.ps1`
(`README.md`), which both fetch a binary from a GitHub release —
there has to be one for them to work. `promote.sh` previews by
default; one command promotes `dev` into `main`, pushes both, then tags
`main` and pushes the tag:

```
./promote.sh                                      # preview main's changes
./promote.sh --apply --push --release v0.1.0      # or patch|minor|major
```

- `main` is never checked out: it gets `dev`'s tree minus the
  `export-ignore` paths in `.gitattributes` (tests, `DEV.md`,
  `build.go`, `promote.sh`), committed as a merge of `main` and the dev
  commit with the dev commit's subject (`--message` overrides).
  Nothing to change is a no-op, so the same command also just pushes
  and tags.
- A promotion on top of unpushed ones is refused; `--reapply` redoes
  the unpushed promotions as one.

- The pushed tag starts `.github/workflows/release.yml`, which builds
  `wcp_<os>_<arch>` for linux/darwin (amd64+arm64) and windows/amd64,
  `wcp-server_linux_<arch>` for amd64+arm64, all stamped with the tag
  (`--version`), writes `checksums.txt` and publishes the release. It
  also pushes `ghcr.io/dhavids/wcp-server:<tag>` and `:latest` for
  amd64+arm64.
- The first image push creates the ghcr package; check under the
  repo's Packages that it is public, or `docker compose pull` needs a
  login.
- `setup.sh`'s `fetch-server` step downloads the release's
  `wcp-server` when no binary is present, and Docker mode then pulls
  the matching image (`--build` builds from source instead).
- `--only`/`--skip` (comma-separated step names: `check`, `test`,
  `docs`, `promote`, `push`, `release`) resume a run that failed
  partway through instead of replaying everything.

`wcp --update` self-updates an end user's install the same way —
checks the latest release, verifies, swaps in place — no separate
update script needed. `wcp --uninstall` reverses `install.sh`/
`install.ps1`: removes `wcp` and the `wcpc`/`wcpp`/`wcpv` aliases
from wherever they're installed. Also no separate script — unlike
installing, nothing here needs network access.

## 6. Final check

Confirm retrieval works through whichever path you set up — directly
over the tailnet, by raw public IP, or through the domain — before
calling the deploy done:

```
echo hello | wcp --host <endpoint> -p
wcp --host <endpoint> <code>
```

## 7. First real test matrix: tailscale, three VMs

First real-hardware pass, tailscale style (simplest — no `deploy.sh`/
VPS involved). Three VMs on one tailnet: an Ubuntu Server VM runs
`wcp-host` itself; a Windows VM and an Ubuntu 22.04 VM are
client-only, each reaching the host over its Tailscale IP.

**VM 1 (Ubuntu Server) — the host.** SSH in as soon as possible
instead of staying on the hypervisor console — it makes copying
`tailscale up`'s auth link into a browser far easier than reading it
off a console window. `setup-ssh.sh` is exactly this step: it checks
for `openssh-server` itself (a fresh Ubuntu Server install commonly
lacks it) and creates the sudo user to SSH in as.

On the console, before anything else:

```
git clone <repo> && cd wcp
sudo bash setup-ssh.sh --user swcp -k ~/.ssh/id_ed25519.pub
```

Then from your own machine, exit the console and:

```
ssh swcp@<vm1-lan-ip>     # the VM's regular/bridged IP, not Tailscale yet
```

Everything else happens inside that SSH session:

```
curl -fsSL https://tailscale.com/install.sh | sh
sudo tailscale up                            # copy the link straight from this terminal
tailscale ip -4                              # note this — VM 2/3 target it

# setup.sh fetches the release wcp-server; or: go build -o wcp-server ./server
sudo bash setup.sh --mode bare --network tailscale
sudo cp ./wcp-server.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now wcp-server
sudo cp ./swcp /usr/local/bin/swcp
swcp --add-user alice                        # note the token it prints

curl -fsSL https://raw.githubusercontent.com/dhavids/wcp/main/install.sh | bash
wcp set host http://<vm1-ts-ip>:8081
wcp set user alice
wcp set token <token>
echo hello | wcp -p
wcp <code>
```

**VM 2 (Windows)** and **VM 3 (Ubuntu 22.04)** — client only, same
target, platform-appropriate install script:

```
irm https://raw.githubusercontent.com/dhavids/wcp/main/install.ps1 | iex    # Windows
curl -fsSL https://raw.githubusercontent.com/dhavids/wcp/main/install.sh | bash  # Ubuntu 22.04

wcp set host http://<vm1-ts-ip>:8081
wcp set user alice
wcp set token <token>
echo hello | wcp -p
wcp <code>
```

Once the basic round trip works on each, also exercise `wcpc`/`wcpp`/
`wcpv` against the real OS clipboard, `wcp set hotkey copy|paste on`,
and (once a real release exists) `wcp --update`/`wcp --uninstall`.

This session has no shell access to any of these VMs — every command
above is run by hand, with output/errors pasted back for debugging.
On a server-side failure, paste `systemctl status wcp-server`,
`journalctl -u wcp-server -n 50 --no-pager`, and `tailscale status`
alongside whatever command failed; that's enough to diagnose without
direct access.

## Keeping these docs honest

`build.go` captures `wcp -h` and `server --help`'s *real* output into
this file and `README.md`'s GENERATED blocks — never hand-edit
between the `BEGIN GENERATED`/`END GENERATED` markers, it'll just get
overwritten.

```
go run build.go            # regenerate
go run build.go --check    # verify only, no write (what promote.sh runs)
```

## Server flags reference

<!-- BEGIN GENERATED: server --help (build.go) -->
```
server: wcp-host's HTTP backend and admin tool

server serve
    run the HTTP backend (default when no subcommand is given)
  -addr string
    	address to listen on (default ":8081")
  -data-dir string
    	data directory (indexes + blobs) (default "/var/lib/wcp")

server --add-user <name>
    provision a new user and print their access token
  -data-dir string
    	data directory (indexes + blobs) (default "/var/lib/wcp")

server --new-token <name>
    replace a user's access token and print the new one
  -data-dir string
    	data directory (indexes + blobs) (default "/var/lib/wcp")

server --set-retention <duration>
    set the server-wide temp-index retention window
  -data-dir string
    	data directory (indexes + blobs) (default "/var/lib/wcp")

server --set-quota <user> <size>
    override one user's total storage cap (e.g. 2gb)
  -data-dir string
    	data directory (indexes + blobs) (default "/var/lib/wcp")

server --setup
    generate bare metal or Docker install files
  -addr string
    	address to listen on (default ":8081")
  -build
    	docker mode: build the image from source instead of pulling the release image
  -container string
    	docker mode: container name (default "wcp")
  -data-dir string
    	bare metal mode: data directory (default "/var/lib/wcp")
  -host-ip string
    	network direct: this box's public IP
  -mode string
    	install mode: bare or docker (prompted if omitted)
  -network string
    	deployment style: tailscale, direct, or domain

server --version
    print this build's version

```
<!-- END GENERATED: server --help -->
