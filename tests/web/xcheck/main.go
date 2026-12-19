// Command xcheck encrypts or decrypts one line of stdin with the Go
// cipher package, for tests/web/crypto_check.js.
package main

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"os"

	"wcp/utils/cipher"
)

// main reads one line: with "enc <key>" a base64 plaintext, printing the
// ciphertext; with "dec <key>" a ciphertext, printing the base64 plaintext.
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
	}
}
