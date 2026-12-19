# wcp

wcp is a **web-based command-line tool for sharing files, text, and
stdin across machines**: upload something, get back a short code, and
`wcp <code>` pulls it back anywhere. Uploads are client-side encrypted
by default (the server never sees plaintext) and go to your own
self-hosted `wcp-host` server.

It can also **act as a clipboard across machines**: `wcpc`/`wcpp`/
`wcpv` are the same binary under a clipboard-focused workflow —
`wcpc` uploads whatever's on your local clipboard right now, `wcpp`/
`wcpv` pull the most recent one back down on another machine — no
code to type or pass around. `wcp set hotkey copy on` and `wcp set
hotkey paste on` each bind one action to a global hotkey (default
`ctrl+alt+c`/`ctrl+alt+v`) — run once per action, so enabling both
means running it twice. `wcp -p` stores permanently instead of the
default 24-hour window.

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
name you run it as picks the mode (see Usage below). Already have Go?
`go install github.com/dhavids/wcp/client@latest` works too, just
without the aliases.

## Host your own server

One machine runs the server; every device (including that one) runs
`wcp`. The simplest setup keeps everything on your
[Tailscale](https://tailscale.com) tailnet: nothing is exposed to the
internet, there is no domain or certificate to set up, and Tailscale
encrypts the traffic between your devices.

On the machine that will host:

```
wcp serve --install          # serve on this machine's Tailscale IP, now and at every login
wcp add alice --login        # create alice, sign this machine in, print a join line
```

On each other device, run the line `wcp add` printed:

```
wcp join 100.101.102.103:8081/alice/j4kq9z-Xh3kP2...
```

A join line carries everything a device needs (server address, user,
access token and encryption key), works **once, for 20 minutes**, and
is replaced by any newer one. To add another device later, run
`wcp invite` on one that's already signed in.

`wcp serve` options:

- no options: run in this terminal (Ctrl+C stops it)
- `--install` / `--uninstall`: start at every login (systemd on Linux,
  launchd on macOS, the Run key on Windows), or remove that
- `--port N`: listen on another port (default 8081)
- `--host <ip>`: listen on this address instead of the Tailscale IP,
  e.g. a LAN address. Outside the tailnet the traffic is plain http, so
  wcp warns you; file contents stay encrypted either way

Only one server can use a data folder at a time: a second one exits
straight away and names the first.

### Codes

| Code | What | Who can fetch it |
|---|---|---|
| `t1`, `t2`, … | temporary (24h), the default | you |
| `p0`, `p1`, … | permanent (`-p`) | you |
| `s` + 5 characters | a share (`-w`), 24h, with its own throwaway key | anyone with the code and key |
| buffer | the clipboard slot (`wcpc` / `wcpp` / `wcpv`) | you |

Others fetch your codes as `alice/t1`; a share as `alice/s4kq9z-<key>`.

### In a browser

The server also serves a web page at its own address:

- **Share links:** `wcp -w file` prints a browser link
  (`http://<server>/alice/s4kq9z#<key>`). The key sits after `#`, which
  browsers never send to the server; the page decrypts in the browser.
- **Your page** (`http://<server>/alice`): run `wcp invite --web` on a
  signed-in device, open the link it prints, and choose a PIN. From then
  on the page lists your temporary and permanent files and your buffer,
  opens them, and uploads text or files (up to 100 MB). Five wrong PINs
  sign that browser out.

### Managing the server

On the server machine:

```
wcp admin users                  # users with their storage use and cap
wcp admin reset alice            # new token + join line; signs out all of alice's devices
wcp admin quota alice 2gb        # storage cap (default 1 GiB)
wcp admin retention 24h          # how long temp codes last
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

Neither is removed from autostart: the server starts again at the next
login or with `wcp serve`, the hotkey daemon at the next login or when a
hotkey is turned on. `wcp serve --uninstall` removes the server's
autostart.

If a device can't get through, wcp says whether no server is running at
that address or the machine can't be reached at all.

### A public server

To reach the server from outside your tailnet (a VPS, or a home box
behind a Cloudflare Tunnel), `setup.sh` installs it as a system service
or a Docker container; see `setup.sh --help`. Manage it with the same
`wcp add` / `wcp admin` on that machine.

## Usage

<!-- BEGIN GENERATED: wcp -h (build.go) -->
```
wcp — web-based sharing of files, text, and stdin via a short code;
also works as a clipboard across machines (wcpc/wcpp/wcpv).

Usage:
  wcp <file>                     upload a file
  wcp some words here            upload text
  echo text | wcp                upload stdin
  wcp                            read stdin; use this for MULTI-LINE text
  wcp <code>                     retrieve; falls back to uploading on a miss
  wcp . <code|url>               retrieve; errors on a miss
  wcp <code|url> -o <file>       retrieve and save under a chosen name
  wcp <user>/<code>              retrieve a wcp-host code someone else holds
  wcp check temp|perm [all|range <a>-<b>]   list your wcp-host entries
  wcp serve [--install|--uninstall] [--host <ip>] [--port N]
                                 host a server on this machine's tailnet IP,
                                 or on --host
  wcp add <user> [--login]       on the server: create a user, print a join line
  wcp admin users|reset|quota|retention   on the server: manage users
  wcp join <line>                sign this device in with a join line
  wcp invite                     print a join line for another of your devices
  wcp invite --web               print a link that signs a browser in
  wcp stop [server|client]       stop this machine's server, hotkey daemon,
                                 or both

Options:
      --host <url>       use this wcp-host server instead of the stored one
  -e, --encrypt          force client-side encryption
  -u, --plain            force no encryption
  -p, --permanent        store permanently on the self-hosted backend
  -w, --share            share on the self-hosted backend as a public s code
                         with a throwaway key, for anyone to fetch for 24h
  -c, --clipboard        upload the clipboard contents (takes no arguments)
      --copy             copy the code even when output is redirected
  -n, --no-copy          do not copy the code to the clipboard
  -k, --key-len <n>      encryption key length, 12 to 64 (default 12)
  -l, --link             print the full URL instead of the short code
  -f, --force            encrypt a file of any type, up to 100 MB
  -a, --accumulate       append stdin, text or the clipboard to the buffer
                         with nothing to append, shows the buffer instead
  -s, --send             upload the accumulated buffer and clear it
      --clear            empty the buffer without uploading
      --full             with -a, show the whole buffer, not head and tail
      --update           self-update to the latest release; from a repo
                         clone (./wcp --update), copies this build instead
      --uninstall        remove wcp and the wcpc/wcpp/wcpv aliases from PATH
  -v, --version          print this build's version
  -z, --no-stored-key    ignore the stored key for this run
  -d, --download-dir <dir>  save a retrieved file here instead of the
                         default (created if missing; falls back to the
                         default and prints that path if it can't be
                         created)
  -h, --help             show this help

Identity (no flags of their own):
  wcp set key [key]      store a key (20+ chars); with no value, generate one
  wcp get key            print the stored key
  wcp clear key          forget the stored key
  wcp set user <name>    store a username, checked against the configured
                         wcp-host server once a token is set too
  wcp get user           print the stored username
  wcp clear user         forget the stored username
  wcp set host <url>     store the wcp-host server to talk to
  wcp get host           print the stored host
  wcp clear host         forget the stored host
  wcp set token <token>  store the wcp-host access token (wcp join sets
                         it for you); checked like set user
  wcp get token          print the stored token
  wcp clear token        forget the stored token
  wcp set crid <value>   store a <username>-<key> pair in one call
  wcp get crid           print username and key as <username>-<key>
  wcp clear crid         forget both username and key
  wcp set download-path <dir>   always save retrieved files here
  wcp get download-path         print the stored path (or the default)
  wcp clear download-path       forget it, back to the default
  wcp set hotkey copy|paste on [combo]   enable a global hotkey (default
                         ctrl+alt+c for copy, ctrl+alt+v for paste); copy
                         uploads the clipboard, paste pulls the wcp-host
                         buffer slot
  wcp set hotkey copy|paste off          disable it
  wcp get hotkey         print both actions' on/off state and combo
  wcp clear hotkey       reset both combos to their defaults
  wcp get history [n]    show the last n logged commands (default 5)

Env: WCP_PLAIN=1, WCP_KEY_LEN, WCP_NO_COPY=1
```
<!-- END GENERATED: wcp -h -->
