# wcp

Share files, text and command output between your machines from the
command line: upload something, get a short code, and `wcp <code>`
fetches it anywhere. It also works as a clipboard across machines.

Everything is encrypted on your device before it's sent, and goes to a
server you run yourself: a home machine, a VPS, or any box your devices
can reach.

[Watch it in 8 seconds](docs/demo.mp4): a file sent from Linux, picked
up on Windows, and there on the web page too.

## Install

Linux/macOS:

```
curl -fsSL https://raw.githubusercontent.com/dhavids/wcp/dev/install.sh | bash
```

Windows (PowerShell):

```
irm https://raw.githubusercontent.com/dhavids/wcp/dev/install.ps1 | iex
```

Either one fetches the latest release, verifies its checksum, and
puts `wcp` plus the `wcpc`/`wcpp`/`wcpv` aliases on your `PATH` — the
name you run it as picks the mode. Already have Go?
`go install github.com/dhavids/wcp/client@latest` works too, just
without the aliases.

## Host your own server

One machine runs the server; every device (including that one) runs
`wcp`. Pick how your devices reach it:

- **Private, over [Tailscale](https://tailscale.com):** only devices on
  your tailnet can reach the server. There is no domain or certificate
  to set up and nothing is open to the internet. Start here if all your
  devices can run Tailscale.
- **Public, through [Cloudflare](https://www.cloudflare.com):** the
  server gets an address on your own domain, such as
  `https://wcp.example.com`, that works from anywhere, including the
  browser of someone you share a file with. See
  [A public server](#a-public-server). It can be reachable over
  Tailscale as well, for large uploads.

The quickest start, on a machine that's on your tailnet:

```
wcp setup server -d          # start the server now, and whenever this machine starts
wcp add user alice --login   # create user alice, sign this machine in as alice, print a join line
```

Then on alice's other device, run the line `wcp add` printed:

```
wcp join 100.101.102.103:8081/alice/j4kq9z-Xh3kP2...
```

A join line carries everything a device needs (server address, user,
access token and encryption key). It works **once, for 30 minutes**,
and any newer line for the same user replaces it. `wcp invite --expires 2h`
makes a line that waits longer, up to 24 hours.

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
| give someone an account, e.g. jones | `wcp add user jones`, then send them the line | the server |
| add another device of jones's | `wcp invite` (no name: it's for whoever that device is signed in as) | any device already signed in as jones |
| let jones back in after losing a device, or all of them | `wcp admin reset jones`, then send them the line | the server |

`wcp invite --web` does the same as `wcp invite` for a browser.

A line from `wcp invite` carries jones's encryption key, so the new
device can open their files straight away. The server never holds
anyone's key, so a line from `wcp admin reset` comes without one:

- **A device was lost or stolen:** `wcp admin reset jones` signs out
  all of jones's devices and browsers. Each one that's still in hand
  joins again with the new line and keeps its key. On a new device,
  also copy the key across: `wcp get key` on one of jones's devices,
  `wcp set key <key>` on the new one.
- **Every device is gone:** the key went with them, and files uploaded
  before can't be opened. After joining, `wcp set key` makes a new key.

### Running the server

`wcp setup server` options:

- no options: run in this terminal (Ctrl+C stops it)
- `-d` (or `--daemon`): start it now in the background, and again
  whenever the machine starts, before anyone logs in. It runs as you,
  and keeps its data in your own folder. `wcp rm server` stops it and
  removes that.
- `--port N`: listen on another port (default 8081)
- `--host <ip>`: listen on this address instead of the Tailscale IP,
  e.g. a LAN address. Outside the tailnet the traffic is plain http, so
  wcp warns you; file contents stay encrypted either way

Starting with the machine needs admin rights once, when you install:

- **Windows:** run `wcp setup server -d` (and `wcp rm server`) in an
  administrator shell. It adds a start-up task; no password is stored.
- **macOS:** `sudo "$(command -v wcp)" setup server -d` (likewise for
  `rm server`). It adds a launchd daemon that runs as you.
- **Linux:** run `wcp setup server -d` as yourself, logged in directly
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
  (up to 100 MB; pick several to send them as one zip, or a code each).
  Five wrong PINs sign that browser out.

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
them with sudo), then your own server's data. `--docker <name>` or
`--data-dir <dir>` pick one; `--host <url>` sets the address that goes
into join lines.

### Running and updating the server

```
wcp get server      # what this machine's server runs, its version, and
                    # whether it answers
wcp stop server     # stop it (wcp stop client: the hotkey daemon; wcp stop: both)
wcp start server    # start it again
wcp restart server
wcp update server   # move it to this wcp's version (beta: a test build)
```

The server keeps its own copy of wcp, so `wcp update` changes only the
wcp you use: `wcp update server` (or `wcp update server beta`) then moves
the server on, and puts the old version back if the new one doesn't
answer. These work for your own server and for the system one (see
[A public server](#a-public-server)). When one needs admin rights (the
system server, and on macOS and Windows), wcp stops and prints the
command to run with sudo or in an administrator shell.

A stopped server starts again when the machine restarts. `wcp rm server`
stops it starting with the machine; its data stays unless you add
`--purge-data`.

If a device can't get through, wcp says whether no server is running at
that address or the machine can't be reached at all.

### When wcp is slow

```
wcp set debug 10m   # for 10 minutes, log each step's time
wcpc                # ...do what is slow, from the terminal or a hotkey
wcp get log         # the steps: clipboard reads, the tailnet check, DNS,
                    # connect, TLS, sending, the reply, the whole command
wcp send log        # send the log to your account as a temp code, to open
                    # on another device (-1: the older one; all: every
                    # wcp log, zipped)
wcp clear debug     # stop early
```

The log keeps times, sizes and route names only, never text, keys or
codes. On the server, `wcp admin debug 10m` does the same per request.

### A public server

A public server runs on a Linux machine (a VPS, or a box at home) and
is published through a free Cloudflare Tunnel: Cloudflare carries the
traffic to it, so no port is opened on the firewall and there is no
certificate to manage. You need a domain of your own.

**1. Put your domain on Cloudflare** (once per domain):

1. Sign in at [dash.cloudflare.com](https://dash.cloudflare.com), add
   your domain and choose the Free plan.
2. Cloudflare shows two nameservers. At the company you bought the
   domain from, replace the domain's nameservers with those two (turn
   off DNSSEC there first, if it is on).
3. Wait until Cloudflare lists the domain as **Active**; it emails you.
   This takes minutes to a day.

Cloudflare then runs all of the domain's DNS, so setup can add the
server's record itself. Don't add a record for the server's name by
hand.

**2. Install the server** on the machine, as a user that can use
`sudo`. Pick bare (simplest: one program run as a system service) or
Docker (if the machine already runs containers):

```
curl -fsSL https://raw.githubusercontent.com/dhavids/wcp/dev/setup.sh |
  sudo bash -s -- --mode bare --public-host wcp.example.com
```

For Docker, use `--mode docker` instead. setup.sh fetches wcp into
`/opt/wcp/bin` and hands over to it; with wcp already installed, the
same setup is `sudo "$(command -v wcp)" setup server -d --mode bare
--public-host wcp.example.com` (`wcp setup server -h` lists the
options). Setup keeps its files in `/opt/wcp`; run the same line again
to change its options. If the machine already runs your own server
(`wcp setup server -d` without sudo), setup offers to move its users and
files into the new one, so nobody has to sign up again.

The first time, setup prints a Cloudflare link: open it in any browser,
sign in, pick your domain and authorize. Setup then creates the tunnel
and the DNS record, starts the server, and checks that
`https://wcp.example.com` answers. If the name already points somewhere
else, setup says so; rerun with `--overwrite-dns` to move it.

On a fresh VPS where you only have root, create that sudo user first
with `setup-ssh.sh` (run it the same way, `--help` lists its options); its `--harden` also turns on
a firewall, fail2ban and key-only SSH, which suits a public machine.

**3. Add users** with the wcp client on the same machine, passing the
public address so join lines use it:

```
curl -fsSL https://raw.githubusercontent.com/dhavids/wcp/dev/install.sh | bash
sudo "$(command -v wcp)" add user alice --host https://wcp.example.com   # bare
wcp add user alice --host https://wcp.example.com                        # Docker
```

Then `wcp join <line>` on each of alice's devices, as above.

**Also over Tailscale** (optional): through Cloudflare an upload can be
up to about 75 MB. On a machine that's on your tailnet, setup also
serves wcp at its tailnet name, `https://<machine>.<tailnet>.ts.net`,
once HTTPS is on for the tailnet: turn it on once at
[login.tailscale.com/admin/dns](https://login.tailscale.com/admin/dns)
and run the same setup line again. Devices then use the tailnet address
whenever they can reach it, for larger uploads, and the public one
otherwise. `--tailnet-port 8443` picks the port (443 by default), and
`--tailnet-port none` turns this off.
Codes and links you hand out always use the public address. To change
the addresses later:

```
wcp admin routes                                  # show them
wcp admin routes --tailnet https://box.ts.net:8443
wcp admin routes --public none                    # clear one
```

**Limit failed guesses** (recommended): in the Cloudflare dashboard,
under your domain's Security → WAF → Rate limiting rules, add a rule
(the free plan allows one) for the server's hostname that blocks an
address making more than 60 requests in 10 seconds. wcp itself also
blocks an address after 20 wrong guesses in 10 minutes.

**A tunnel made in the dashboard instead:** create it under Zero Trust →
Networks → Tunnels, then pass `--cloudflare-token -` to setup and paste
its token. Give the tunnel the public hostname in the dashboard, with
the service `http://127.0.0.1:8081`.

**Removing it:** `sudo "$(command -v wcp)" rm server` stops the server
and the tunnel, and prints how to delete the tunnel and DNS record from
your Cloudflare account (`sudo bash /opt/wcp/teardown.sh` does the same).
Data stays unless you add `--purge-data`.

## Common Commands

Uploading and fetching are just `wcp <file>` and `wcp <code>`. Everything
else reads `wcp <action> <kind>`, such as `wcp list inbox` or
`wcp send log`, and the other way round works too (`wcp inbox list`).
`wcp help inbox` (or `wcp inbox -h`) explains one kind.

```
wcp report.pdf                 # upload a file → alice/1a (kept a day)
wcp some words here            # upload text
journalctl -n 50 | wcp         # upload a command's output
wcp -p notes.md                # keep it permanently → alice/p0
wcp a.pdf b.jpg photos/        # several files and folders → one zip code
wcp -e a.pdf b.jpg             # …or a code each
wcp -w photo.jpg               # share with anyone: a code with its own key, and a browser link
wcp --once photo.jpg           # a share that works for one download, then is gone

wcp 1a                         # fetch your own code (files go to Downloads, or ~/wcp)
wcp -u 1b                      # fetch a zip and extract it into a folder
wcp alice/s4kq9z-<key>         # fetch a share someone sent you
wcp list codes                 # your codes by day, and today's day number
wcp rm 3b p2                   # delete codes (asks first for permanent ones)
wcp share 3b                   # share one of your codes: new s code and key, 24h
```

Windows PowerShell 5.1 pipes text to programs as ASCII, so accents and
emoji become `?`. Run `$OutputEncoding = [Text.UTF8Encoding]::new()`
first (or put it in your profile), or use PowerShell 7.

To another user on the same server, sealed so only their devices can
open it:

```
wcp post bob report.pdf        # into bob's inbox (bob runs wcp list inbox once first)
wcp list inbox                 # what others sent you; wcp open inbox 1 opens it
wcp keep inbox 1               # move it to a temp code (-p for permanent)
```

To get a file from someone who doesn't use wcp:

```
wcp add request --note "the invoice"   # prints a link; they open it, pick files, send
wcp list requests                      # your links and whether they were used
```

The link works once, for 24 hours unless `--expires` says otherwise, and
needs no login. Several files arrive as one zip. What they send lands
in your inbox (`wcp list inbox`). Your web page has a
"Request a file" box that does the same, and an Inbox list with Open,
Keep and Delete.

On more than one server:

```
wcp join <line>                # a second join line adds a server
wcp list hosts                 # list them; * is the one in use,
                               # with the route (tailnet or public)
wcp switch cp-test             # use another (by number, name or URL)
wcp leave 2                    # sign this device out of one
```

An upload that can't reach its server is queued and goes out by itself
once the server answers (`wcp list queue` lists them). Clipboard pushes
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

## Support

wcp is free and stays free. If it saves you time, you can
[buy me a coffee](https://buymeacoffee.com/druzeey).
