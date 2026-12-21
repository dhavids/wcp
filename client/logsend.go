package main

import (
	"archive/zip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"wcp/utils/config"
)

// logUsage is wcp log's usage text.
const logUsage = "usage: wcp log [n] [-f] | wcp log send [-1 | all]"

// runLog handles `wcp log`: it prints the debug log, or sends it (or
// every wcp log, zipped) to your account as a temp code, to fetch on
// another device.
func runLog(args []string) int {
	if len(args) == 0 || args[0] != "send" {
		return runDebugLog(config.DebugLogPath(), args)
	}
	switch rest := args[1:]; {
	case len(rest) == 0:
		return sendLog(config.DebugLogPath())
	case len(rest) == 1 && rest[0] == "-1":
		return sendLog(config.DebugLogPath() + ".1")
	case len(rest) == 1 && rest[0] == "all":
		return sendAllLogs()
	}
	printError(logUsage)
	return 2
}

// Helpers

// sendLog uploads one log under a name that says which machine and
// when, such as wcp-debug-pc1-20261221-2230.log.
func sendLog(path string) int {
	if _, err := os.Stat(path); err != nil {
		if strings.HasSuffix(path, ".1") {
			printError("there is no older debug log; it appears when the log " +
				"passes 5 MB")
		} else {
			printError("the debug log is empty; turn it on with wcp debug 10m")
		}
		return 1
	}
	dir, err := os.MkdirTemp("", "wcp-log-")
	if err != nil {
		printError(err.Error())
		return 1
	}
	defer os.RemoveAll(dir)
	name := "wcp-debug-" + logStamp()
	if strings.HasSuffix(path, ".1") {
		name += "-older"
	}
	copyPath := filepath.Join(dir, name+".log")
	if err := copyFile(path, copyPath); err != nil {
		printError(err.Error())
		return 1
	}
	return uploadFile(logFlags(), copyPath)
}

// sendAllLogs zips every wcp log on this machine and uploads the zip.
func sendAllLogs() int {
	dir, err := os.MkdirTemp("", "wcp-log-")
	if err != nil {
		printError(err.Error())
		return 1
	}
	defer os.RemoveAll(dir)
	zipPath := filepath.Join(dir, "wcp-logs-"+logStamp()+".zip")
	added, err := zipLogs(zipPath, allLogPaths())
	if err != nil {
		printError(err.Error())
		return 1
	}
	if added == 0 {
		printError("this machine has no wcp logs yet")
		return 1
	}
	printWarn("the zip includes the command history, which shows the " +
		"commands you typed")
	return uploadFile(logFlags(), zipPath)
}

// allLogPaths lists every log wcp keeps on this machine, older
// generations included.
func allLogPaths() []string {
	var paths []string
	for _, path := range []string{
		config.DebugLogPath(), config.HistoryLogPath(), hotkeyLogPath(),
	} {
		paths = append(paths, path, path+".1")
	}
	return paths
}

// zipLogs writes the paths that exist into a zip at zipPath and
// returns how many it added.
func zipLogs(zipPath string, paths []string) (int, error) {
	out, err := os.Create(zipPath)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	archive := zip.NewWriter(out)
	added := 0
	for _, path := range paths {
		in, err := os.Open(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, err
		}
		var entry io.Writer
		info, err := in.Stat()
		if err == nil {
			header := &zip.FileHeader{Name: filepath.Base(path), Method: zip.Deflate}
			header.Modified = info.ModTime()
			entry, err = archive.CreateHeader(header)
		}
		if err == nil {
			_, err = io.Copy(entry, in)
		}
		in.Close()
		if err != nil {
			return 0, err
		}
		added++
	}
	return added, archive.Close()
}

// logFlags are the upload settings for a log: the defaults, always
// encrypted, whatever WCP_PLAIN says.
func logFlags() *Flags {
	f, _ := ParseArgs(nil)
	f.Plain = false
	return f
}

// logStamp names this machine and the time, for a sent log's name.
func logStamp() string {
	host, _ := os.Hostname()
	host = strings.ToLower(strings.Fields(host + " pc")[0])
	return host + "-" + time.Now().Format("20060102-1504")
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
