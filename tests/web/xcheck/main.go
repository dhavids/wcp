// Command xcheck runs one line of stdin through the Go cipher, BLAKE2b
// or nacl/box code, for tests/web/crypto_check.js.
package main

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"

	"golang.org/x/crypto/blake2b"
	"golang.org/x/crypto/nacl/box"

	"wcp/utils/cipher"
)

// main reads one line: with "enc <key>" a base64 plaintext, printing the
// ciphertext; with "dec <key>" a ciphertext, printing the base64
// plaintext; "blake2b <n>" hashes base64 input to n bytes of hex;
// "seal <pub>" and "open <pub> <priv>" run sealed boxes on base64;
// "keygen" prints a base64 public and private key.
func main() {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 64<<20), 64<<20)
	in.Scan()
	payload := in.Text()
	switch os.Args[1] {
	case "enc":
		plain, _ := base64.StdEncoding.DecodeString(payload)
		out, err := cipher.Encrypt(plain, os.Args[2])
		if err != nil {
			panic(err)
		}
		fmt.Print(out)
	case "dec":
		plain, err := cipher.Decrypt(payload, os.Args[2])
		if err != nil {
			fmt.Print("ERR " + err.Error())
			return
		}
		fmt.Print(base64.StdEncoding.EncodeToString(plain))
	case "blake2b":
		data, _ := base64.StdEncoding.DecodeString(payload)
		n, _ := strconv.Atoi(os.Args[2])
		h, err := blake2b.New(n, nil)
		if err != nil {
			panic(err)
		}
		h.Write(data)
		fmt.Print(hex.EncodeToString(h.Sum(nil)))
	case "seal":
		data, _ := base64.StdEncoding.DecodeString(payload)
		out, err := box.SealAnonymous(nil, data, key(os.Args[2]), rand.Reader)
		if err != nil {
			panic(err)
		}
		fmt.Print(base64.StdEncoding.EncodeToString(out))
	case "open":
		data, _ := base64.StdEncoding.DecodeString(payload)
		out, ok := box.OpenAnonymous(nil, data, key(os.Args[2]), key(os.Args[3]))
		if !ok {
			fmt.Print("ERR")
			return
		}
		fmt.Print(base64.StdEncoding.EncodeToString(out))
	case "keygen":
		public, private, err := box.GenerateKey(rand.Reader)
		if err != nil {
			panic(err)
		}
		fmt.Print(base64.StdEncoding.EncodeToString(public[:]) + " " +
			base64.StdEncoding.EncodeToString(private[:]))
	}
}

// key decodes a base64 box key.
func key(text string) *[32]byte {
	var k [32]byte
	raw, _ := base64.StdEncoding.DecodeString(text)
	copy(k[:], raw)
	return &k
}
