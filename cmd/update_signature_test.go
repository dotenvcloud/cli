package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const signedReleaseTag = "v1.5.1"

func readSigstoreFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "sigstore", name))
	require.NoError(t, err)
	return data
}

func fixtureTrustedRoot(t *testing.T) root.TrustedMaterial {
	t.Helper()
	trusted, err := root.NewTrustedRootFromJSON(readSigstoreFixture(t, "trusted_root.json"))
	require.NoError(t, err)
	return trusted
}

func TestVerifyChecksumsBundleAcceptsReleaseSignature(t *testing.T) {
	err := verifyChecksumsBundle(fixtureTrustedRoot(t),
		readSigstoreFixture(t, releaseChecksumsName), readSigstoreFixture(t, releaseBundleName), signedReleaseTag)
	require.NoError(t, err)
}

func TestVerifyChecksumsBundleRejectsTamperedChecksums(t *testing.T) {
	sums := readSigstoreFixture(t, releaseChecksumsName)
	sums[0] ^= 0x01

	err := verifyChecksumsBundle(fixtureTrustedRoot(t), sums, readSigstoreFixture(t, releaseBundleName), signedReleaseTag)
	require.Error(t, err)
}

func TestVerifyChecksumsBundleRejectsOtherReleaseTag(t *testing.T) {
	err := verifyChecksumsBundle(fixtureTrustedRoot(t),
		readSigstoreFixture(t, releaseChecksumsName), readSigstoreFixture(t, releaseBundleName), "v1.5.0")
	require.Error(t, err)
}

func TestVerifyChecksumsBundleRejectsInvalidBundle(t *testing.T) {
	err := verifyChecksumsBundle(fixtureTrustedRoot(t),
		readSigstoreFixture(t, releaseChecksumsName), []byte("{}"), signedReleaseTag)
	require.Error(t, err)
}

func TestInstallReleaseVerifiesChecksumsSignature(t *testing.T) {
	archive := tarGzArchive(t, map[string]string{releaseBinaryName: testNewBinary})
	fake := newFakeRelease(t, testLinuxArchive, archive, sha256Hex(archive))
	exePath := fakeExecutable(t, releaseBinaryName)

	require.NoError(t, installRelease(t.Context(), fake.release, testGOOS, testGOARCH, exePath))

	assert.Equal(t, fake.checksums, string(fake.verifiedSums))
	assert.Equal(t, testBundle, string(fake.verifiedBlob))
	assert.Equal(t, testReleaseTag, fake.verifiedTag)
}

func TestInstallReleaseSignatureFailureLeavesBinaryUntouched(t *testing.T) {
	archive := tarGzArchive(t, map[string]string{releaseBinaryName: testNewBinary})
	fake := newFakeRelease(t, testLinuxArchive, archive, sha256Hex(archive))
	fake.verifierError = errors.New("bad signature")
	exePath := fakeExecutable(t, releaseBinaryName)

	err := installRelease(t.Context(), fake.release, testGOOS, testGOARCH, exePath)
	require.ErrorContains(t, err, "bad signature")

	got, readErr := os.ReadFile(exePath)
	require.NoError(t, readErr)
	assert.Equal(t, testOldBinary, string(got))
	entries, readErr := os.ReadDir(filepath.Dir(exePath))
	require.NoError(t, readErr)
	assert.Len(t, entries, 1)
}

func TestInstallReleaseWithoutSignatureBundleFails(t *testing.T) {
	archive := tarGzArchive(t, map[string]string{releaseBinaryName: testNewBinary})
	fake := newFakeRelease(t, testLinuxArchive, archive, sha256Hex(archive))
	fake.release.Assets = fake.release.Assets[:len(fake.release.Assets)-1]
	exePath := fakeExecutable(t, releaseBinaryName)

	err := installRelease(t.Context(), fake.release, testGOOS, testGOARCH, exePath)
	require.ErrorContains(t, err, releaseBundleName)
	assert.Empty(t, fake.verifiedTag)
}
