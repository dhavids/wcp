# wcp command reference

The full output of `wcp -h`, then each topic as `wcp help <topic>` (or
`wcp <kind> -h`) prints it, kept in step with the code by `build.go`.
For setup and everyday use, see the [README](README.md).

<!-- BEGIN GENERATED: wcp -h (build.go) -->
```
wcp - send files, text and stdin between machines with a short code;
also a clipboard across machines (wcpc/wcpp/wcpv).

Usage:
  wcp <file>                     upload a file
  wcp <file|folder>...           upload several as one zip code (-e: a code
                                 each)
  wcp some words here            upload text
  echo text | wcp                upload stdin
  wcp                            read stdin; use this for multi-line text
  wcp <code>                     fetch; falls back to uploading on a miss
  wcp . <code|url>               fetch; errors on a miss
  wcp <code|url> -o <path>       fetch and save at a path (relative to this
                                 folder; a folder keeps the name)
  wcp <user>/<code>              fetch a code another user holds
  wcpc [<file>]                  push the clipboard (text or an image), or a
                                 file, to your buffer
  wcpp | wcpv [<n> | <code>]     pull the buffer, an older push (2 to 5, or b2
                                 to b5) or a code; wcpv puts text and images on
                                 the clipboard

Commands: wcp <action> <kind> [args]; wcp <kind> <action> works too.
  list codes [temp|perm|<day>]   your codes by day, and today's day number
  rm code <code>... [-y]         delete your own codes (asks first for p codes);
                                 wcp rm <code> works too
  share <code>                   share one of your codes: a new s code and key
  list inbox                     what others sent you
  open inbox <n> [-u]            open one; a file goes in <download path>/inbox,
                                 or at -o <path> (-u: unzip it)
  keep inbox <n> [-p]            move it to a temp (or permanent) code
  rm inbox <n>...                delete from your inbox
  post <user> <file|text>        send to another user's inbox, sealed for them
  add request [--note <text>] [--expires 24h] [--max 100mb]
                                 a one-time link anyone can use to send files to
                                 your inbox, without a login
  list requests                  your open links
  rm request <code>              close a link
  add host <line>                sign this device in with a join line (wcp join
                                 <line> works too)
  list hosts                     the servers this device is signed in to
  switch <n|name|url>            use another of them (hotkeys follow)
  leave [n|name|url]             sign this device out of one
  invite [--web] [--expires 2h]  a join line for another of your devices, or a
                                 link that signs a browser in (works once, for
                                 30 minutes or --expires, up to 24h)
  add draft <text>               add text (or stdin, or the clipboard) to your
                                 draft
  get draft [--full]             show it
  send draft | clear draft       upload it as one code, or empty it
  send buffer [<file>]           the same as wcpc
  get buffer [<n> | <code>]      the same as wcpp
  list queue                     uploads waiting for an unreachable server
  send queue | drop queue <n|all>
                                 retry them now, or give up on them
  set debug <time> | clear debug
                                 log each command's steps with their times for a
                                 while (e.g. 10m, at most 24h); get debug says
                                 whether it is on
  get log [n] [-f]               print the debug log (-f keeps printing)
  send log [-1 | all]            send the debug log (-1: the older one; all:
                                 every wcp log, zipped) as a temp code
  update [beta]                  self-update to the latest release (beta: the
                                 newest test build); from a repo clone (./wcp
                                 update), copies this build instead
  uninstall                      remove wcp and the wcpc/wcpp/wcpv aliases
  stop [client]                  stop the hotkey daemon; stop alone also stops
                                 this machine's server

Settings:
  set host <url> | get host | clear host
                                 the server this device talks to
  set key [<key>]                store a key (20+ characters); with none, make
                                 one
  get key | clear key            print or forget it
  set user <name>                store a username, checked against the server
                                 once a token is set too
  get user | clear user          print or forget it
  set token <token>              store the server access token (a join line sets
                                 it); checked like set user
  get token | clear token        print or forget it
  set keychain on|off            seal the token and key with the OS keychain
                                 (off by default; needs your desktop session, so
                                 not for SSH-only machines)
  get keychain                   say whether it is on
  set download-path <dir>        always save fetched files here
  get download-path              print it (or the default)
  clear download-path            back to the default
  set hotkey copy|clip|paste on [combo]
                                 enable one (defaults: copy ctrl+alt+c, clip
                                 ctrl+alt+b, paste ctrl+alt+v)
  set hotkey copy|clip|paste|all off
                                 disable one, or all (all on enables all three)
  get hotkey | clear hotkey      each one's state and combo, or reset every
                                 combo
  get history [n]                the last n commands (default 5)

On a server:
  setup server [-d] [--host <ip>] [--port N]
                                 host a server on this machine's tailnet IP, or
                                 on --host; -d keeps it running and starts it
                                 with the machine (wcp setup server -h lists
                                 every option)
  rm server [--purge-data]       stop it starting with the machine (the data
                                 stays unless --purge-data)
  get server                     the server installed here: what it runs, its
                                 version, and whether it answers
  start | stop | restart server  start, stop or restart it (says the sudo or
                                 admin-shell command when it needs one)
  update server [beta] [--force]
                                 move it to this wcp's version (beta: allow a
                                 test build)
  add user <name> [--login]      create a user, print a join line (--host <url>:
                                 the address in it)
  list users                     the server's users
  admin users|reset|quota|retention|log|routes|debug
                                 manage it (wcp help admin)

Options:
      --host <url>       talk to this server instead of the stored one
  -e, --each             with several files, a code for each, not one zip
  -p, --permanent        keep it permanently, as a p code
  -w, --share            share it as a public s code with a throwaway key, for
                         anyone to fetch for 24h
      --once             a share that works for one download, then is gone
  -c, --clipboard        upload the clipboard: text, or an image as
                         clipboard.png
  -k, --key-len <n>      encryption key length, 12 to 64 (default 12)
  -l, --link             print the full URL instead of the short code
  -f, --force            upload words that are short or look like a command
      --copy             copy the code even when output is redirected
  -n, --no-copy          do not copy the code to the clipboard
  -o, --output <path>    save a fetched file at this path (a folder keeps its
                         name)
  -d, --download-dir <dir>
                         save a fetched file in this folder instead of the
                         download folder (made if missing)
  -u, --unzip            extract a fetched .zip into a folder beside it
  -x, --to-clipboard     put a code's text or image on the clipboard, saving
                         nothing
      --full             with get draft, show all of it, not head and tail
  -v, --version          print this build's version
  -h, --help             show this help (wcp <kind> -h: that kind's)

More on one (wcp help <topic>, or wcp <kind> -h):
  upload, fetch, codes, inbox, requests, hosts, draft, buffer, queue, debug,
  update, key, user, token, keychain, download-path, hotkey, history, server,
  admin

Env: WCP_KEY_LEN, WCP_NO_COPY=1
```
<!-- END GENERATED: wcp -h -->

## Each topic

<!-- BEGIN GENERATED: wcp help all (build.go) -->
```
upload: send a file, text or stdin, get a code

  wcp <file>                     upload a file
  wcp <file|folder>...           upload several as one zip code (-e: a code
                                 each)
  wcp some words here            upload text
  echo text | wcp                upload stdin
  wcp                            read stdin; use this for multi-line text

Every upload is encrypted and prints a short code, also put on the clipboard.
Words under 10 characters, or that look like a command, need -f.

Options:
  -e, --each             with several files, a code for each, not one zip
  -p, --permanent        keep it permanently, as a p code
  -w, --share            share it as a public s code with a throwaway key, for
                         anyone to fetch for 24h
      --once             a share that works for one download, then is gone
  -c, --clipboard        upload the clipboard: text, or an image as
                         clipboard.png
  -k, --key-len <n>      encryption key length, 12 to 64 (default 12)
  -l, --link             print the full URL instead of the short code
  -f, --force            upload words that are short or look like a command
      --copy             copy the code even when output is redirected
  -n, --no-copy          do not copy the code to the clipboard
      --host <url>       talk to this server instead of the stored one

fetch: get what a code holds

  wcp <code>                     fetch; falls back to uploading on a miss
  wcp . <code|url>               fetch; errors on a miss
  wcp <code|url> -o <path>       fetch and save at a path (relative to this
                                 folder; a folder keeps the name)
  wcp <user>/<code>              fetch a code another user holds

Text prints; a file saves in the download folder (wcp get download-path) unless
-o or -d says where.

Options:
  -o, --output <path>    save a fetched file at this path (a folder keeps its
                         name)
  -d, --download-dir <dir>
                         save a fetched file in this folder instead of the
                         download folder (made if missing)
  -u, --unzip            extract a fetched .zip into a folder beside it
  -x, --to-clipboard     put a code's text or image on the clipboard, saving
                         nothing
      --host <url>       talk to this server instead of the stored one

codes: the codes you uploaded

  list codes [temp|perm|<day>]   your codes by day, and today's day number
  rm code <code>... [-y]         delete your own codes (asks first for p codes);
                                 wcp rm <code> works too
  share <code>                   share one of your codes: a new s code and key

Temp codes are a day number and letters (1a, 20c) and last as many days as the
server keeps them; p codes stay; s codes are shares anyone can open. list codes
all, or range <a>-<b>, shows more than the last few days.

inbox: what other users and request links send you

  list inbox                     what others sent you
  open inbox <n> [-u]            open one; a file goes in <download path>/inbox,
                                 or at -o <path> (-u: unzip it)
  keep inbox <n> [-p]            move it to a temp (or permanent) code
  rm inbox <n>...                delete from your inbox
  post <user> <file|text>        send to another user's inbox, sealed for them

Items are sealed to your inbox key, so only your devices can open them; the web
page's Inbox shows them too.

Options:
  -o, --output <path>    save a fetched file at this path (a folder keeps its
                         name)
  -d, --download-dir <dir>
                         save a fetched file in this folder instead of the
                         download folder (made if missing)
  -u, --unzip            extract a fetched .zip into a folder beside it

requests: links that let anyone send you files

  add request [--note <text>] [--expires 24h] [--max 100mb]
                                 a one-time link anyone can use to send files to
                                 your inbox, without a login
  list requests                  your open links
  rm request <code>              close a link

A link closes when its upload arrives. --expires takes hours or days (24h, 7d);
--max caps the upload's size.

hosts: the servers this device is signed in to

  add host <line>                sign this device in with a join line (wcp join
                                 <line> works too)
  list hosts                     the servers this device is signed in to
  switch <n|name|url>            use another of them (hotkeys follow)
  leave [n|name|url]             sign this device out of one
  invite [--web] [--expires 2h]  a join line for another of your devices, or a
                                 link that signs a browser in (works once, for
                                 30 minutes or --expires, up to 24h)
  set host <url> | get host | clear host
                                 the server this device talks to

draft: text gathered on this device, to upload as one

  add draft <text>               add text (or stdin, or the clipboard) to your
                                 draft
  get draft [--full]             show it
  send draft | clear draft       upload it as one code, or empty it

Options:
      --full             with get draft, show all of it, not head and tail

buffer: one slot on your server that your devices share

  wcpc [<file>]                  push the clipboard (text or an image), or a
                                 file, to your buffer
  wcpp | wcpv [<n> | <code>]     pull the buffer, an older push (2 to 5, or b2
                                 to b5) or a code; wcpv puts text and images on
                                 the clipboard
  send buffer [<file>]           the same as wcpc
  get buffer [<n> | <code>]      the same as wcpp

The four pushes before the newest stay as b2 to b5. The hotkeys (wcp help
hotkey) push and pull it too.

Options:
  -o, --output <path>    save a fetched file at this path (a folder keeps its
                         name)
  -d, --download-dir <dir>
                         save a fetched file in this folder instead of the
                         download folder (made if missing)
      --host <url>       talk to this server instead of the stored one

queue: uploads waiting for a server that didn't answer

  list queue                     uploads waiting for an unreachable server
  send queue | drop queue <n|all>
                                 retry them now, or give up on them

wcp retries the queue by itself each time it runs.

debug: logs to see what wcp did and how long it took

  set debug <time> | clear debug
                                 log each command's steps with their times for a
                                 while (e.g. 10m, at most 24h); get debug says
                                 whether it is on
  get log [n] [-f]               print the debug log (-f keeps printing)
  send log [-1 | all]            send the debug log (-1: the older one; all:
                                 every wcp log, zipped) as a temp code

The log keeps times, sizes and the shape of each request; codes and keys are
left out.

update: keep wcp current, stop it, or remove it

  update [beta]                  self-update to the latest release (beta: the
                                 newest test build); from a repo clone (./wcp
                                 update), copies this build instead
  uninstall                      remove wcp and the wcpc/wcpp/wcpv aliases
  stop [client]                  stop the hotkey daemon; stop alone also stops
                                 this machine's server

wcp update leaves an installed server alone: it has its own copy, moved by wcp
update server.

key: the key that encrypts your uploads

  set key [<key>]                store a key (20+ characters); with none, make
                                 one
  get key | clear key            print or forget it

Every device you use needs the same key; a join line carries it.

user: the name this device uploads as

  set user <name>                store a username, checked against the server
                                 once a token is set too
  get user | clear user          print or forget it

A join line sets it. On a server, wcp add user <name> creates one and wcp list
users lists them (wcp help server).

token: this device's access token for the server

  set token <token>              store the server access token (a join line sets
                                 it); checked like set user
  get token | clear token        print or forget it

keychain: keep the token and key sealed by the OS

  set keychain on|off            seal the token and key with the OS keychain
                                 (off by default; needs your desktop session, so
                                 not for SSH-only machines)
  get keychain                   say whether it is on

download-path: where fetched files are saved

  set download-path <dir>        always save fetched files here
  get download-path              print it (or the default)
  clear download-path            back to the default

The default is your Downloads folder, else ~/wcp. Inbox files go in its inbox
folder; -o and -d choose another place for one fetch.

hotkey: global keys that push and pull the buffer

  set hotkey copy|clip|paste on [combo]
                                 enable one (defaults: copy ctrl+alt+c, clip
                                 ctrl+alt+b, paste ctrl+alt+v)
  set hotkey copy|clip|paste|all off
                                 disable one, or all (all on enables all three)
  get hotkey | clear hotkey      each one's state and combo, or reset every
                                 combo

copy copies the selection and pushes it to the buffer, clip pushes the clipboard
as it is, paste pulls the buffer onto the clipboard. A combo another action
holds is refused.

history: the commands wcp ran

  get history [n]                the last n commands (default 5)

server: run a wcp server on this machine

  setup server [-d] [--host <ip>] [--port N]
                                 host a server on this machine's tailnet IP, or
                                 on --host; -d keeps it running and starts it
                                 with the machine (wcp setup server -h lists
                                 every option)
  rm server [--purge-data]       stop it starting with the machine (the data
                                 stays unless --purge-data)
  get server                     the server installed here: what it runs, its
                                 version, and whether it answers
  start | stop | restart server  start, stop or restart it (says the sudo or
                                 admin-shell command when it needs one)
  update server [beta] [--force]
                                 move it to this wcp's version (beta: allow a
                                 test build)
  add user <name> [--login]      create a user, print a join line (--host <url>:
                                 the address in it)
  list users                     the server's users

Here -d means keep running, and --host is the address to listen on. Run as root
on Linux, setup server makes the system server, with --public-host for a
Cloudflare Tunnel. The server keeps its own copy of wcp, so wcp update leaves it
be.

admin: manage the server installed on this machine

  admin users|reset|quota|retention|log|routes|debug
                                 manage it (wcp help admin)

usage: wcp admin <command> [--docker <name> | --data-dir <dir>]
                 [--host <address devices use>]
  users                      list users with their storage use and cap
  reset <user>               new token and a join line; signs out every
                             device and browser of that user
  quota <user> <size>        change a user's storage cap, e.g. 2gb
  retention <days>           change how many days temp codes last, e.g. 7
  log [n] [-f]               the server's last 20 (or n) requests; -f
                             keeps printing new ones
  routes [--public <url>] [--tailnet <url>]
                             show or record the addresses devices use;
                             none clears one
  debug [<time> | off]       log every request with its time, e.g. for
                             10m (at most 24h); wcp admin log shows them
```
<!-- END GENERATED: wcp help all -->
