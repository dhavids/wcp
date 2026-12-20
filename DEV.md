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
own `--setup`, which only *generates* files (unit/compose) and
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

- **Bare metal** writes a systemd unit pointing at the already-
  installed binary. Next steps it prints:
  ```
  sudo cp ./wcp-server.service /etc/systemd/system/
  sudo systemctl daemon-reload
  sudo systemctl enable --now wcp-server
  ```
- **Docker** writes a `Dockerfile` (source builds only) and
  `docker-compose.yml` (a named volume for `/data`, not a bind
  mount). Next steps it prints:
  ```
  docker compose up -d --build
  ```

To reverse this (stop the service, remove a leftover `swcp` from older
installs), `sudo bash
teardown.sh --mode bare|docker`. `--purge-data` additionally deletes
every user's data (irreversible); `--remove-user --user <name>`
additionally deletes the admin account `setup-ssh.sh` created.

## 3. Provision users and server-wide config

Once the server's running, install the `wcp` client on the same
machine and use `wcp add` / `wcp admin`. They find the install by
themselves — a running Docker container named `wcp`, then
`/var/lib/wcp` (a bare install, which needs sudo), then the
`wcp serve` data folder — or take `--docker <name>` / `--data-dir
<dir>`. `--host` gives the address devices use, which goes into the
join line:

```
sudo "$(command -v wcp)" add <name> --host <url>   # prints a join line
sudo "$(command -v wcp)" admin users
sudo "$(command -v wcp)" admin reset <name>        # lost device: new token + join line
sudo "$(command -v wcp)" admin quota <name> 2gb
sudo "$(command -v wcp)" admin retention 7
```

(Docker installs don't need sudo if your user can run `docker`.)
On each of the user's machines: `wcp join <line>`; from a signed-in
device, `wcp invite` prints a line for the next one, `wcp invite
--web` a link for a browser. Older installs may still have the
`swcp` script `--setup` used to write; it keeps working.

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

### A box with its own tunnel

A box set up with the `server` repo's `srv/setup.sh` runs its own
tunnel, so wcp stays on `127.0.0.1` and everything runs on that box:

```
sudo bash setup.sh --mode docker --addr 127.0.0.1:8081 \
    --data-dir /srv/wcp-data --tailnet-port 8443 --public-host wcp.example.com
sudo bash deploy.sh --local --host wcp.example.com
```

- `--data-dir` mounts a plain folder instead of a Docker volume, so a
  backup can copy it. Setup gives it to the image's user (uid 1000).
- `--tailnet-port` serves wcp to the tailnet with Tailscale Serve, which
  skips the tunnel's 100 MB request cap. Port 443 stays free for the
  box's own front page.
- `deploy.sh --local` writes the ingress fragment for `127.0.0.1:8081`,
  routes DNS to this box's tunnel and reloads it.
- `setup.sh`'s `verify` step checks the local address, the tailnet name
  and the public name.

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

After swapping the binary, `--update` restarts what still runs the old
one: the hotkey daemon, and the server `wcp serve --install` set up
(the systemd user unit; the Windows startup task, after checking this
account may start it so the server is never left down; on macOS it
prints the `sudo launchctl kickstart` command unless run as root).

To test an update before publishing a release, serve a folder holding
`tag` (the version to offer), `checksums.txt` (`sha256sum` output) and
the `wcp_<os>_<arch>[.exe]` binaries, built with
`-ldflags "-X main.version=<tag>"`, then:

```
WCP_UPDATE_FROM=http://<host>:<port> wcp --update
```

Install the older build into its own folder first and put it at the
front of `PATH`, so the real install is left alone.

### Betas: testing a build without promoting

A beta is a pre-release tagged on `dev`; `main` is left alone:

```
./promote.sh --beta            # preview the next beta tag (v0.1.2-beta.1, …)
./promote.sh --beta --push     # vet, test, docs check, tag dev's tip, push the tag
```

- The tag is the next patch release with `-beta.N`, counting up from the
  betas already tagged for it.
- The release workflow marks it a pre-release and tags the image
  `:<tag>` and `:beta`, never `:latest`.
- Plain installs and `wcp --update` use GitHub's latest release, which
  skips pre-releases, so only machines that ask get a beta:

```
wcp --update --beta                       # newest release, betas included
curl -fsSL <raw-url>/install.sh | bash -s -- --beta
irm <raw-url>/install.ps1 -OutFile i.ps1; ./i.ps1 -Beta
bash setup.sh --beta ...                  # server binary and image
```

- A beta counts as newer than the release before it, so a plain
  `wcp --update` keeps it; once the real release is out, a plain update
  moves to it.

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
sudo bash setup-ssh.sh --user wcp -k ~/.ssh/id_ed25519.pub
```

Then from your own machine, exit the console and:

```
ssh wcp@<vm1-lan-ip>      # the VM's regular/bridged IP, not Tailscale yet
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

curl -fsSL https://raw.githubusercontent.com/dhavids/wcp/main/install.sh | bash
sudo "$(command -v wcp)" add alice --host http://<vm1-ts-ip>:8081
wcp join <the line it printed>
echo hello | wcp -p
wcp <code>
```

**VM 2 (Windows)** and **VM 3 (Ubuntu 22.04)** — client only, same
target, platform-appropriate install script:

```
irm https://raw.githubusercontent.com/dhavids/wcp/main/install.ps1 | iex    # Windows
curl -fsSL https://raw.githubusercontent.com/dhavids/wcp/main/install.sh | bash  # Ubuntu 22.04

wcp join <a line from wcp invite on VM 1>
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
this file and `COMMANDS.md`'s GENERATED blocks — never hand-edit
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

server --list-users
    list users with their storage use and cap
  -data-dir string
    	data directory (indexes + blobs) (default "/var/lib/wcp")

server --set-retention <days>
    set how many days temp codes last, e.g. 1 or 7d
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
    	data directory; in docker mode a host folder to mount, instead of a volume (default "/var/lib/wcp")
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
