# wcp command reference

The full output of `wcp -h`, kept in step with the code by `build.go`.
For setup and everyday use, see the [README](README.md).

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
  wcp check [temp|perm|<day>]    list your codes by day, and today's day
  wcp rm [-y] <code>...          delete your own codes (asks first for p codes)
  wcp share <code>               share one of your codes: a new s code and key
  wcp queue [send|drop <n|all>]  uploads waiting for an unreachable server
  wcp post <user> <file|text>    send to another user's inbox, sealed for them
  wcp inbox [<n> | rm <n>...]    list, open or delete what others sent you
  wcp inbox keep <n> [-p]        move an inbox item to a temp or permanent code
  wcp request [--note <text>] [--expires 24h] [--max 100mb]
                                 a link anyone can use once to send you a
                                 file, without a login; it lands in your inbox
  wcp request list | rm <code>   your upload links, or close one
  wcp hosts                      list the servers this device is signed in to
  wcp switch <n|name|url>        use another of them (hotkeys follow)
  wcp leave [n|name|url]         sign this device out of one
  wcp serve [--install|--uninstall] [--host <ip>] [--port N]
                                 host a server on this machine's tailnet IP,
                                 or on --host; --install starts it with the
                                 machine (admin shell on Windows, sudo on macOS)
  wcp add <user> [--login]       on the server: create a user, print a join line
  wcp admin users|reset|quota|retention|log   on the server: manage it
  wcp join <line>                sign this device in with a join line
  wcp invite                     print a join line for another of your devices
  wcp invite --web               print a link that signs a browser in
  wcp stop [server|client]       stop this machine's server, hotkey daemon,
                                 or both
  wcp debug <time>|off           log each command's steps with their times
                                 for a while (e.g. 10m, at most 24h)
  wcp log [n] [-f]               print the debug log (-f keeps printing)
  wcp log send [-1 | all]        send the debug log (-1: the older one; all:
                                 every wcp log, zipped) as a temp code
  wcpc [<file>]                  push the clipboard (text or an image), or a
                                 file, to your buffer
  wcpp | wcpv [<n> | <code>]     pull the buffer, an older push (2 to 5, or
                                 b2 to b5) or a code; wcpv puts text and
                                 images on the clipboard

Options:
      --host <url>       use this wcp-host server instead of the stored one
  -e, --encrypt          force client-side encryption
  -u, --plain            force no encryption
  -p, --permanent        store permanently on the self-hosted backend
  -w, --share            share on the self-hosted backend as a public s code
                         with a throwaway key, for anyone to fetch for 24h
      --once             a share that works for one download, then is gone
  -c, --clipboard        upload the clipboard: text, or an image as clipboard.png
  -x, --to-clipboard <code>  put a code's text or image on the clipboard,
                         saving nothing
      --copy             copy the code even when output is redirected
  -n, --no-copy          do not copy the code to the clipboard
  -k, --key-len <n>      encryption key length, 12 to 64 (default 12)
  -l, --link             print the full URL instead of the short code
  -f, --force            encrypt a file of any type, up to 100 MB; upload
                         words that are short or look like a command
  -a, --accumulate       append stdin, text or the clipboard to the buffer
                         with nothing to append, shows the buffer instead
  -s, --send             upload the accumulated buffer and clear it
      --clear            empty the buffer without uploading
      --full             with -a, show the whole buffer, not head and tail
      --update           self-update to the latest release; from a repo
                         clone (./wcp --update), copies this build instead
      --update --beta    self-update to the newest beta (a test build)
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
  wcp set keychain on|off   seal the token and key with the OS keychain
                         (off by default; needs your desktop session, so
                         not for SSH-only machines)
  wcp get keychain       say whether the keychain is on
  wcp set crid <value>   store a <username>-<key> pair in one call
  wcp get crid           print username and key as <username>-<key>
  wcp clear crid         forget both username and key
  wcp set download-path <dir>   always save retrieved files here
  wcp get download-path         print the stored path (or the default)
  wcp clear download-path       forget it, back to the default
  wcp set hotkey copy|clip|paste on [combo]   enable a global hotkey
                         (defaults: copy ctrl+alt+c, clip ctrl+alt+b, paste
                         ctrl+alt+v); copy copies the selection and pushes
                         it to the buffer, clip pushes the clipboard as it
                         is, paste pulls the buffer onto the clipboard
  wcp set hotkey copy|clip|paste off     disable it
  wcp set hotkey all on|off              all three at once
  wcp get hotkey         print each action's on/off state and combo
  wcp clear hotkey       reset every combo to its default
  wcp get history [n]    show the last n logged commands (default 5)

Env: WCP_PLAIN=1, WCP_KEY_LEN, WCP_NO_COPY=1
```
<!-- END GENERATED: wcp -h -->
