//go:build ignore

// Keep COMMANDS.md and DEV.md's flag references honest against the
// real CLI grammar.
//
// generate() captures `wcp -h`'s and `server --help`'s actual output
// (via `go run`, not a hand-copied string) and writes it into the
// GENERATED blocks in COMMANDS.md (client usage) and DEV.md (server
// flags reference), so neither doc can quietly drift out of sync
// with a flag that got renamed, added, or removed.
//
// Run directly (`go run build.go`) to regenerate, or
// `go run build.go --check` (verify-only, no write) before
// `promote.sh` promotes dev into main. `go run build.go --dockerfile`
// writes the server image's Dockerfile, for the release workflow.
package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"wcp/utils/host"
)

const (
	commandsPath = "COMMANDS.md"
	devPath      = "DEV.md"

	clientStart = "<!-- BEGIN GENERATED: wcp -h (build.go) -->"
	clientEnd   = "<!-- END GENERATED: wcp -h -->"

	topicsStart = "<!-- BEGIN GENERATED: wcp help all (build.go) -->"
	topicsEnd   = "<!-- END GENERATED: wcp help all -->"

	serverStart = "<!-- BEGIN GENERATED: server --help (build.go) -->"
	serverEnd   = "<!-- END GENERATED: server --help -->"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

// Helpers

func run(args []string) int {
	if len(args) > 0 && args[0] == "--dockerfile" {
		if err := os.WriteFile("Dockerfile", []byte(host.Dockerfile()), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "build: writing Dockerfile:", err)
			return 1
		}
		fmt.Println("build: wrote Dockerfile")
		return 0
	}
	checkOnly := len(args) > 0 && args[0] == "--check"

	clientHelp, err := capture("./client", "-h")
	if err != nil {
		fmt.Fprintln(os.Stderr, "build: capturing wcp -h:", err)
		return 1
	}
	topicsHelp, err := capture("./client", "help", "all")
	if err != nil {
		fmt.Fprintln(os.Stderr, "build: capturing wcp help all:", err)
		return 1
	}
	serverHelp, err := capture("./server", "--help")
	if err != nil {
		fmt.Fprintln(os.Stderr, "build: capturing server --help:", err)
		return 1
	}

	commands, commandsChanged, err := updateBlocks(commandsPath, []block{
		{clientStart, clientEnd, fence(clientHelp)},
		{topicsStart, topicsEnd, fence(topicsHelp)},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "build:", err)
		return 1
	}
	dev, devChanged, err := updateBlocks(devPath, []block{
		{serverStart, serverEnd, fence(serverHelp)},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "build:", err)
		return 1
	}

	if checkOnly {
		if commandsChanged || devChanged {
			fmt.Fprintln(
				os.Stderr, "build: generated blocks are stale — run `go run build.go`",
			)
			return 1
		}
		fmt.Println("build: COMMANDS.md/DEV.md flag references verified, no drift")
		return 0
	}

	if commandsChanged {
		if err := os.WriteFile(commandsPath, commands, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "build:", err)
			return 1
		}
	}
	if devChanged {
		if err := os.WriteFile(devPath, dev, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "build:", err)
			return 1
		}
	}
	fmt.Println("build: COMMANDS.md/DEV.md flag references regenerated")
	return 0
}

// capture runs `go run pkg args...` and returns its combined output —
// wcp -h, wcp help all and server --help print their reference to
// stdout and exit 0, but capturing stderr too means a build failure
// shows up as a meaningful diff instead of an empty block.
func capture(pkg string, args ...string) (string, error) {
	cmd := exec.Command("go", append([]string{"run", pkg}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("running `go run %s %s`: %w\n%s", pkg,
			strings.Join(args, " "), err, out)
	}
	return string(out), nil
}

func fence(text string) string {
	return "```\n" + text + "```"
}

// block is one generated block: its markers and its new text.
type block struct {
	start, end, text string
}

// updateBlocks replaces each block's start..end marked part of path's
// content with its text, appending it instead if the markers aren't
// present yet. Returns the new content and whether it differs from
// what's on disk.
func updateBlocks(path string, blocks []block) (newContent []byte, changed bool,
	err error) {
	original, err := os.ReadFile(path)
	if err != nil {
		return nil, false, fmt.Errorf("reading %s: %w", path, err)
	}
	updated := original
	for _, b := range blocks {
		body := `(?s).*?`
		pattern := regexp.MustCompile(regexp.QuoteMeta(b.start) + body +
			regexp.QuoteMeta(b.end))
		replacement := b.start + "\n" + b.text + "\n" + b.end
		if pattern.Match(updated) {
			updated = pattern.ReplaceAllLiteral(updated, []byte(replacement))
		} else {
			updated = append(
				bytes.TrimRight(updated, "\n"), []byte("\n\n"+replacement+"\n")...,
			)
		}
	}
	return updated, !bytes.Equal(original, updated), nil
}
