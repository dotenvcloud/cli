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
	cipher, err := dotenv.Encrypt("A=1", dataKey)
	require.NoError(t, err)
	return cipher
}

func TestResolveOldClientKey(t *testing.T) {
	correct := "the-old-key"
	hist := oldKeyDescriptor()
	sample := sampleUnder(t, correct)

	noPrompt := func() (string, error) { return "", fmt.Errorf("prompt should not be called") }

	t.Run("accepts a candidate that decrypts the sample", func(t *testing.T) {
		key, err := resolveOldClientKey("1", hist, sample, []string{correct}, noPrompt)
		require.NoError(t, err)
		require.Equal(t, correct, key)
	})

	t.Run("accepts a matching key file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "old.key")
		require.NoError(t, os.WriteFile(path, []byte(correct+"\n"), 0o600))

		key, err := resolveOldClientKey("1", hist, sample, []string{path}, noPrompt)
		require.NoError(t, err)
		require.Equal(t, correct, key)
	})

	t.Run("tries every candidate before prompting", func(t *testing.T) {
		key, err := resolveOldClientKey("1", hist, sample, []string{wrongKey, correct}, noPrompt)
		require.NoError(t, err)
		require.Equal(t, correct, key)
	})

	t.Run("skips non-matching candidates and falls back to the prompt", func(t *testing.T) {
		prompted := 0
		prompt := func() (string, error) {
			prompted++
			return correct, nil
		}

		key, err := resolveOldClientKey("1", hist, sample, []string{wrongKey}, prompt)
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
		withProof.KeyCheck, _ = dotenv.DeriveLegacyKeyProof(correct, oldKeySalt, 1000)

		_, err := resolveOldClientKey("1", withProof, "", []string{wrongKey}, func() (string, error) { return stillWrongKey, nil })
		require.Error(t, err)
		key, err := resolveOldClientKey("1", withProof, "", []string{correct}, noPrompt)
		require.NoError(t, err)
		require.Equal(t, correct, key)
	})

	t.Run("accepts the first candidate when there is nothing to check against", func(t *testing.T) {
		key, err := resolveOldClientKey("1", oldKeyDescriptor(), "", []string{"anything"}, noPrompt)
		require.NoError(t, err)
		require.Equal(t, "anything", key)
	})
}
