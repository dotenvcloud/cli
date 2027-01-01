package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	dotenv "github.com/dotenvcloud/sdk-go"
)

const oldKeySalt = "AAECAwQFBgcICQoLDA0ODw=="

const (
	stillWrongKey = "still-wrong"
	wrongKey      = "wrong-key"
)

func oldKeyDescriptor() *dotenv.EncryptionKeyVersion {
	return &dotenv.EncryptionKeyVersion{
		Version:            "1",
		Managed:            managedClient,
		KeyCheckSalt:       oldKeySalt,
		KeyCheckIterations: 1000,
	}
}

func sampleUnder(t *testing.T, key string) string {
	t.Helper()
	dataKey, err := dotenv.DeriveDataKey(key, oldKeySalt, 1000)
	require.NoError(t, err)
	cipher, err := dotenv.EncryptWithDataKey("A=1", dataKey)
	require.NoError(t, err)
	return cipher
}

func keyFile(t *testing.T, value string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "old.key")
	require.NoError(t, os.WriteFile(path, []byte(value+"\n"), 0o600))
	return path
}

func TestResolveOldClientKey(t *testing.T) {
	correct := "the-old-key"
	hist := oldKeyDescriptor()
	sample := sampleUnder(t, correct)
	correctFile, wrongFile := keyFile(t, correct), keyFile(t, wrongKey)

	noPrompt := func() (string, error) { return "", fmt.Errorf("prompt should not be called") }

	t.Run("accepts a key file that decrypts the sample", func(t *testing.T) {
		key, err := resolveOldClientKey("1", hist, sample, []string{correctFile}, noPrompt)
		require.NoError(t, err)
		require.Equal(t, correct, key)
	})

	t.Run("rejects a literal key without echoing it", func(t *testing.T) {
		buf := captureUI(t)

		_, err := resolveOldClientKey("1", hist, sample, []string{correct}, noPrompt)

		require.Error(t, err)
		require.Contains(t, err.Error(), "--old-key takes a path to a key file")
		require.NotContains(t, err.Error()+buf.String(), correct)
	})

	t.Run("tries every candidate before prompting", func(t *testing.T) {
		key, err := resolveOldClientKey("1", hist, sample, []string{wrongFile, correctFile}, noPrompt)
		require.NoError(t, err)
		require.Equal(t, correct, key)
	})

	t.Run("skips non-matching candidates and falls back to the prompt", func(t *testing.T) {
		prompted := 0
		prompt := func() (string, error) {
			prompted++
			return correct, nil
		}

		key, err := resolveOldClientKey("1", hist, sample, []string{wrongFile}, prompt)
		require.NoError(t, err)
		require.Equal(t, correct, key)
		require.Equal(t, 1, prompted)
	})

	t.Run("rejects after repeated wrong prompts", func(t *testing.T) {
		prompt := func() (string, error) { return stillWrongKey, nil }

		_, err := resolveOldClientKey("1", hist, sample, nil, prompt)
		require.Error(t, err)
		require.Contains(t, err.Error(), "could not resolve a valid key")
	})

	t.Run("still checks a proof served by an older server", func(t *testing.T) {
		withProof := oldKeyDescriptor()
		withProof.KeyCheck, _ = dotenv.DeriveKeyProof(correct, oldKeySalt, 1000)

		_, err := resolveOldClientKey("1", withProof, "", []string{wrongFile}, func() (string, error) { return stillWrongKey, nil })
		require.Error(t, err)
		key, err := resolveOldClientKey("1", withProof, "", []string{correctFile}, noPrompt)
		require.NoError(t, err)
		require.Equal(t, correct, key)
	})

	t.Run("treats a proof in an older format as nothing to check against", func(t *testing.T) {
		withOldProof := oldKeyDescriptor()
		withOldProof.KeyCheck = "c29tZSBvbGRlciBwcm9vZiBmb3JtYXQ="

		key, err := resolveOldClientKey("1", withOldProof, "", []string{correctFile}, noPrompt)
		require.NoError(t, err)
		require.Equal(t, correct, key)
	})

	t.Run("accepts the first candidate when there is nothing to check against", func(t *testing.T) {
		key, err := resolveOldClientKey("1", oldKeyDescriptor(), "", []string{keyFile(t, "anything")}, noPrompt)
		require.NoError(t, err)
		require.Equal(t, "anything", key)
	})
}

func TestReencryptVersionWritesUnderTheCurrentDataKey(t *testing.T) {
	const newKey = "the-new-key"
	current, err := resolvedKey{key: newKey, managed: managedClient, proofSalt: encKeyTestSalt, proofIters: encKeyTestIters}.cipher()
	require.NoError(t, err)

	t.Run("old version under a salted key", func(t *testing.T) {
		cipher, ok, err := reencryptVersion(sampleUnder(t, "the-old-key"), "the-old-key", current, oldKeyDescriptor())
		require.NoError(t, err)
		require.True(t, ok)
		plaintext, err := dotenv.DecryptWithKey(cipher, newKey, encKeyTestSalt, encKeyTestIters)
		require.NoError(t, err)
		require.Equal(t, "A=1", plaintext)
	})

	t.Run("old version under a key without a salt", func(t *testing.T) {
		const oldKey = "0123456789abcdef0123456789abcdef"
		stored, err := dotenv.EncryptWithStrictKey("A=1", []byte(oldKey))
		require.NoError(t, err)

		cipher, ok, err := reencryptVersion(stored, oldKey, current, nil)
		require.NoError(t, err)
		require.True(t, ok)
		plaintext, err := dotenv.DecryptWithKey(cipher, newKey, encKeyTestSalt, encKeyTestIters)
		require.NoError(t, err)
		require.Equal(t, "A=1", plaintext)
	})
}
