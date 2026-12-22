package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"wcp/utils/config"
)

// runDownloadPathVerb handles `wcp get/set/clear download-path`.
func runDownloadPathVerb(verb string, rest []string) int {
	switch verb {
	case "set":
		if len(rest) != 1 {
			printError("set download-path needs exactly one directory")
			return 1
		}
		return doSetDownloadPath(rest[0])
	case "get":
		if len(rest) > 0 {
			printError("get download-path takes no arguments")
			return 1
		}
		return doGetDownloadPath()
	default:
		if len(rest) > 0 {
			printError("clear download-path takes no arguments")
			return 1
		}
		return doClearDownloadPath()
	}
}

func doSetDownloadPath(dir string) int {
	if err := config.WriteDownloadPath(dir); err != nil {
		printError(err.Error())
		return 1
	}
	printInfo("download path set to " + dir)
	return 0
}

func doGetDownloadPath() int {
	if _, err := config.ReadDownloadPath(); err != nil {
		printError(err.Error())
		return 1
	}
	fmt.Println(downloadDir())
	return 0
}

// downloadDir is the set download path, or the platform default.
func downloadDir() string {
	if dir, _ := config.ReadDownloadPath(); dir != "" {
		return dir
	}
	return config.DefaultDownloadDir()
}

func doClearDownloadPath() int {
	if err := config.DeleteDownloadPath(); err != nil {
		printError(err.Error())
		return 1
	}
	printInfo("download path cleared, back to the default (" +
		config.DefaultDownloadDir() + ")")
	return 0
}

// splitDownloadOverride splits -d's argument into a directory and an
// optional filename: -d can be a bare directory (existing, or ending
// in a separator), or a path with a filename at the end (e.g.
// -d ~/stuff/report.pdf), in which case that filename wins over the
// retrieval's own name.
func splitDownloadOverride(path string) (dir, name string) {
	if path == "" {
		return "", ""
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return path, ""
	}
	if strings.HasSuffix(path, string(filepath.Separator)) {
		return strings.TrimSuffix(path, string(filepath.Separator)), ""
	}
	return filepath.Dir(path), filepath.Base(path)
}

// resolveSavePath picks exactly where a retrieved file should land,
// given its own name (from a wcp-name header, or a plain retrieval's
// URL basename): -d's directory wins, then the stored `download-path`
// setting, then the platform default — and if the chosen directory
// can't be created, falls back to the platform default instead, so a
// save never just fails because a custom path went stale. The
// filename is -d's own embedded name if it had one, else -o, else
// originalName. Without -d, -o is a path of its own, from the current
// folder when relative; one whose folder can't take the file is warned
// about, and its name goes in the download folder.
func resolveSavePath(f *Flags, originalName string) string {
	if f.OutFile != "" && f.DownloadDir == "" {
		if path, ok := outFilePath(f.OutFile, originalName); ok {
			return uniqueSaveName(path)
		}
		printWarn("can't save to " + f.OutFile + " (no such folder, or not " +
			"writable) - saving to the download folder instead")
	}
	dir, dirName := "", ""
	if f.DownloadDir != "" {
		dir, dirName = splitDownloadOverride(f.DownloadDir)
	}
	if dir == "" {
		dir, _ = config.ReadDownloadPath()
	}
	if dir == "" {
		dir = config.DefaultDownloadDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		dir = config.DefaultDownloadDir()
	}

	name := originalName
	if f.OutFile != "" {
		name = filepath.Base(f.OutFile)
	}
	if dirName != "" {
		name = dirName
	}
	return uniqueSaveName(filepath.Join(dir, name))
}

// saveUnderDownloadDir saves data under name, resolved via
// resolveSavePath, returning the actual path used — which is what
// gets printed, since an override or a fallback may have changed it.
func saveUnderDownloadDir(f *Flags, name string, data []byte) (string, error) {
	outPath := resolveSavePath(f, name)
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return "", err
	}
	return outPath, nil
}

// outFilePath is where -o out saves a file named name: out itself, or
// name inside out when out is a folder; false when out's folder does
// not exist or can't be written to.
func outFilePath(out, name string) (string, bool) {
	path, err := filepath.Abs(out)
	if err != nil {
		return "", false
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return filepath.Join(path, filepath.Base(name)), canWriteDir(path)
	}
	if strings.HasSuffix(out, "/") || strings.HasSuffix(out, string(filepath.Separator)) {
		return "", false
	}
	info, err := os.Stat(filepath.Dir(path))
	if err != nil || !info.IsDir() {
		return "", false
	}
	return path, canWriteDir(filepath.Dir(path))
}
