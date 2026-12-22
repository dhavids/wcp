# wcp — dev notes

Internal only — this file is stripped out when `promote.sh` promotes
`dev` into `main` (same as `*_test.go` and `build.go`). If you're
looking for how to *use* wcp, see `README.md` instead.

This is the deploy runbook: what to do, in order, to stand up
`wcp-host` on a real box, start to finish.

## 1. Pick a deployment style, up front

Two styles, each with its own dependency on the server side —
`--setup`'s `-network` flag checks/wires the right one so step 2
doesn't need separate manual prep per style:

| Style | `-network` value | What it needs |
|---|---|---|
| Tailscale only | `tailscale` | `tailscale` installed and `tailscale up` already run on this box — `-network tailscale` checks both and binds `-addr` to the tailnet IP automatically. No domain involved. |
| Public (real domain) | unset | `setup.sh --public-host` (step 4): wcp listens on `127.0.0.1:8081` and the box's own Cloudflare tunnel publishes it, bare or Docker. |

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

`--harden` additionally runs `utils/sh/harden.sh`: apt upgrade and
unattended-upgrades, ufw (deny incoming except OpenSSH and
`tailscale0`), fail2ban, and key-only SSH through a
`sshd_config.d/00-harden.conf` drop-in (it asks before restarting sshd,
then writes `/etc/wcp-hardened`). It runs on its own too, with
`--only`/`--skip`/`--start` over `baseline`, `firewall`, `ssh-harden`.
Optional — skip it for a first pass. `--only`/`--skip`/
`--start` (step names: `create-user`, `harden`) resume a run that
failed partway through.

Once that's done, SSH in as the new user and build (or download) the
`server` binary into this directory, then:

```
sudo bash setup.sh --mode bare --network tailscale
sudo bash setup.sh --mode docker --public-host wcp.example.com
```

setup.sh only fetches wcp into `bin/` and runs `bin/wcp setup server -d`
with the same options; with wcp installed, `sudo "$(command -v wcp)"
setup server -d --mode bare ...` does the same, copying itself to
`/opt/wcp/bin/wcp` (unless that copy is newer). Its steps are
`install-req`, `copy` (setup.sh's `fetch-server`), `generate`, `up`,
`adopt`, `serve`, `tunnel`, `routes`, `verify` (`--list-steps`), and
`--only`/`--skip`/`--start` resume a run that failed partway through.
install-req runs `utils/sh/install-req.sh`, built into wcp. Calling
`bin/wcp --server --setup` directly still writes the files alone for
anyone who'd rather do the rest by hand — see `server --help`'s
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

To reverse this, `sudo "$(command -v wcp)" rm server` stops and removes
the service or container, the Tailscale Serve port and the cloudflared
setup wrote (and a leftover `swcp` from older installs); `sudo bash
teardown.sh` runs it too. `--purge-data` additionally deletes every
user's data (irreversible); teardown.sh's `--remove-user --user <name>`
additionally deletes the admin account `setup-ssh.sh` created.

## 3. Provision users and server-wide config

Once the server's running, install the `wcp` client on the same
machine and use `wcp add` / `wcp admin`. They find the install by
themselves — a running Docker container named `wcp`, then
`/var/lib/wcp` (a bare install, which needs sudo), then the
personal server's data folder — or take `--docker <name>` / `--data-dir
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

## 4. Public exposure (Cloudflare Tunnel)

Only for a public hostname; the `tailscale` style skips this. The box
runs its own tunnel, wcp stays on `127.0.0.1`, and `setup.sh` does the
wiring in its `tunnel` step:

```
sudo bash setup.sh --mode docker --addr 127.0.0.1:8081 \
    --data-dir /srv/wcp-data --public-host wcp.example.com
```

- **Login route** (default): installs cloudflared from its release
  `.deb` if needed, runs `cloudflared tunnel login` once (prints a link;
  the cert lands in `/root/.cloudflared/cert.pem`), creates the tunnel
  `wcp-<hostname -s>` with its credentials in
  `/etc/cloudflared/<name>.json` (or fetches them with `tunnel token
  --cred-file` when the tunnel outlived the box), writes
  `/etc/cloudflared/config.yml` headed `# Written by wcp's setup.sh`,
  runs `cloudflared tunnel route dns` (`--overwrite-dns` moves a name
  that routes to another tunnel today), and installs or restarts the
  `cloudflared` service. A config without that header, or a token-run
  service, belongs to something else: setup refuses unless that config
  already serves the hostname (`--skip tunnel` leaves it alone).
  `teardown.sh` stops a cloudflared setup wrote and prints how to delete
  the tunnel and DNS record, which it leaves in the account.
- **Token route** (`--cloudflare-token <t>`, or `-` to paste it): for a
  tunnel made in the Cloudflare dashboard. Installs cloudflared from its
  release `.deb` if needed and runs `cloudflared service install <t>`;
  the hostname → `http://127.0.0.1:8081` mapping is set in the
  dashboard. Refused on a box that already runs a cloudflared service.
- `--data-dir` mounts a plain folder instead of a Docker volume, so a
  backup can copy it. Setup gives it to the image's user (uid 1000).
- The `serve` step serves wcp to the tailnet with Tailscale Serve, which
  skips the tunnel's 100 MB request cap. With `--public-host` it picks
  the port itself when the box is on a tailnet with HTTPS on (its
  `CertDomains` in `tailscale status --json`): 443, or 8443 when 443
  serves something else, reusing a port that already proxies to wcp.
  `--tailnet-port PORT|none` overrides it.
- `verify` checks the local address, the tailnet name and the public
  name; the public check resolves through Cloudflare's DNS over HTTPS
  and retries for a minute, since a fresh record may not resolve yet.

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
  `wcpw_windows_amd64.exe` (the same client built with
  `-H=windowsgui`, which the hotkey daemon runs from so Windows opens
  no terminal for it), `wcp-server_linux_<arch>` for amd64+arm64, all stamped with the tag
  (`--version`), writes `checksums.txt` and publishes the release. It
  also pushes `ghcr.io/dhavids/wcp-server:<tag>` and `:latest` for
  amd64+arm64.
- The first image push creates the ghcr package; check under the
  repo's Packages that it is public, or `docker compose pull` needs a
  login.
- `setup.sh` downloads the release's `wcp` into `bin/` and runs its
  `setup server -d`; the service runs it as `wcp --server` (the separate
  `wcp-server` assets stay published for older setup.sh copies), and
  Docker mode then pulls the matching image (`--build` builds from
  source instead).
- `--only`/`--skip` (comma-separated step names: `check`, `test`,
  `docs`, `promote`, `push`, `release`) resume a run that failed
  partway through instead of replaying everything.

`wcp update` self-updates an end user's install the same way —
checks the latest release, verifies, swaps in place — no separate
update script needed. `wcp uninstall` reverses `install.sh`/
`install.ps1`: removes `wcp` and the `wcpc`/`wcpp`/`wcpv` aliases
from wherever they're installed. Also no separate script — unlike
installing, nothing here needs network access.

After swapping the binary, `wcp update` restarts the hotkey daemon. A
server keeps its own copy of wcp and is left running: `wcp update server
[beta]` moves it on, by stopping it, copying this wcp in, pointing its
unit, LaunchDaemon or start-up task at the copy, starting it, and putting
the copy before back if it answered before and stops answering. It
refuses a dev build, a beta without `beta`, or an older version unless
`--force`. Each install records how it runs in a `server.json`:

| Installed by | server.json | Its copy of wcp |
|---|---|---|
| `sudo wcp setup server -d` / setup.sh | `/etc/wcp/server.json` | `/opt/wcp/bin/wcp` |
| `wcp setup server -d`, Linux | `~/.local/share/wcp/server.json` | `~/.local/share/wcp/server/wcp` |
| `wcp setup server -d`, macOS | `/Library/Application Support/wcp/server.json` | `…/wcp/server/wcp` |
| `wcp setup server -d`, Windows | `%ProgramData%\wcp\server.json` | `%ProgramFiles%\wcp\server\wcp.exe` |

An install from before `server.json` is read from its unit, LaunchDaemon
or task, and its first `wcp update server` moves it over (a setup.sh
unit's `wcp-server` becomes `wcp --server`). Until then `wcp update`
still restarts a personal server that runs the installed wcp itself.
`wcp get|start|stop|restart|rm server` act on the system server under
sudo or when it is the only one, else on the personal one, and print
the sudo or admin-shell command when they need rights this shell lacks.
`wcp serve [--install|--uninstall]` still works, and names its new form.

To test an update before publishing a release, serve a folder holding
`tag` (the version to offer), `checksums.txt` (`sha256sum` output) and
the `wcp_<os>_<arch>[.exe]` binaries (and `wcpw_windows_amd64.exe` for
Windows), built with
`-ldflags "-X main.version=<tag>"`, then:

```
WCP_UPDATE_FROM=http://<host>:<port> wcp update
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
- Plain installs and `wcp update` use GitHub's latest release, which
  skips pre-releases, so only machines that ask get a beta:

```
wcp update beta                           # newest release, betas included
curl -fsSL <raw-url>/install.sh | bash -s -- --beta
irm <raw-url>/install.ps1 -OutFile i.ps1; ./i.ps1 -Beta
bash setup.sh --beta ...                  # server binary and image
```

- A beta counts as newer than the release before it, so a plain
  `wcp update` keeps it; once the real release is out, a plain update
  moves to it.

## 6. Final check

Confirm retrieval works through whichever path you set up — directly
over the tailnet or through the domain — before
calling the deploy done:

```
echo hello | wcp --host <endpoint> -p
wcp --host <endpoint> <code>
```

## 7. First real test matrix: tailscale, three VMs

First real-hardware pass, tailscale style (simplest — no domain
involved). Three VMs on one tailnet: an Ubuntu Server VM runs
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

# setup.sh fetches the release wcp into bin/; or: go build -o bin/wcp ./client
sudo bash setup.sh --mode bare --network tailscale
sudo cp ./wcp-server.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now wcp-server

curl -fsSL https://raw.githubusercontent.com/dhavids/wcp/dev/install.sh | bash
sudo "$(command -v wcp)" add alice --host http://<vm1-ts-ip>:8081
wcp join <the line it printed>
echo hello | wcp -p
wcp <code>
```

**VM 2 (Windows)** and **VM 3 (Ubuntu 22.04)** — client only, same
target, platform-appropriate install script:

```
irm https://raw.githubusercontent.com/dhavids/wcp/dev/install.ps1 | iex    # Windows
curl -fsSL https://raw.githubusercontent.com/dhavids/wcp/dev/install.sh | bash  # Ubuntu 22.04

wcp join <a line from wcp invite on VM 1>
echo hello | wcp -p
wcp <code>
```

Once the basic round trip works on each, also exercise `wcpc`/`wcpp`/
`wcpv` against the real OS clipboard, `wcp set hotkey all on`,
and (once a real release exists) `wcp update`/`wcp uninstall`.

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

server --set-routes
    record the public and tailnet addresses devices use
  -data-dir string
    	data directory (indexes + blobs) (default "/var/lib/wcp")
  -public string
    	the public https address, or none to clear it
  -tailnet string
    	the tailnet https address, or none to clear it

server --set-debug
    log every request with its time for a while
  -data-dir string
    	data directory (indexes + blobs) (default "/var/lib/wcp")
  -for string
    	how long to log every request with its time, e.g. 10m (at most 24h), or off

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
  -mode string
    	install mode: bare or docker (prompted if omitted)
  -network string
    	deployment style: tailscale (bind to this box's tailnet IP)

server --version
    print this build's version

```
<!-- END GENERATED: server --help -->
