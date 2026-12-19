package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"wcp/utils/backend"
	"wcp/utils/cipher"
	"wcp/utils/config"
	"wcp/utils/host"
	"wcp/utils/index"
)

// joinBundle is what a join line hands a new device: everything it needs
// to act as user on the server.
type joinBundle struct {
	Host  string `json:"host"`
	User  string `json:"user"`
	Token string `json:"token"`
	Key   string `json:"key"`
}

// runAdd handles `wcp add <user> [--port N] [--login]` on the server
// machine: it creates the account in the local data directory and prints
// a join line for the user's first device. --login also signs this
// machine in as that user.
func runAdd(args []string) int {
	port, login, user := defaultServePort, false, ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--port":
			if i+1 >= len(args) {
				printError("--port needs a value")
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 || n > 65535 {
				printError("--port takes a number from 1 to 65535")
				return 2
			}
			port = n
		case "--login":
			login = true
		default:
			if user != "" || strings.HasPrefix(args[i], "-") {
				printError("usage: wcp add <username> [--port N] [--login]")
				return 2
			}
			user = args[i]
		}
	}
	if user == "" {
		printError("usage: wcp add <username> [--port N] [--login]")
		return 2
	}
	if err := config.ValidateUsername(user); err != nil {
		printError(err.Error())
		return 1
	}

	ip := host.TailnetIP()
	if ip == "" {
		printError("Tailscale is not up — the join line needs this machine's tailnet address")
		return 1
	}
	bundle := joinBundle{Host: fmt.Sprintf("http://%s:%d", ip, port), User: user}

	dataDir, err := hostDataDir()
	if err != nil {
		printError(err.Error())
		return 1
	}
	store, err := index.NewStore(dataDir)
	if err != nil {
		printError(err.Error())
		return 1
	}
	if store.HasUser(user) {
		printError(fmt.Sprintf("%s already exists — run wcp invite on one of "+
			"their devices to add another", user))
		return 1
	}
	if err := store.CreateUser(user); err != nil {
		printError(err.Error())
		return 1
	}
	if bundle.Token, err = store.NewToken(user); err != nil {
		printError(err.Error())
		return 1
	}
	if bundle.Key, err = newStoredKey(); err != nil {
		printError(err.Error())
		return 1
	}

	line, err := sealInvite(bundle, func(sealed []byte) (string, error) {
		return store.InviteSet(user, sealed, time.Now())
	})
	if err != nil {
		printError(err.Error())
		return 1
	}
	printInfo("created " + user)
	if login {
		if err := storeLogin(bundle); err != nil {
			printError(err.Error())
			return 1
		}
		printInfo("this machine is signed in as " + user)
	}
	if !serverListening(ip, port) {
		printWarn("no server is answering yet — start it with wcp serve --install")
	}
	printJoinLine(line)
	return 0
}

// runJoin handles `wcp join <line>`: it fetches the bundle the line
// names, decrypts it with the line's key and signs this device in.
func runJoin(args []string) int {
	if len(args) != 1 {
		printError("usage: wcp join <host>/<user>/<code>-<key>")
		return 2
	}
	hostURL, user, code, key, err := parseJoinLine(args[0])
	if err != nil {
		printError(err.Error())
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), backend.RetrieveMaxTime)
	defer cancel()
	sealed, err := backend.TakeInvite(ctx, hostURL, user, code)
	if errors.Is(err, backend.ErrNotFound) {
		printError("this join line was already used, replaced by a newer one, or " +
			"has expired — ask for a new one")
		return 1
	}
	if err != nil {
		printError(err.Error())
		return 1
	}
	plain, err := cipher.Decrypt(string(sealed), key)
	if err != nil {
		printError("could not open the join bundle — the line may be incomplete")
		return 1
	}
	var bundle joinBundle
	if err := json.Unmarshal(plain, &bundle); err != nil || bundle.User != user {
		printError("the join bundle is not valid")
		return 1
	}

	if old, _ := config.ReadStoredUser(); old != "" && old != user {
		printWarn("replacing this device's login as " + old)
	}
	if err := storeLogin(bundle); err != nil {
		printError(err.Error())
		return 1
	}
	printInfo(fmt.Sprintf("signed in as %s on %s", user, bundle.Host))
	return checkLogin(bundle.User, bundle.Token)
}

// runInvite handles `wcp invite`: it prints a join line that signs
// another device in as this device's user. A newer invite replaces it.
func runInvite(args []string) int {
	if len(args) != 0 {
		printError("usage: wcp invite")
		return 2
	}
	hostURL, err := resolveWcpHost(&Flags{})
	if err != nil {
		printError(err.Error())
		return 1
	}
	user, token, err := requireStoredLogin()
	if err != nil {
		printError(err.Error())
		return 1
	}
	key, err := config.ReadStoredKey()
	if err != nil {
		printError(err.Error())
		return 1
	}
	if key == "" {
		printError("this device has no stored key to pass on — run wcp set key first")
		return 1
	}

	bundle := joinBundle{Host: hostURL, User: user, Token: token, Key: key}
	line, err := sealInvite(bundle, func(sealed []byte) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), backend.RetrieveMaxTime)
		defer cancel()
		return backend.CreateInvite(ctx, hostURL, user, token, sealed)
	})
	if err != nil {
		printError(err.Error())
		return 1
	}
	printJoinLine(line)
	return 0
}

// Helpers

// sealInvite encrypts bundle with a fresh throwaway key, stores it with
// store (which returns the join code), and returns the join line.
func sealInvite(bundle joinBundle, store func([]byte) (string, error)) (string, error) {
	plain, err := json.Marshal(bundle)
	if err != nil {
		return "", err
	}
	key, err := config.GenKey(config.DefaultKeyLen)
	if err != nil {
		return "", err
	}
	sealed, err := cipher.Encrypt(plain, key)
	if err != nil {
		return "", err
	}
	code, err := store([]byte(sealed))
	if err != nil {
		return "", err
	}
	hostPart := strings.TrimSuffix(strings.TrimPrefix(bundle.Host, "http://"), "/")
	return fmt.Sprintf("%s/%s/%s-%s", hostPart, bundle.User, code, key), nil
}

// parseJoinLine splits <host>/<user>/<code>-<key> into its parts; a host
// without a scheme is plain http, which is what tailnet servers use.
func parseJoinLine(line string) (hostURL, user, code, key string, err error) {
	line = strings.TrimSpace(line)
	parts := strings.Split(line, "/")
	n := len(parts)
	bad := errors.New("not a join line — expected <host>/<user>/<code>-<key>")
	if n < 3 {
		return "", "", "", "", bad
	}
	code, key, ok := strings.Cut(parts[n-1], "-")
	if !ok || code == "" || key == "" || parts[n-2] == "" {
		return "", "", "", "", bad
	}
	hostURL = strings.Join(parts[:n-2], "/")
	if !strings.Contains(hostURL, "://") {
		hostURL = "http://" + hostURL
	}
	return hostURL, parts[n-2], code, key, nil
}

// storeLogin saves bundle as this device's host, user, token and key.
func storeLogin(bundle joinBundle) error {
	if err := config.WriteStoredHost(bundle.Host); err != nil {
		return err
	}
	if err := config.WriteStoredUser(bundle.User); err != nil {
		return err
	}
	if err := config.WriteStoredToken(bundle.Token); err != nil {
		return err
	}
	return config.WriteStoredKey(bundle.Key)
}

// serverListening reports whether something accepts connections on
// ip:port.
func serverListening(ip string, port int) bool {
	addr := net.JoinHostPort(ip, strconv.Itoa(port))
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func printJoinLine(line string) {
	printInfo(fmt.Sprintf(
		"on the device to sign in (works once, for %d minutes):",
		int(index.InviteLife.Minutes()),
	))
	fmt.Println("wcp join " + line)
}
