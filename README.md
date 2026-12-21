# wcp

Share files, text and command output between your machines from the
command line: upload something, get a short code, and `wcp <code>`
fetches it anywhere. It also works as a clipboard across machines.

Everything is encrypted on your device before it's sent, and goes to a
server you run yourself: a home machine, a VPS, or any box your devices
can reach.

## Install

Linux/macOS:

```
curl -fsSL https://raw.githubusercontent.com/dhavids/wcp/main/install.sh | bash
```

Windows (PowerShell):

```
irm https://raw.githubusercontent.com/dhavids/wcp/main/install.ps1 | iex
```

Either one fetches the latest release, verifies its checksum, and
puts `wcp` plus the `wcpc`/`wcpp`/`wcpv` aliases on your `PATH` — the
name you run it as picks the mode. Already have Go?
`go install github.com/dhavids/wcp/client@latest` works too, just
without the aliases.

## Host your own server

One machine runs the server; every device (including that one) runs
`wcp`. There are a few ways to reach it:

- **Over [Tailscale](https://tailscale.com)** (the default for
  `wcp serve`): nothing is exposed to the internet, there is no domain
  or certificate to set up, and Tailscale encrypts the traffic between
  your devices.
- **On another address** with `wcp serve --host <ip>`, such as your LAN.
- **As a public server** on a VPS or behind a tunnel; see
  [A public server](#a-public-server) below.

The quickest start, on a machine that's on your tailnet:

```
wcp serve --install          # start the server now, and whenever this machine starts
wcp add alice --login        # create user alice, sign this machine in as alice, print a join line
```

Then on alice's other device, run the line `wcp add` printed:

```
wcp join 100.101.102.103:8081/alice/j4kq9z-Xh3kP2...
```

A join line carries everything a device needs (server address, user,
access token and encryption key). It works **once, for 20 minutes**,
and any newer line for the same user replaces it.

The device keeps the token and key in files only you can read. On a
desktop, `wcp set keychain on` also seals them with the OS keychain
(Windows DPAPI, macOS Keychain, or the Linux keyring through
`secret-tool`); leave it off on machines you only reach over SSH.

### Users and devices

Each device is signed in as **one user**. The server can host many
users, whoever the server machine itself is signed in as (`--login`
signs it in; without it, it isn't signed in as anyone).

| You want to | Run | On |
|---|---|---|
| give someone an account, e.g. jones | `wcp add jones`, then send them the line | the server |
| add another device of jones's | `wcp invite` (no name: it's for whoever that device is signed in as) | any device already signed in as jones |
| let jones back in after losing a device, or all of them | `wcp admin reset jones`, then send them the line | the server |

`wcp invite --web` does the same as `wcp invite` for a browser.
`wcp admin reset` is the only way to make a new line from the server:
it issues jones a new token, so all their devices and browsers are signed
out until they join again. The line has no encryption key (the server
never holds it, unless the server machine is itself signed in as
jones), so a device that rejoins keeps the key it already has.
A brand-new device needs the key copied over: `wcp get key` on one of
jones's devices, `wcp set key <key>` on the new one. If every device is
gone, so is the key, and their earlier files can't be opened.

### Running the server

`wcp serve` options:

- no options: run in this terminal (Ctrl+C stops it)
- `--install`: start it now in the background, and again whenever the
  machine starts, before anyone logs in. It runs as you, and keeps its
  data in your own folder. `--uninstall` stops it and removes that.
- `--port N`: listen on another port (default 8081)
- `--host <ip>`: listen on this address instead of the Tailscale IP,
  e.g. a LAN address. Outside the tailnet the traffic is plain http, so
  wcp warns you; file contents stay encrypted either way

Starting with the machine needs admin rights once, when you install:

- **Windows:** run `wcp serve --install` (and `--uninstall`) in an
  administrator shell. It adds a start-up task; no password is stored.
- **macOS:** `sudo "$(command -v wcp)" serve --install` (likewise for
  `--uninstall`). It adds a launchd daemon that runs as you.
- **Linux:** run `wcp serve --install` as yourself, logged in directly
  (SSH or the desktop, not `su`). Most systems let it start at boot
  with no admin step. Minimal servers without polkit need an admin once:
  wcp says so and prints the command (`sudo loginctl enable-linger
  <you>`); until then the server starts when you log in.

Only one server can use a data folder at a time: a second one exits
straight away and names the first.

### Codes

| Code | What | Who can fetch it |
|---|---|---|
| `1a`, `1b`, … | temporary (1 day), the default | you |
| `p0`, `p1`, … | permanent (`-p`) | you |
| `s` + 6 characters | a share (`-w`), 24h, with its own throwaway key; `--once` makes it one download | anyone with the code and key |
| buffer, `b2`…`b5` | the clipboard (`wcpc` / `wcpp` / `wcpv`): the last push, then the 4 before it, kept for the temp days | you |

A temporary code is the server's day, counted from 1 on its first
upload, then that day's uploads as letters: `1a` and `1b` on the first
day, `20c` for the third upload on day 20, and `20aa` after `20z`.

Others fetch your codes as `alice/1a`; a share as `alice/s4kq9z-<key>`.

### In a browser

The server also serves a web page at its own address:

- **Share links:** `wcp -w file` prints a browser link
  (`http://<server>/alice/s4kq9z#<key>`). The key sits after `#`, which
  browsers never send to the server; the page decrypts in the browser.
- **Your page** (`http://<server>/alice`): run `wcp invite --web` on a
  signed-in device, open the link it prints, and choose a PIN. From then
  on the page lists your temporary and permanent files and your buffer,
  opens and shares them (for 24h, or once), and uploads text or files
  (up to 100 MB). Five wrong PINs sign that browser out.

### Managing the server

On the server machine:

```
wcp admin users                  # users with their storage use and cap
wcp admin reset alice            # new token + join line; signs out all of alice's devices
wcp admin quota alice 2gb        # storage cap (default 1 GiB)
wcp admin retention 7            # how many days temp codes last (default 1)
wcp admin debug 10m              # log every request with its time for 10 minutes
wcp admin log -f                 # watch the request log
```

`wcp add` and `wcp admin` find the server by themselves: a Docker
container named `wcp`, then a system install in `/var/lib/wcp` (run
them with sudo), then the `wcp serve` data. `--docker <name>` or
`--data-dir <dir>` pick one; `--host <url>` sets the address that goes
into join lines.

### Stopping

```
wcp stop server     # stop this machine's server
wcp stop client     # stop the hotkey daemon
wcp stop            # both
```

Neither is uninstalled: the server starts again when the machine
restarts or with `wcp serve`, the hotkey daemon at your next login or
when a hotkey is turned on. `wcp serve --uninstall` stops the server
starting with the machine.

If a device can't get through, wcp says whether no server is running at
that address or the machine can't be reached at all.

### When wcp is slow

```
wcp debug 10m       # for 10 minutes, log each step's time
wcpc                # ...do what is slow, from the terminal or a hotkey
wcp log             # the steps: clipboard reads, the tailnet check, DNS,
                    # connect, TLS, sending, the reply, the whole command
wcp log send        # send the log to your account as a temp code, to open
                    # on another device (-1: the older one; all: every
                    # wcp log, zipped)
wcp debug off       # stop early
```

The log keeps times, sizes and route names only, never text, keys or
codes. On the server, `wcp admin debug 10m` does the same per request.

### A public server

To reach the server from anywhere, `setup.sh` installs it as a system
service or a Docker container and publishes it through a Cloudflare
Tunnel, so nothing is opened on the firewall:

```
sudo bash setup.sh --mode docker --public-host wcp.example.com
```

The tunnel comes from one of two places:

- **The [server](https://github.com/dhavids/server) repo** (default):
  setup uses your `~/server` checkout (updating it), or clones one into
  `/opt/wcp/server`. The first run on a box prints a Cloudflare login
  link; after that it adds the hostname and its DNS record itself.
- **A tunnel made in the Cloudflare dashboard:** add
  `--cloudflare-token -` and paste the tunnel's token. Then give the
  tunnel the public hostname in the dashboard, with the service
  `http://127.0.0.1:8081`.

Manage the server with the same `wcp add` / `wcp admin` on that
machine, passing the public address with `--host` so join lines use
it. Through Cloudflare an upload can be up to about 75 MB.

With both `--public-host` and `--tailnet-port`, setup tells the server
both addresses. Signed-in devices learn them and use the tailnet one
whenever they can reach it, so larger uploads go through there, and
the public one otherwise. Codes and links you hand out always use the
public address. To change the addresses later:

```
wcp admin routes                                  # show them
wcp admin routes --tailnet https://box.ts.net:8443
wcp admin routes --public none                    # clear one
```

## Common Commands

```
wcp report.pdf                 # upload a file → alice/1a (kept a day)
wcp some words here            # upload text
journalctl -n 50 | wcp         # upload a command's output
wcp -p notes.md                # keep it permanently → alice/p0
wcp -w photo.jpg               # share with anyone: a code with its own key, and a browser link
wcp --once photo.jpg           # a share that works for one download, then is gone

wcp 1a                         # fetch your own code (files go to Downloads, or ~/wcp)
wcp alice/s4kq9z-<key>         # fetch a share someone sent you
wcp check                      # list your codes by day, and today's day number
wcp rm 3b p2                   # delete codes (asks first for permanent ones)
wcp share 3b                   # share one of your codes: new s code and key, 24h
```

Windows PowerShell 5.1 pipes text to programs as ASCII, so accents and
emoji become `?`. Run `$OutputEncoding = [Text.UTF8Encoding]::new()`
first (or put it in your profile), or use PowerShell 7.

To another user on the same server, sealed so only their devices can
open it:

```
wcp post bob report.pdf        # into bob's inbox (bob runs wcp inbox once first)
wcp inbox                      # what others sent you; wcp inbox 1 opens it
wcp inbox keep 1               # move it to a temp code (-p for permanent)
```

To get a file from someone who doesn't use wcp:

```
wcp request --note "the invoice"   # prints a link; they open it, pick a file, send
wcp request list                   # your links and whether they were used
```

The link works once, for 24 hours unless `--expires` says otherwise, and
needs no login. What they send lands in `wcp inbox`. Your web page has a
"Request a file" box that does the same, and an Inbox list with Open,
Keep and Delete.

On more than one server:

```
wcp join <line>                # a second join line adds a server
wcp hosts                      # list them; * is the one in use,
                               # with the route (tailnet or public)
wcp switch cp-test             # use another (by number, name or URL)
wcp leave 2                    # sign this device out of one
```

An upload that can't reach its server is queued and goes out by itself
once the server answers (`wcp queue` lists them). Clipboard pushes
(`wcpc`) are never queued.

As a clipboard between machines:

```
wcpc                           # upload this machine's clipboard
wcpv                           # on another machine: put it on the clipboard
wcpp                           #   …or print it
wcpv 2                         # the push before that (the last 5 are kept)
wcp set hotkey copy on         # ctrl+alt+c copies the selection, then runs wcpc
wcp set hotkey clip on         # ctrl+alt+b runs wcpc on the clipboard as it is
wcp set hotkey paste on        # ctrl+alt+v runs wcpp
wcp set hotkey all on          # all three (all off turns them off)
```

Every command and option: `wcp -h`, or [COMMANDS.md](COMMANDS.md).
