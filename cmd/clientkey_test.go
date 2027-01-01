package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/internal/config"
	"github.com/dotenvcloud/cli/internal/secrets"
	"github.com/dotenvcloud/cli/internal/ui"
)

// encKeyTestSalt / encKeyTestIters are the fixed client-managed proof params the
// mock server returns, so tests can derive the expected proof deterministically.
const (
	encKeyTestSalt  = "AAAAAAAAAAAAAAAAAAAAAA==" // 16 zero bytes, base64
	encKeyTestIters = 600000
	testClientKey   = "myclientkey"
)

// newEncKeyServer returns a dotenv client pointed at a server whose
// encryption-key endpoint serves the 200 "managed" descriptor: a server-managed
// key (with the raw key) or a client-managed descriptor (proof params only, no
// key), matching the real API shape the SDK parses.
func newEncKeyServer(t *testing.T, clientManaged bool, key string) *dotenv.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/encryption-key") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(encryptionKeyDoc(encKeyObject(clientManaged, key)))
	}))
	t.Cleanup(srv.Close)

	return dotenv.NewClient(
		dotenv.WithBaseURL(srv.URL),
		dotenv.WithAPIKey("test-key"),
		dotenv.WithOrganization("test-org"),
	)
}

// encKeyObject is the key descriptor the API serves: a client-managed one
// carries only the proof params, a server-managed one also the key.
func encKeyObject(clientManaged bool, key string) map[string]any {
	keyObj := map[string]any{
		"managed":              managedClient,
		"version":              1,
		"key_check_salt":       encKeyTestSalt,
		"key_check_iterations": encKeyTestIters,
	}
	if !clientManaged {
		keyObj["managed"] = managedServer
		keyObj["key"] = key
	}
	return keyObj
}

// apiDoc is a JSON:API document with one resource.
func apiDoc(resourceType string, attributes any) map[string]any {
	return map[string]any{"data": map[string]any{"type": resourceType, "id": "1", "attributes": attributes}}
}

// encryptionKeyDoc is the encryption-key response for the key object.
func encryptionKeyDoc(key map[string]any) map[string]any {
	content, _ := json.Marshal(map[string]any{"key": key})
	return apiDoc("encryption_keys", map[string]any{"content": string(content), "format": formatJSON})
}

// captureUI redirects ui.Stderr to a buffer for the test so warning/info output
// can be asserted.
func captureUI(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf := &bytes.Buffer{}
	old := ui.Stderr
	ui.Stderr = buf
	t.Cleanup(func() { ui.Stderr = old })
	return buf
}

func noPromptT(t *testing.T) func() (string, error) {
	return func() (string, error) {
		t.Error("interactive prompt should not have been called")
		return "", fmt.Errorf("unexpected prompt")
	}
}

func TestReadKeyFile(t *testing.T) {
	t.Run("file is read and trimmed", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "k.key")
		require.NoError(t, os.WriteFile(p, []byte("filekeyvalue\n"), 0o600))
		got, err := readKeyFile("--client-key", p, "the prompt")
		require.NoError(t, err)
		require.Equal(t, "filekeyvalue", got)
	})

	for name, value := range map[string]string{
		"literal key":  "rawkeyvalue123",
		"missing file": filepath.Join(t.TempDir(), "typo.key"),
		"directory":    t.TempDir(),
	} {
		t.Run(name+" is rejected without echoing the value", func(t *testing.T) {
			_, err := readKeyFile("--client-key", value, "the prompt")
			require.Error(t, err)
			require.EqualError(t, err,
				"--client-key takes a path to a key file, and the value given is not a readable file. To pass the key itself, use the prompt")
		})
	}
}

func TestResolveEncryptionKey(t *testing.T) {
	ctx := context.Background()

	t.Run("server-managed returns the server key", func(t *testing.T) {
		t.Setenv(config.EnvClientKey, "")
		client := newEncKeyServer(t, false, "serverkey123")
		got, err := resolveEncryptionKey(ctx, client, "test-project", "", noPromptT(t))
		require.NoError(t, err)
		require.Equal(t, "serverkey123", got.key)
		require.Equal(t, "server", got.managed)
	})

	t.Run("server-managed carries the data-key salt and derives via PBKDF2", func(t *testing.T) {
		t.Setenv(config.EnvClientKey, "")
		client := newEncKeyServer(t, false, "serverkey123")
		got, err := resolveEncryptionKey(ctx, client, "test-project", "", noPromptT(t))
		require.NoError(t, err)
		require.Equal(t, "server", got.managed)
		require.Equal(t, encKeyTestSalt, got.proofSalt)
		require.Equal(t, encKeyTestIters, got.proofIters)

		c, err := got.cipher()
		require.NoError(t, err)
		requireSaltedCipher(t, c, "serverkey123")
	})

	t.Run("client-managed flag file supplies the key and carries the proof params", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "k.key")
		require.NoError(t, os.WriteFile(p, []byte("flagfilekey\n"), 0o600))
		client := newEncKeyServer(t, true, "")
		got, err := resolveEncryptionKey(ctx, client, "test-project", p, noPromptT(t))
		require.NoError(t, err)
		require.Equal(t, "flagfilekey", got.key)
		require.Equal(t, "client", got.managed)
		require.Equal(t, encKeyTestSalt, got.proofSalt)
		require.Equal(t, encKeyTestIters, got.proofIters)
	})

	t.Run("client-managed uses DOTENV_CLIENT_KEY with a warning", func(t *testing.T) {
		t.Setenv(config.EnvClientKey, "envkeyvalue")
		buf := captureUI(t)
		client := newEncKeyServer(t, true, "")
		got, err := resolveEncryptionKey(ctx, client, "test-project", "", noPromptT(t))
		require.NoError(t, err)
		require.Equal(t, "envkeyvalue", got.key)
		require.Contains(t, buf.String(), config.EnvClientKey)
	})

	t.Run("client-managed falls back to the prompt", func(t *testing.T) {
		t.Setenv(config.EnvClientKey, "")
		_ = captureUI(t)
		client := newEncKeyServer(t, true, "")
		got, err := resolveEncryptionKey(ctx, client, "test-project", "",
			func() (string, error) { return "promptedkey", nil })
		require.NoError(t, err)
		require.Equal(t, "promptedkey", got.key)
	})

	t.Run("client-managed prompt error surfaces the client-managed message", func(t *testing.T) {
		t.Setenv(config.EnvClientKey, "")
		_ = captureUI(t)
		client := newEncKeyServer(t, true, "")
		_, err := resolveEncryptionKey(ctx, client, "test-project", "",
			func() (string, error) { return "", fmt.Errorf("no tty") })
		require.Error(t, err)
		require.Contains(t, err.Error(), "client-managed encryption")
	})
}

func TestResolvePushEncryptionKeyPlaintextGuard(t *testing.T) {
	ctx := context.Background()

	t.Run("encrypt=false on a client-managed project is blocked", func(t *testing.T) {
		opts := newPushOptions()
		opts.encrypt = false
		_ = captureUI(t)
		client := newEncKeyServer(t, true, "")
		_, _, err := resolvePushEncryptionKey(ctx, client, opts, "test-project")
		require.Error(t, err)
		require.Contains(t, err.Error(), "plaintext")
	})

	t.Run("encrypt=false is refused when the project's key cannot be read", func(t *testing.T) {
		opts := newPushOptions()
		opts.encrypt = false
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"insufficient_permissions","message":"no"}`))
		}))
		t.Cleanup(srv.Close)
		client := dotenv.NewClient(dotenv.WithBaseURL(srv.URL), dotenv.WithAPIKey("k"), dotenv.WithOrganization("o"))

		_, _, err := resolvePushEncryptionKey(ctx, client, opts, "test-project")
		require.ErrorContains(t, err, "failed to read the project's encryption key")
	})

	t.Run("encrypt=false on a server-managed project returns an empty key", func(t *testing.T) {
		opts := newPushOptions()
		opts.encrypt = false
		client := newEncKeyServer(t, false, "serverkey")
		got, proof, err := resolvePushEncryptionKey(ctx, client, opts, "test-project")
		require.NoError(t, err)
		require.Nil(t, got)
		require.Empty(t, proof)
	})

	t.Run("client-managed push derives the key proof from the descriptor params", func(t *testing.T) {
		opts := newPushOptions()
		opts.clientKey = filepath.Join(t.TempDir(), "client.key")
		require.NoError(t, os.WriteFile(opts.clientKey, []byte(testClientKey), 0o600))
		_ = captureUI(t)
		client := newEncKeyServer(t, true, "")

		c, proof, err := resolvePushEncryptionKey(ctx, client, opts, "test-project")
		require.NoError(t, err)
		requireSaltedCipher(t, c, testClientKey)

		want, derr := dotenv.DeriveKeyProof(testClientKey, encKeyTestSalt, encKeyTestIters)
		require.NoError(t, derr)
		require.Equal(t, want, proof)
		require.True(t, strings.HasPrefix(proof, "v2:"))
	})
}

func requireSaltedCipher(t *testing.T, c *projectCipher, key string) {
	t.Helper()
	dataKey, err := dotenv.DeriveDataKey(key, encKeyTestSalt, encKeyTestIters)
	require.NoError(t, err)
	stored, err := dotenv.EncryptWithDataKey("A=1", dataKey)
	require.NoError(t, err)

	plaintext, err := c.Decrypt(stored)
	require.NoError(t, err)
	require.Equal(t, "A=1", plaintext)

	written, err := c.Encrypt("B=2")
	require.NoError(t, err)
	plaintext, err = dotenv.DecryptWithKey(written, key, encKeyTestSalt, encKeyTestIters)
	require.NoError(t, err)
	require.Equal(t, "B=2", plaintext)
	_, err = dotenv.DecryptWithLegacyProjectKey(written, key) //nolint:staticcheck // key without a salt
	require.Error(t, err)
}

func TestProjectCipherWithoutSalt(t *testing.T) {
	const serverKey = "52c7e8f043e61267076c35827d6c4be454c70ecac00bf10e79a56d703e32e123"

	t.Run("server-managed key reads and writes data under the padded key", func(t *testing.T) {
		c, err := resolvedKey{key: serverKey, managed: managedServer}.cipher()
		require.NoError(t, err)

		stored, err := dotenv.EncryptWithStrictKey("A=1", []byte(serverKey))
		require.NoError(t, err)
		plaintext, err := c.Decrypt(stored)
		require.NoError(t, err)
		require.Equal(t, "A=1", plaintext)

		written, err := c.Encrypt("B=2")
		require.NoError(t, err)
		plaintext, err = dotenv.DecryptWithLegacyProjectKey(written, serverKey) //nolint:staticcheck // key without a salt
		require.NoError(t, err)
		require.Equal(t, "B=2", plaintext)
	})

	t.Run("client-managed key reads data under the padded key and refuses writes", func(t *testing.T) {
		rk := resolvedKey{key: serverKey, managed: managedClient}
		c, err := rk.cipher()
		require.NoError(t, err)

		stored, err := dotenv.EncryptWithStrictKey("A=1", []byte(serverKey))
		require.NoError(t, err)
		plaintext, err := c.Decrypt(stored)
		require.NoError(t, err)
		require.Equal(t, "A=1", plaintext)

		_, err = rk.writeProof()
		require.ErrorContains(t, err, "no verification configured")
	})
}

func TestOldKeyAndCurrentKeyDecryptTheSameWay(t *testing.T) {
	const key = "52c7e8f043e61267076c35827d6c4be454c70ecac00bf10e79a56d703e32e123"
	for name, hist := range map[string]*dotenv.EncryptionKeyVersion{
		"salted":   {KeyCheckSalt: encKeyTestSalt, KeyCheckIterations: encKeyTestIters},
		"unsalted": {},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := resolvedKey{key: key, proofSalt: hist.KeyCheckSalt, proofIters: hist.KeyCheckIterations}.cipher()
			require.NoError(t, err)
			written, err := c.Encrypt("A=1")
			require.NoError(t, err)

			plaintext, err := decryptUnderOldKey(written, key, hist)
			require.NoError(t, err)
			require.Equal(t, "A=1", plaintext)
		})
	}
}

func TestStoreSecretLevelSendsOnlyTheV2KeyProof(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	client := dotenv.NewClient(dotenv.WithBaseURL(srv.URL), dotenv.WithAPIKey("test-key"), dotenv.WithOrganization("test-org"))
	file := filepath.Join(t.TempDir(), ".env")
	require.NoError(t, os.WriteFile(file, []byte("A=1\n"), 0o600))
	_ = captureUI(t)

	rk := resolvedKey{key: testClientKey, managed: managedClient, proofSalt: encKeyTestSalt, proofIters: encKeyTestIters}
	c, err := rk.cipher()
	require.NoError(t, err)
	proof, err := dotenv.DeriveKeyProof(rk.key, rk.proofSalt, rk.proofIters)
	require.NoError(t, err)

	require.NoError(t, secrets.StoreLevel(context.Background(), client, secrets.Path{Project: testProjectSlug}, file,
		secrets.StoreOptions{Encrypter: c, KeyProof: proof, Force: true}))

	require.Equal(t, proof, body["key_proof_v2"])
	require.NotContains(t, body, "key_proof")
	plaintext, err := dotenv.DecryptWithKey(body["content"].(string), rk.key, rk.proofSalt, rk.proofIters)
	require.NoError(t, err)
	require.Equal(t, "A=1\n", plaintext)
}

func TestKeyResolverAsksForEachKeyOnce(t *testing.T) {
	t.Setenv(config.EnvClientKey, "")
	_ = captureUI(t)
	prompts := 0
	keys := &keyResolver{
		client:  newEncKeyServer(t, true, ""),
		project: "test-project",
		prompt: func() (string, error) {
			prompts++
			return testClientKey, nil
		},
	}

	first, err := keys.currentCipher(context.Background())
	require.NoError(t, err)
	second, err := keys.currentCipher(context.Background())
	require.NoError(t, err)
	require.Same(t, first, second)
	require.Equal(t, 1, prompts)

	hist := &dotenv.EncryptionKeyVersion{Version: "1", KeyCheckSalt: encKeyTestSalt, KeyCheckIterations: encKeyTestIters}
	sample, err := dotenv.EncryptWithKey("A=1", testClientKey, encKeyTestSalt, encKeyTestIters)
	require.NoError(t, err)
	for range 2 {
		value, oerr := keys.oldKey("1", hist, sample)
		require.NoError(t, oerr)
		require.Equal(t, testClientKey, value)
	}
	require.Equal(t, 2, prompts)
}
