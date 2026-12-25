package crypto

import (
	"bytes"
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sample = "dotenv_live_fixture_credential"

func TestEncryptDecryptRoundTrip(t *testing.T) {
	c := NewSimpleCrypto()

	for _, plaintext := range []string{sample, "", "ünïcødé 🔑"} {
		encrypted, err := c.Encrypt(plaintext)
		require.NoError(t, err)
		assert.NotEqual(t, plaintext, encrypted)

		decrypted, err := c.Decrypt(encrypted)
		require.NoError(t, err)
		assert.Equal(t, plaintext, decrypted)
	}
}

func TestEncryptUsesAFreshNonceEachTime(t *testing.T) {
	c := NewSimpleCrypto()

	first, err := c.Encrypt(sample)
	require.NoError(t, err)
	second, err := c.Encrypt(sample)
	require.NoError(t, err)

	assert.NotEqual(t, first, second)
}

func TestDecryptWithAnotherKeyFails(t *testing.T) {
	encrypted, err := (&SimpleCrypto{key: bytes.Repeat([]byte{1}, 32)}).Encrypt(sample)
	require.NoError(t, err)

	_, err = (&SimpleCrypto{key: bytes.Repeat([]byte{2}, 32)}).Decrypt(encrypted)

	require.Error(t, err)
}

func TestKeyDependsOnHome(t *testing.T) {
	encrypted, err := NewSimpleCrypto().Encrypt(sample)
	require.NoError(t, err)

	t.Setenv("HOME", t.TempDir())
	_, err = NewSimpleCrypto().Decrypt(encrypted)
	require.Error(t, err)
}

func TestDecryptTamperedCiphertextFails(t *testing.T) {
	c := NewSimpleCrypto()
	encrypted, err := c.Encrypt(sample)
	require.NoError(t, err)
	raw, err := base64.StdEncoding.DecodeString(encrypted)
	require.NoError(t, err)

	for _, i := range []int{0, len(raw) / 2, len(raw) - 1} {
		tampered := bytes.Clone(raw)
		tampered[i] ^= 0x01

		_, err := c.Decrypt(base64.StdEncoding.EncodeToString(tampered))

		require.Error(t, err, "byte %d", i)
	}
}

func TestDecryptRejectsInvalidInput(t *testing.T) {
	c := NewSimpleCrypto()

	_, err := c.Decrypt("not base64!")
	require.Error(t, err)

	_, err = c.Decrypt(base64.StdEncoding.EncodeToString(make([]byte, 11)))
	require.EqualError(t, err, "ciphertext too short")

	_, err = c.Decrypt(base64.StdEncoding.EncodeToString(make([]byte, 12)))
	require.Error(t, err)

	_, err = c.Decrypt("")
	require.EqualError(t, err, "ciphertext too short")
}
