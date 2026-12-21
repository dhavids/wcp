package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	updateRepo       = "dhavids/wcp"
	releaseCheckTime = 10 * time.Second
	releaseFetchTime = 5 * time.Minute
	// updateFromEnv points --update at a folder served over HTTP with
	// tag, checksums.txt and the release binaries, to test an update
	// before publishing one
	updateFromEnv = "WCP_UPDATE_FROM"
)

// version is the release tag this binary was built from, stamped by the
// release workflow with -ldflags "-X main.version=<tag>".
var version = "dev"

// aliasNames are the other argv[0] names a release install places
// alongside wcp — kept in one spot since both self-update and
// --uninstall need to touch exactly these.
var aliasNames = []string{"wcpc", "wcpp", "wcpv"}

// windowlessName is the windowed build of wcp, shipped with each release,
// that the Windows hotkey daemon runs from.
const windowlessName = "wcpw.exe"

// selfUpdateFromRelease is --update's path when run as the already-
// installed binary (no local repo in sight): check the latest GitHub
// release, download the matching asset, verify it, and swap it in —
// the same shape install.sh/install.ps1 use, just triggered from the
// binary itself instead of a re-run of the install script.
func selfUpdateFromRelease(installedReal string, beta bool) int {
	tag, err := latestReleaseTag()
	if beta && os.Getenv(updateFromEnv) == "" {
		tag, err = newestBetaTag()
	}
	if err != nil {
		printError(err.Error())
		return 1
	}
	if tag == version {
		printInfo("already up to date (" + tag + "): " + installedReal)
		return 0
	}
	// A beta is newer than the last release; a plain update keeps it
	if compareVersions(version, tag) > 0 {
		printInfo(fmt.Sprintf("This is %s, newer than the latest release %s. "+
			"wcp --update --beta gets newer betas.", version, tag))
		return 0
	}

	asset := releaseAssetName()
	workdir, err := os.MkdirTemp("", "wcp-update-")
	if err != nil {
		printError(err.Error())
		return 1
	}
	defer os.RemoveAll(workdir)

	assetPath := filepath.Join(workdir, asset)
	base := fmt.Sprintf("https://github.com/%s/releases/download/%s", updateRepo, tag)
	if from := os.Getenv(updateFromEnv); from != "" {
		base = strings.TrimSuffix(from, "/")
	}
	if err := downloadFile(base+"/"+asset, assetPath); err != nil {
		printError(err.Error())
		return 1
	}
	checksumsPath := filepath.Join(workdir, "checksums.txt")
	if err := downloadFile(base+"/checksums.txt", checksumsPath); err != nil {
		printError(err.Error())
		return 1
	}
	if err := verifyChecksum(assetPath, checksumsPath, asset); err != nil {
		printError(err.Error())
		return 1
	}

	same, err := filesEqual(assetPath, installedReal)
	if err != nil {
		printError(err.Error())
		return 1
	}
	if same {
		printInfo("already up to date (" + tag + "): " + installedReal)
		return 0
	}

	if err := copyExecutable(assetPath, installedReal); err != nil {
		printError(err.Error())
		return 1
	}
	refreshAliases(filepath.Dir(installedReal))
	updateWindowed(base, workdir, checksumsPath, filepath.Dir(installedReal))
	printInfo("updated to " + tag + ": " + installedReal)
	restartAfterUpdate(installedReal)
	return 0
}

// Helpers

// refreshAliases re-points wcpc/wcpp/wcpv at the just-updated binary —
// a no-op on Unix (they're symlinks, already resolving to the same
// path), but required on Windows, where install.ps1 makes them plain
// copies that would otherwise still hold the old binary's bytes.
func refreshAliases(installDir string) {
	if runtime.GOOS != "windows" {
		return
	}
	wcpExe := filepath.Join(installDir, "wcp.exe")
	for _, name := range aliasNames {
		dst := filepath.Join(installDir, name+".exe")
		if err := copyExecutable(wcpExe, dst); err != nil {
			printWarn(fmt.Sprintf("could not refresh %s: %s", dst, err))
		}
	}
}

// updateWindowed swaps in the release's wcpw.exe, the windowed build the
// Windows hotkey daemon runs from. When that fails the old copy is moved
// aside, so the daemon runs from the new wcp.exe rather than an old wcp.
func updateWindowed(base, workdir, checksumsPath, installDir string) {
	if runtime.GOOS != "windows" {
		return
	}
	asset := fmt.Sprintf("wcpw_windows_%s.exe", runtime.GOARCH)
	path := filepath.Join(workdir, asset)
	dst := filepath.Join(installDir, windowlessName)
	err := downloadFile(base+"/"+asset, path)
	if err == nil {
		err = verifyChecksum(path, checksumsPath, asset)
	}
	if err == nil {
		err = copyExecutable(path, dst)
	}
	if err != nil {
		os.Remove(dst + ".old")
		os.Rename(dst, dst+".old")
		printWarn("skipped " + windowlessName + " (" + err.Error() +
			") — the hotkey daemon runs from wcp.exe")
	}
}

func releaseAssetName() string {
	if runtime.GOOS == "windows" {
		return fmt.Sprintf("wcp_%s_%s.exe", runtime.GOOS, runtime.GOARCH)
	}
	return fmt.Sprintf("wcp_%s_%s", runtime.GOOS, runtime.GOARCH)
}

// latestReleaseTag reads the latest release's tag from where GitHub's
// /releases/latest page redirects, without using the rate-limited API.
func latestReleaseTag() (string, error) {
	if from := os.Getenv(updateFromEnv); from != "" {
		return testReleaseTag(strings.TrimSuffix(from, "/") + "/tag")
	}
	url := fmt.Sprintf("https://github.com/%s/releases/latest", updateRepo)
	httpClient := &http.Client{
		Timeout: releaseCheckTime,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := httpClient.Head(url)
	if err != nil {
		return "", fmt.Errorf("checking for a release: %w", err)
	}
	resp.Body.Close()

	location := resp.Header.Get("Location")
	_, tag, found := strings.Cut(location, "/releases/tag/")
	if resp.StatusCode != http.StatusFound || !found || tag == "" {
		return "", fmt.Errorf("checking for a release: no published release found")
	}
	return tag, nil
}

// newestBetaTag returns the newest published release, betas included,
// from GitHub's release list.
func newestBetaTag() (string, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=30", updateRepo)
	resp, err := (&http.Client{Timeout: releaseCheckTime}).Get(url)
	if err != nil {
		return "", fmt.Errorf("checking for a beta: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checking for a beta: GitHub answered %s", resp.Status)
	}
	var releases []struct {
		Tag   string `json:"tag_name"`
		Draft bool   `json:"draft"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return "", fmt.Errorf("checking for a beta: %w", err)
	}

	newest := ""
	for _, r := range releases {
		if !r.Draft && (newest == "" || compareVersions(r.Tag, newest) > 0) {
			newest = r.Tag
		}
	}
	if newest == "" {
		return "", fmt.Errorf("checking for a beta: no published release found")
	}
	return newest, nil
}

// compareVersions orders tags like v0.1.2, v0.1.2-beta.3: by number,
// then a beta before its release, then by beta number. "dev" is oldest.
func compareVersions(a, b string) int {
	parse := func(v string) (nums [3]int, beta int, ok bool) {
		core, suffix, hasSuffix := strings.Cut(strings.TrimPrefix(v, "v"), "-")
		parts := strings.Split(core, ".")
		if len(parts) != 3 {
			return nums, 0, false
		}
		for i, p := range parts {
			if nums[i], ok = atoiOK(p); !ok {
				return nums, 0, false
			}
		}
		beta = 1 << 30
		if hasSuffix {
			beta, _ = atoiOK(strings.TrimPrefix(suffix, "beta."))
		}
		return nums, beta, true
	}
	na, ba, okA := parse(a)
	nb, bb, okB := parse(b)
	switch {
	case !okA || !okB:
		return boolCompare(okA, okB)
	case na != nb:
		for i := range na {
			if na[i] != nb[i] {
				return boolCompare(na[i] > nb[i], na[i] < nb[i])
			}
		}
	}
	return boolCompare(ba > bb, ba < bb)
}

func boolCompare(greater, less bool) int {
	switch {
	case greater && !less:
		return 1
	case less && !greater:
		return -1
	}
	return 0
}

func atoiOK(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil
}

// testReleaseTag reads the tag a test release folder names.
func testReleaseTag(url string) (string, error) {
	resp, err := (&http.Client{Timeout: releaseCheckTime}).Get(url)
	if err != nil {
		return "", fmt.Errorf("checking for a release: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256))
	if err != nil || resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checking for a release: no tag at %s", url)
	}
	return strings.TrimSpace(string(body)), nil
}

func downloadFile(url, dst string) error {
	httpClient := &http.Client{Timeout: releaseFetchTime}
	resp, err := httpClient.Get(url)
	if err != nil {
		return fmt.Errorf("downloading %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("downloading %s: unexpected status %s", url, resp.Status)
	}

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, resp.Body)
	return err
}

func verifyChecksum(assetPath, checksumsPath, asset string) error {
	data, err := os.ReadFile(checksumsPath)
	if err != nil {
		return err
	}
	expected, err := findChecksum(string(data), asset)
	if err != nil {
		return err
	}

	f, err := os.Open(assetPath)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if actual != expected {
		return fmt.Errorf(
			"checksum mismatch for %s (got %s, want %s)", asset, actual, expected,
		)
	}
	return nil
}

func findChecksum(checksums, asset string) (string, error) {
	for _, line := range strings.Split(checksums, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == asset {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("no checksum entry for %s", asset)
}
