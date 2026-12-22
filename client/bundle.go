package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// maxUnzipSize caps what --unzip writes out, against a zip that
// expands far beyond its own size.
const maxUnzipSize = 4 * maxFileSize

// isBundle reports whether args name files to upload together: more
// than one path that all exist, or a single folder.
func isBundle(args []string) bool {
	if len(args) == 1 {
		info, err := os.Stat(args[0])
		return err == nil && info.IsDir()
	}
	if len(args) < 2 {
		return false
	}
	for _, arg := range args {
		if _, err := os.Stat(arg); err != nil {
			return false
		}
	}
	return true
}

// uploadBundle uploads paths as one zip code, or with -e/--each as a
// code each (a folder still goes up as one zip of its own).
func uploadBundle(f *Flags, paths []string) int {
	if !f.Each {
		data, err := zipPaths(paths)
		if err != nil {
			printError(err.Error())
			return 1
		}
		if len(data) > maxFileSize {
			printError(fmt.Sprintf("the zip is %s, over the %s limit; -e uploads "+
				"each file as its own code", humanSize(len(data)), humanSize(maxFileSize)))
			return 1
		}
		return uploadBytes(f, data, bundleName(paths))
	}
	failed := 0
	for _, path := range paths {
		rc := 0
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			data, zipErr := zipPaths([]string{path})
			if zipErr != nil {
				printError(zipErr.Error())
				failed++
				continue
			}
			rc = uploadBytes(f, data, bundleName([]string{path}))
		} else {
			rc = uploadFile(f, path)
		}
		if rc != 0 {
			failed++
		}
	}
	if failed > 0 {
		printError(fmt.Sprintf("%d of %d did not upload", failed, len(paths)))
		return 1
	}
	return 0
}

// bundleName names the zip: after the folder when it is the only path,
// else after the count, e.g. 3-files.zip.
func bundleName(paths []string) string {
	if len(paths) == 1 {
		return filepath.Base(filepath.Clean(paths[0])) + ".zip"
	}
	return fmt.Sprintf("%d-files.zip", len(paths))
}

// zipPaths zips files under their own names and folders under their
// folder name, skipping links and anything that is not a regular file.
func zipPaths(paths []string) ([]byte, error) {
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	seen := map[string]bool{}
	for _, path := range paths {
		root := filepath.Clean(path)
		parent := filepath.Dir(root)
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.Type().IsRegular() {
				return nil
			}
			name, err := filepath.Rel(parent, p)
			if err != nil {
				return err
			}
			name = filepath.ToSlash(name)
			if seen[name] {
				return fmt.Errorf("two files would both be %s in the zip", name)
			}
			seen[name] = true
			if buf.Len() > maxFileSize {
				return fmt.Errorf("the files come to over %s; -e uploads each "+
					"as its own code", humanSize(maxFileSize))
			}
			return addZipFile(archive, p, name)
		})
		if err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func addZipFile(archive *zip.Writer, path, name string) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	header.Name, header.Method = name, zip.Deflate
	entry, err := archive.CreateHeader(header)
	if err != nil {
		return err
	}
	_, err = io.Copy(entry, in)
	return err
}

// unzipBeside extracts the zip at path into a folder named after it,
// picking name (2) and so on when that exists, and returns the folder.
// Entries that would land outside the folder are refused.
func unzipBeside(path string) (string, error) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return "", fmt.Errorf("--unzip: %s is not a zip: %w", filepath.Base(path), err)
	}
	defer archive.Close()
	base := strings.TrimSuffix(path, filepath.Ext(path))
	dir := base
	for n := 2; ; n++ {
		if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
			break
		}
		dir = fmt.Sprintf("%s (%d)", base, n)
	}
	written := int64(0)
	for _, entry := range archive.File {
		target := filepath.Join(dir, filepath.FromSlash(entry.Name))
		if !strings.HasPrefix(target, dir+string(os.PathSeparator)) {
			return "", fmt.Errorf("--unzip: %q points outside the folder", entry.Name)
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if !entry.Mode().IsRegular() {
			continue
		}
		n, err := extractEntry(entry, target, maxUnzipSize-written)
		if err != nil {
			return "", err
		}
		written += n
	}
	return dir, nil
}

// extractEntry writes one zip entry to target, refusing to write more
// than budget bytes.
func extractEntry(entry *zip.File, target string, budget int64) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return 0, err
	}
	in, err := entry.Open()
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(in, budget+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil && n > budget {
		err = fmt.Errorf("--unzip: it expands to over %s", humanSize(maxUnzipSize))
	}
	return n, err
}
