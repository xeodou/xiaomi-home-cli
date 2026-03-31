package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"
)

const (
	upgradeRepo      = "xeodou/xiaomi-home-cli"
	upgradeAPIURL    = "https://api.github.com/repos/" + upgradeRepo + "/releases/latest"
	upgradeAssetBase = "xiaomi-home-cli"
)

type githubRelease struct {
	TagName string        `json:"tag_name"`
	Assets  []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

func runSelfUpgrade(args []string, stdout, stderr io.Writer) int {
	_ = args // no flags currently

	goos := runtime.GOOS
	goarch := runtime.GOARCH
	assetName := fmt.Sprintf("%s-%s-%s", upgradeAssetBase, goos, goarch)

	fmt.Fprintf(stdout, "Checking latest release for %s/%s...\n", goos, goarch)

	client := &http.Client{Timeout: 30 * time.Second}

	req, err := http.NewRequest("GET", upgradeAPIURL, nil)
	if err != nil {
		fmt.Fprintf(stderr, "self-upgrade: %v\n", err)
		return 1
	}
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := client.Do(req)
	if err != nil {
		fmt.Fprintf(stderr, "self-upgrade: failed to check releases: %v\n", err)
		return 1
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(stderr, "self-upgrade: GitHub API returned %s\n", resp.Status)
		return 1
	}

	var release githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		fmt.Fprintf(stderr, "self-upgrade: failed to parse release info: %v\n", err)
		return 1
	}

	if release.TagName == "" {
		fmt.Fprintln(stderr, "self-upgrade: no release found")
		return 1
	}

	var downloadURL string
	for _, asset := range release.Assets {
		if asset.Name == assetName {
			downloadURL = asset.BrowserDownloadURL
			break
		}
	}
	if downloadURL == "" {
		fmt.Fprintf(stderr, "self-upgrade: no binary found for %s in release %s\n", assetName, release.TagName)
		fmt.Fprintln(stderr, "Available assets:")
		for _, asset := range release.Assets {
			fmt.Fprintf(stderr, "  %s\n", asset.Name)
		}
		return 1
	}

	fmt.Fprintf(stdout, "Latest release: %s\n", release.TagName)
	fmt.Fprintf(stdout, "Downloading %s...\n", assetName)

	binResp, err := client.Get(downloadURL)
	if err != nil {
		fmt.Fprintf(stderr, "self-upgrade: download failed: %v\n", err)
		return 1
	}
	defer binResp.Body.Close()

	if binResp.StatusCode != http.StatusOK {
		fmt.Fprintf(stderr, "self-upgrade: download returned %s\n", binResp.Status)
		return 1
	}

	// Find the path of the current executable
	execPath, err := os.Executable()
	if err != nil {
		fmt.Fprintf(stderr, "self-upgrade: cannot determine executable path: %v\n", err)
		return 1
	}
	// Resolve symlinks so we replace the actual binary
	execPath, err = resolveSymlinks(execPath)
	if err != nil {
		fmt.Fprintf(stderr, "self-upgrade: cannot resolve executable path: %v\n", err)
		return 1
	}

	// Write to a temp file in the same directory to ensure same filesystem (for rename)
	dir := dirOf(execPath)
	tmpFile, err := os.CreateTemp(dir, ".xiaomi-home-cli-upgrade-*")
	if err != nil {
		fmt.Fprintf(stderr, "self-upgrade: cannot create temp file: %v\n", err)
		return 1
	}
	tmpPath := tmpFile.Name()

	_, err = io.Copy(tmpFile, binResp.Body)
	closeErr := tmpFile.Close()
	if err != nil {
		os.Remove(tmpPath)
		fmt.Fprintf(stderr, "self-upgrade: download write failed: %v\n", err)
		return 1
	}
	if closeErr != nil {
		os.Remove(tmpPath)
		fmt.Fprintf(stderr, "self-upgrade: %v\n", closeErr)
		return 1
	}

	if err := os.Chmod(tmpPath, 0755); err != nil {
		os.Remove(tmpPath)
		fmt.Fprintf(stderr, "self-upgrade: chmod failed: %v\n", err)
		return 1
	}

	// Atomic replace: rename temp file over the current binary
	if err := os.Rename(tmpPath, execPath); err != nil {
		os.Remove(tmpPath)
		fmt.Fprintf(stderr, "self-upgrade: replace failed: %v\n", err)
		fmt.Fprintln(stderr, "You may need to run with sudo or move the binary manually.")
		return 1
	}

	fmt.Fprintf(stdout, "Upgraded to %s\n", release.TagName)
	return 0
}

// resolveSymlinks resolves the final target of a symlink chain.
func resolveSymlinks(path string) (string, error) {
	resolved, err := evalSymlinks(path)
	if err != nil {
		return path, err
	}
	return resolved, nil
}

// evalSymlinks wraps filepath.EvalSymlinks without importing filepath directly,
// keeping the import footprint minimal. We use os.Readlink in a loop.
func evalSymlinks(path string) (string, error) {
	for i := 0; i < 255; i++ {
		target, err := os.Readlink(path)
		if err != nil {
			// Not a symlink -- we've resolved to the final path
			return path, nil
		}
		if !isAbsPath(target) {
			path = dirOf(path) + "/" + target
		} else {
			path = target
		}
	}
	return "", fmt.Errorf("too many levels of symlinks")
}

func isAbsPath(p string) bool {
	return len(p) > 0 && p[0] == '/'
}

func dirOf(path string) string {
	idx := strings.LastIndex(path, "/")
	if idx < 0 {
		return "."
	}
	if idx == 0 {
		return "/"
	}
	return path[:idx]
}
