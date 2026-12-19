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
default temporary window (self-hosted backend only).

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
  wcp serve [--install|--uninstall]   host a server on this machine's tailnet IP
  wcp add <user> [--login]       on the server: create a user, print a join line
  wcp join <line>                sign this device in with a join line
  wcp invite                     print a join line for another of your devices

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
  wcp set token <token>  store the wcp-host access token (swcp --add-user
                         prints it); checked like set user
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
