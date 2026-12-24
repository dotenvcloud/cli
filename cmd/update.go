package cmd

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/spf13/cobra"

	"github.com/dotenvcloud/cli/internal/build"
	"github.com/dotenvcloud/cli/internal/constants"
	"github.com/dotenvcloud/cli/internal/ui"
)

const (
	releaseRepo          = "dotenvcloud/cli"
	releaseProjectName   = "dotenv-cli"
	releaseChecksumsName = "checksums.txt"
	releaseBinaryName    = "dotenv"
	staleBinarySuffix    = ".old"
	maxChecksumsSize     = 1 << 20
	maxArchiveSize       = 200 << 20
)

var (
	githubAPIBase    = "https://api.github.com"
	updateHTTPClient = &http.Client{Timeout: 5 * time.Minute}
	updateConfirm    = ui.Confirm
)

var (
	updateCheck   bool
	updateVersion string
	updateForce   bool
)

var updateCmd = &cobra.Command{
	Use:   "update",
	Short: "Update DotEnv CLI to the latest version",
	Long: `Check for updates and install the latest version of DotEnv CLI.

The update command will:
1. Check the current version
2. Query for the latest available version
3. Download and install the update if available
4. Verify the installation`,

	Example: `  # Check for updates and install if available
  dotenv update

  # Only check for updates without installing
  dotenv update --check

  # Install a specific version
  dotenv update --version=1.2.3

  # Force update even if already on latest
  dotenv update --force`,

	RunE: runUpdate,
}

//nolint:gochecknoinits // cobra subcommand flag registration is idiomatic in init
func init() {
	updateCmd.Flags().BoolVar(&updateCheck, "check", false,
		"only check for updates, don't install")
	updateCmd.Flags().StringVar(&updateVersion, "version", "",
		"install specific version")
	updateCmd.Flags().BoolVar(&updateForce, "force", false,
		"force update even if already on latest version")
}

type ReleaseInfo struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	Body        string `json:"body"`
	PublishedAt string `json:"published_at"`
	Assets      []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func runUpdate(cmd *cobra.Command, _ []string) error {
	currentVersion := build.GetInfo().Version

	if exePath, err := currentExecutable(); err == nil {
		removeStaleBinary(exePath, runtime.GOOS)
	}

	ui.PrintInfof("Current version: %s", currentVersion)

	release, err := getRelease(cmd.Context(), updateVersion)
	if err != nil {
		return fmt.Errorf("failed to check for updates: %w", err)
	}

	targetVersion := strings.TrimPrefix(release.TagName, "v")

	current, err := semver.NewVersion(currentVersion)
	if err != nil {
		current, _ = semver.NewVersion("0.0.0")
	}

	target, err := semver.NewVersion(targetVersion)
	if err != nil {
		return fmt.Errorf("invalid version format: %s", targetVersion)
	}

	switch {
	case updateVersion != "":
		if !updateForce && target.Equal(current) {
			ui.PrintSuccessf("You are already on version %s!", targetVersion)
			return nil
		}
		ui.PrintInfof("Requested version: %s", targetVersion)
	case !updateForce && !target.GreaterThan(current):
		ui.PrintSuccessf("You are already on the latest version!")
		return nil
	default:
		ui.PrintInfof("New version available: %s", targetVersion)
	}

	if updateCheck {
		fmt.Println("\nRelease notes:")
		fmt.Println(release.Body)
		fmt.Println("\nRun 'dotenv update' to install")
		return nil
	}

	if !updateForce {
		confirm, err := updateConfirm(
			fmt.Sprintf("Update to version %s?", targetVersion), true)
		if err != nil {
			return err
		}
		if !confirm {
			ui.PrintInfof("Update canceled")
			return nil
		}
	}

	return installUpdate(cmd.Context(), release)
}

func getRelease(ctx context.Context, version string) (*ReleaseInfo, error) {
	path := "/releases/latest"
	if version != "" {
		path = "/releases/tags/v" + strings.TrimPrefix(version, "v")
	}
	url := githubAPIBase + "/repos/" + releaseRepo + path

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", constants.UserAgent)
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := updateHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub API returned %d", resp.StatusCode)
	}

	var release ReleaseInfo
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return nil, err
	}

	return &release, nil
}

func currentExecutable() (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, evalErr := filepath.EvalSymlinks(exePath); evalErr == nil {
		exePath = resolved
	}
	return exePath, nil
}

func removeStaleBinary(exePath, goos string) {
	if goos == platformWindows {
		_ = os.Remove(exePath + staleBinarySuffix)
	}
}

func installUpdate(ctx context.Context, release *ReleaseInfo) error {
	exePath, err := currentExecutable()
	if err != nil {
		return err
	}

	ui.PrintInfof("Downloading update...")

	if err := installRelease(ctx, release, runtime.GOOS, runtime.GOARCH, exePath); err != nil {
		return err
	}

	ui.PrintSuccessf("Successfully updated to version %s!", release.TagName)
	cmd := exec.CommandContext(ctx, exePath, "version")
	output, _ := cmd.Output()
	fmt.Print(string(output))
	return nil
}

func releaseArchiveName(version, goos, goarch string) string {
	ext := ".tar.gz"
	if goos == platformWindows {
		ext = ".zip"
	}
	return fmt.Sprintf("%s_%s_%s_%s%s", releaseProjectName, version, goos, goarch, ext)
}

func installRelease(ctx context.Context, release *ReleaseInfo, goos, goarch, exePath string) error {
	archiveName := releaseArchiveName(strings.TrimPrefix(release.TagName, "v"), goos, goarch)

	archiveURL, err := findReleaseAsset(release, archiveName)
	if err != nil {
		return err
	}
	checksumsURL, err := findReleaseAsset(release, releaseChecksumsName)
	if err != nil {
		return err
	}

	bundleURL, err := findReleaseAsset(release, releaseBundleName)
	if err != nil {
		return err
	}

	checksums, err := downloadAsset(ctx, checksumsURL, maxChecksumsSize)
	if err != nil {
		return err
	}
	signature, err := downloadAsset(ctx, bundleURL, maxChecksumsSize)
	if err != nil {
		return err
	}
	if sigErr := verifyChecksumsSignature(ctx, checksums, signature, release.TagName); sigErr != nil {
		return sigErr
	}

	want, err := checksumFor(checksums, archiveName)
	if err != nil {
		return err
	}

	archive, err := downloadAsset(ctx, archiveURL, maxArchiveSize)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(archive)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), want) {
		return fmt.Errorf("checksum mismatch for %s", archiveName)
	}

	binaryName := releaseBinaryName
	if goos == platformWindows {
		binaryName += ".exe"
	}
	var binary []byte
	if goos == platformWindows {
		binary, err = extractFromZip(archive, binaryName)
	} else {
		binary, err = extractFromTarGz(archive, binaryName)
	}
	if err != nil {
		return err
	}

	return replaceBinary(binary, exePath, goos)
}

func findReleaseAsset(release *ReleaseInfo, name string) (string, error) {
	for _, asset := range release.Assets {
		if asset.Name == name {
			return asset.BrowserDownloadURL, nil
		}
	}
	return "", fmt.Errorf("release %s has no asset %s", release.TagName, name)
}

func downloadAsset(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", constants.UserAgent)

	resp, err := updateHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download failed: %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("download exceeds %d bytes", limit)
	}
	return data, nil
}

func checksumFor(checksums []byte, name string) (string, error) {
	for line := range strings.Lines(string(checksums)) {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == name {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("no checksum listed for %s", name)
}

func extractFromTarGz(archive []byte, name string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s not found in archive", name)
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag == tar.TypeReg && hdr.Name == name {
			return io.ReadAll(io.LimitReader(tr, maxArchiveSize))
		}
	}
}

func extractFromZip(archive []byte, name string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if f.Name == name && f.Mode().IsRegular() {
			return readZipFile(f)
		}
	}
	return nil, fmt.Errorf("%s not found in archive", name)
}

func readZipFile(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, maxArchiveSize))
}

func replaceBinary(binary []byte, exePath, goos string) error {
	dir := filepath.Dir(exePath)
	tmp, err := os.CreateTemp(dir, ".dotenv-update-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(binary); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return err
	}

	if goos == platformWindows {
		backup := exePath + staleBinarySuffix
		_ = os.Remove(backup)
		if err := os.Rename(exePath, backup); err != nil {
			return fmt.Errorf("failed to move current binary aside: %w", err)
		}
		if err := os.Rename(tmpPath, exePath); err != nil {
			_ = os.Rename(backup, exePath)
			return err
		}
		_ = os.Remove(backup)
		return nil
	}

	return os.Rename(tmpPath, exePath)
}

func copyFile(src, dst string, perm os.FileMode) error {
	input, err := os.Open(src)
	if err != nil {
		return err
	}
	defer input.Close()

	output, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	defer output.Close()

	if _, err := io.Copy(output, input); err != nil {
		return err
	}
	return output.Chmod(perm)
}
