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
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testReleaseTag     = "v1.2.3"
	testReleaseVersion = "1.2.3"
	testNewBinary      = "new-binary-content"
	testOldBinary      = "old-binary-content"
	testGOOS           = "linux"
	testGOARCH         = "amd64"
	testLinuxArchive   = "dotenv-cli_1.2.3_linux_amd64.tar.gz"
	testWindowsArchive = "dotenv-cli_1.2.3_windows_amd64.zip"
	testLicense        = "LICENSE"
	testBundle         = "signature-bundle"
)

func TestReleaseArchiveName(t *testing.T) {
	tests := []struct {
		goos, goarch, want string
	}{
		{testGOOS, testGOARCH, testLinuxArchive},
		{"linux", "386", "dotenv-cli_1.2.3_linux_386.tar.gz"},
		{"darwin", "arm64", "dotenv-cli_1.2.3_darwin_arm64.tar.gz"},
		{platformWindows, testGOARCH, testWindowsArchive},
	}
	for _, tt := range tests {
		t.Run(tt.goos+"/"+tt.goarch, func(t *testing.T) {
			assert.Equal(t, tt.want, releaseArchiveName(testReleaseVersion, tt.goos, tt.goarch))
		})
	}
}

func TestUpdateHTTPClientHasTimeout(t *testing.T) {
	assert.Positive(t, updateHTTPClient.Timeout)
}

func tarGzArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		require.NoError(t, tw.WriteHeader(&tar.Header{
			Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg,
		}))
		_, err := tw.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	return buf.Bytes()
}

func zipArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = w.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

type fakeRelease struct {
	server        *httptest.Server
	release       *ReleaseInfo
	checksums     string
	verifiedSums  []byte
	verifiedBlob  []byte
	verifiedTag   string
	verifierError error
}

func newFakeRelease(t *testing.T, archiveName string, archive []byte, checksum string) *fakeRelease {
	t.Helper()
	other := "dotenv-cli_1.2.3_plan9_amd64.tar.gz"
	checksums := fmt.Sprintf("%s  %s\n%s  %s\n", hex.EncodeToString(make([]byte, 32)), other, checksum, archiveName)

	mux := http.NewServeMux()
	mux.HandleFunc("/download/"+archiveName, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(archive)
	})
	mux.HandleFunc("/download/checksums.txt", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(checksums))
	})
	mux.HandleFunc("/download/checksums.txt.bundle", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(testBundle))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	release := &ReleaseInfo{TagName: testReleaseTag}
	for _, name := range []string{other, archiveName, "checksums.txt", "checksums.txt.bundle"} {
		release.Assets = append(release.Assets, struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		}{Name: name, BrowserDownloadURL: srv.URL + "/download/" + name})
	}
	serveRelease := func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(release)
	}
	mux.HandleFunc("/repos/dotenvcloud/cli/releases/latest", serveRelease)
	mux.HandleFunc("/repos/dotenvcloud/cli/releases/tags/"+testReleaseTag, serveRelease)

	fake := &fakeRelease{server: srv, release: release, checksums: checksums}
	original := verifyChecksumsSignature
	verifyChecksumsSignature = func(_ context.Context, sums, blob []byte, tag string) error {
		fake.verifiedSums, fake.verifiedBlob, fake.verifiedTag = sums, blob, tag
		return fake.verifierError
	}
	t.Cleanup(func() { verifyChecksumsSignature = original })
	return fake
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func fakeExecutable(t *testing.T, name string) string {
	t.Helper()
	exePath := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(exePath, []byte(testOldBinary), 0o600))
	return exePath
}

func TestGetLatestReleaseQueriesDotenvcloudRepo(t *testing.T) {
	archive := tarGzArchive(t, map[string]string{releaseBinaryName: testNewBinary})
	fake := newFakeRelease(t, testLinuxArchive, archive, sha256Hex(archive))

	original := githubAPIBase
	githubAPIBase = fake.server.URL
	t.Cleanup(func() { githubAPIBase = original })

	release, err := getRelease(t.Context(), "")
	require.NoError(t, err)
	assert.Equal(t, testReleaseTag, release.TagName)
}

func TestInstallReleaseReplacesBinaryFromTarGz(t *testing.T) {
	archiveName := testLinuxArchive
	archive := tarGzArchive(t, map[string]string{
		testLicense: testLicense, releaseBinaryName: testNewBinary, "completions/dotenv.bash": "x",
	})
	fake := newFakeRelease(t, archiveName, archive, sha256Hex(archive))
	exePath := fakeExecutable(t, releaseBinaryName)

	require.NoError(t, installRelease(t.Context(), fake.release, testGOOS, testGOARCH, exePath))

	got, err := os.ReadFile(exePath)
	require.NoError(t, err)
	assert.Equal(t, testNewBinary, string(got))
	if runtime.GOOS != platformWindows {
		info, err := os.Stat(exePath)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o755), info.Mode().Perm())
	}
}

func TestInstallReleaseExtractsExeFromZip(t *testing.T) {
	archiveName := testWindowsArchive
	archive := zipArchive(t, map[string]string{"README.md": "readme", "dotenv.exe": testNewBinary})
	fake := newFakeRelease(t, archiveName, archive, sha256Hex(archive))
	exePath := fakeExecutable(t, "dotenv.exe")

	require.NoError(t, installRelease(t.Context(), fake.release, platformWindows, testGOARCH, exePath))

	got, err := os.ReadFile(exePath)
	require.NoError(t, err)
	assert.Equal(t, testNewBinary, string(got))
}

func TestInstallReleaseChecksumMismatchLeavesBinaryUntouched(t *testing.T) {
	archiveName := testLinuxArchive
	archive := tarGzArchive(t, map[string]string{releaseBinaryName: testNewBinary})
	fake := newFakeRelease(t, archiveName, archive, sha256Hex([]byte("tampered")))
	exePath := fakeExecutable(t, releaseBinaryName)

	err := installRelease(t.Context(), fake.release, testGOOS, testGOARCH, exePath)
	require.ErrorContains(t, err, "checksum")

	got, readErr := os.ReadFile(exePath)
	require.NoError(t, readErr)
	assert.Equal(t, testOldBinary, string(got))
	entries, readErr := os.ReadDir(filepath.Dir(exePath))
	require.NoError(t, readErr)
	assert.Len(t, entries, 1)
}

func TestInstallReleaseMissingAssetForPlatform(t *testing.T) {
	archive := tarGzArchive(t, map[string]string{releaseBinaryName: testNewBinary})
	fake := newFakeRelease(t, testLinuxArchive, archive, sha256Hex(archive))
	exePath := fakeExecutable(t, releaseBinaryName)

	err := installRelease(t.Context(), fake.release, "darwin", "arm64", exePath)
	require.ErrorContains(t, err, "dotenv-cli_1.2.3_darwin_arm64.tar.gz")
}

func TestInstallReleaseArchiveWithoutBinary(t *testing.T) {
	archiveName := testLinuxArchive
	archive := tarGzArchive(t, map[string]string{testLicense: testLicense})
	fake := newFakeRelease(t, archiveName, archive, sha256Hex(archive))
	exePath := fakeExecutable(t, releaseBinaryName)

	err := installRelease(t.Context(), fake.release, testGOOS, testGOARCH, exePath)
	require.Error(t, err)

	got, readErr := os.ReadFile(exePath)
	require.NoError(t, readErr)
	assert.Equal(t, testOldBinary, string(got))
}

func useFakeAPI(t *testing.T, fake *fakeRelease) {
	t.Helper()
	original := githubAPIBase
	githubAPIBase = fake.server.URL
	t.Cleanup(func() { githubAPIBase = original })
}

func TestGetReleaseByTagAcceptsVersionWithOrWithoutPrefix(t *testing.T) {
	archive := tarGzArchive(t, map[string]string{releaseBinaryName: testNewBinary})
	useFakeAPI(t, newFakeRelease(t, testLinuxArchive, archive, sha256Hex(archive)))

	for _, v := range []string{testReleaseVersion, testReleaseTag} {
		release, err := getRelease(t.Context(), v)
		require.NoError(t, err, v)
		assert.Equal(t, testReleaseTag, release.TagName)
	}

	_, err := getRelease(t.Context(), "9.9.9")
	require.Error(t, err)
}

func TestRunUpdateWithVersionFetchesTagAndConfirms(t *testing.T) {
	archive := tarGzArchive(t, map[string]string{releaseBinaryName: testNewBinary})
	useFakeAPI(t, newFakeRelease(t, testLinuxArchive, archive, sha256Hex(archive)))

	var prompted string
	originalConfirm := updateConfirm
	updateConfirm = func(message string, _ bool) (bool, error) {
		prompted = message
		return false, nil
	}
	t.Cleanup(func() {
		updateConfirm = originalConfirm
		updateVersion, updateForce, updateCheck = "", false, false
	})
	updateVersion, updateForce, updateCheck = testReleaseVersion, false, false

	updateCmd.SetContext(t.Context())
	require.NoError(t, runUpdate(updateCmd, nil))
	assert.Contains(t, prompted, testReleaseVersion)
}

func TestRemoveStaleBinary(t *testing.T) {
	exePath := fakeExecutable(t, "dotenv.exe")
	stale := exePath + ".old"

	require.NoError(t, os.WriteFile(stale, []byte(testOldBinary), 0o600))
	removeStaleBinary(exePath, testGOOS)
	assert.FileExists(t, stale)

	removeStaleBinary(exePath, platformWindows)
	assert.NoFileExists(t, stale)

	removeStaleBinary(exePath, platformWindows)
}
