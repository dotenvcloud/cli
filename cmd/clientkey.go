package cmd

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/internal/config"
	"github.com/dotenvcloud/cli/internal/ui"
)

// resolvedKey is the outcome of resolving a project's encryption key. It carries
// the (non-secret) PBKDF2 data-key parameters for BOTH custody modes — server-
// managed projects now derive the AES key the same way as client-managed.
type resolvedKey struct {
	key        string // RAW key string (never hex/base64-decoded)
	managed    string // "server" | "client"
	proofSalt  string // base64 PBKDF2 data-key salt (sent for both modes)
	proofIters int    // PBKDF2 iterations
}

// projectCipher encrypts and decrypts a project's secrets. A key with a salt
// uses the PBKDF2 data key (dotenv.DeriveDataKey); a server-managed key without
// a salt uses the key string '0'-padded or truncated to 32 bytes.
type projectCipher struct {
	dataKey   []byte
	legacyKey string
}

func (c *projectCipher) encrypt(plaintext string) (string, error) {
	if c.dataKey != nil {
		return dotenv.EncryptWithDataKey(plaintext, c.dataKey)
	}
	return dotenv.EncryptWithStrictKey(plaintext, []byte(c.legacyKey))
}

func (c *projectCipher) decrypt(ciphertext string) (string, error) {
	if c.dataKey != nil {
		return dotenv.DecryptWithDataKey(ciphertext, c.dataKey)
	}
	return dotenv.DecryptWithLegacyProjectKey(ciphertext, c.legacyKey) //nolint:staticcheck // key without a salt
}

// cipher returns the project cipher. Both server- and client-managed projects
// derive the AES key via dotenv.DeriveDataKey(key, salt, iterations); the only
// difference is custody. Both the CLI and the browser MUST derive this way or
// they cannot decrypt each other's data.
func (rk resolvedKey) cipher() (*projectCipher, error) {
	return newProjectCipher(rk.key, rk.proofSalt, rk.proofIters)
}

// newProjectCipher picks the key content is encrypted under: the data key
// derived from the salt and iterations, or the key itself when it has no salt.
func newProjectCipher(key, salt string, iterations int) (*projectCipher, error) {
	if salt == "" {
		return &projectCipher{legacyKey: key}, nil
	}
	dataKey, err := dotenv.DeriveDataKey(key, salt, iterations)
	if err != nil {
		return nil, fmt.Errorf("failed to derive data key: %w", err)
	}
	return &projectCipher{dataKey: dataKey}, nil
}

// writeProof returns the key proof the server checks on a write to a
// client-managed project, and refuses a client-managed key without a salt.
// Server-managed projects send no proof.
func (rk resolvedKey) writeProof() (string, error) {
	if rk.managed != managedClient {
		return "", nil
	}
	if rk.proofSalt == "" {
		return "", fmt.Errorf(
			"this project's client-managed key has no verification configured; " +
				"re-establish its encryption key (web key setup) or recreate it " +
				"with `dotenv project create --storage client`",
		)
	}
	proof, err := dotenv.DeriveKeyProof(rk.key, rk.proofSalt, rk.proofIters)
	if err != nil {
		return "", fmt.Errorf("failed to derive key proof: %w", err)
	}
	return proof, nil
}

// resolveEncryptionKey resolves the project's current key; see
// keyResolver.currentKey.
func resolveEncryptionKey(
	ctx context.Context,
	client *dotenv.Client,
	projectSlug, clientKeyFlag string,
	prompt func() (string, error),
) (resolvedKey, error) {
	keys := &keyResolver{client: client, project: projectSlug, clientKeyFlag: clientKeyFlag, prompt: prompt}
	return keys.currentKey(ctx)
}

// keyResolver resolves a project's key descriptor, its current key and each
// old key version at most once per run, so one command never fetches or asks
// for the same key twice.
type keyResolver struct {
	client        *dotenv.Client
	project       string
	clientKeyFlag string
	oldKeys       []string
	prompt        func() (string, error)

	desc   *dotenv.EncryptionKey
	key    *resolvedKey
	cipher *projectCipher
	old    map[string]string
}

func (r *keyResolver) descriptor(ctx context.Context) (*dotenv.EncryptionKey, error) {
	if r.desc != nil {
		return r.desc, nil
	}
	desc, resp, err := r.client.Encryption.GetEncryptionKey(ctx, r.project)
	if resp != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return nil, err
	}
	r.desc = desc
	return desc, nil
}

func isClientManaged(desc *dotenv.EncryptionKey) bool {
	return desc.IsClientManaged || desc.Managed == managedClient
}

// clientManaged reports whether the project uses client-managed encryption.
func (r *keyResolver) clientManaged(ctx context.Context) (bool, error) {
	desc, err := r.descriptor(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to read the project's encryption key: %w", err)
	}
	return isClientManaged(desc), nil
}

// currentKey returns the project encryption key as a RAW STRING — it is never
// hex/base64-decoded, because the platform contract derives the AES key from
// the key string's bytes (see dotenv.DeriveDataKey). Decoding it here would
// break decryption of data written by the web app and JS SDK.
//
// The key descriptor gives the storage mode:
//
//   - server-managed: the server hands back the key; any --client-key is ignored.
//   - client-managed: the server returns only the proof params (no key), so the
//     key is resolved from the --client-key file, then the
//     DOTENV_CLIENT_KEY env var, then the interactive prompt.
//
// Both modes carry the data-key salt and iterations.
func (r *keyResolver) currentKey(ctx context.Context) (resolvedKey, error) {
	if r.key != nil {
		return *r.key, nil
	}
	desc, err := r.descriptor(ctx)
	if err != nil {
		if dotenv.IsNotFound(err) {
			return resolvedKey{}, fmt.Errorf("encryption key not found for project '%s'. The project may not have encryption enabled", r.project)
		}
		return resolvedKey{}, HandleAPIError(err)
	}

	rk := resolvedKey{
		key:        desc.Key,
		managed:    managedServer,
		proofSalt:  desc.KeyCheckSalt,
		proofIters: desc.KeyCheckIterations,
	}
	if !isClientManaged(desc) {
		if r.clientKeyFlag != "" {
			ui.PrintWarningf("project '%s' is server-managed; ignoring --client-key and using the server key.", r.project)
		}
	} else {
		key, kerr := resolveClientKeyValue(
			r.clientKeyFlag, r.prompt,
			"This project uses client-managed encryption. Please provide your encryption key.",
		)
		if kerr != nil {
			return resolvedKey{}, kerr
		}
		rk.key, rk.managed = key, managedClient
	}
	r.key = &rk
	return rk, nil
}

func (r *keyResolver) currentCipher(ctx context.Context) (*projectCipher, error) {
	if r.cipher != nil {
		return r.cipher, nil
	}
	rk, err := r.currentKey(ctx)
	if err != nil {
		return nil, err
	}
	c, err := rk.cipher()
	if err != nil {
		return nil, err
	}
	r.cipher = c
	return c, nil
}

func (r *keyResolver) oldKey(keyVersion string, hist *dotenv.EncryptionKeyVersion, sample string) (string, error) {
	if value, ok := r.old[keyVersion]; ok {
		return value, nil
	}
	value, err := resolveOldClientKey(keyVersion, hist, sample, r.oldKeys, r.prompt)
	if err != nil {
		return "", err
	}
	if r.old == nil {
		r.old = map[string]string{}
	}
	r.old[keyVersion] = value
	return value, nil
}

// resolveClientKeyValue resolves a client-managed key from (in order) the
// --client-key key file, the DOTENV_CLIENT_KEY env var, or
// the interactive prompt. promptIntro, when non-empty, is printed just before
// prompting so the user understands why they are being asked.
func resolveClientKeyValue(
	clientKeyFlag string,
	prompt func() (string, error),
	promptIntro string,
) (string, error) {
	if clientKeyFlag != "" {
		return readKeyFile(flagClientKey, clientKeyFlag, clientKeyAlternatives)
	}

	if envKey := strings.TrimSpace(os.Getenv(config.EnvClientKey)); envKey != "" {
		ui.PrintWarningf(
			"client key read from %s — less safe than a file (it can leak via the process environment). Prefer --client-key=<file>.",
			config.EnvClientKey,
		)
		return envKey, nil
	}

	if promptIntro != "" {
		ui.PrintInfof("%s", promptIntro)
	}
	key, perr := prompt()
	if perr != nil {
		return "", fmt.Errorf(
			"client-managed encryption requires a key; provide one via --client-key=<file>, the %s env var, or the interactive prompt: %w",
			config.EnvClientKey, perr,
		)
	}
	return key, nil
}

const (
	flagClientKey         = "--client-key"
	flagOldKey            = "--old-key"
	clientKeyAlternatives = "the " + config.EnvClientKey + " env var or the interactive prompt"
	oldKeyAlternatives    = "the interactive prompt"
)

// validateKeyFlags checks the key files named by --client-key and --old-key
// before the command does anything else, so a bad local path never costs a
// request.
func validateKeyFlags(cmd *cobra.Command) error {
	if path, err := cmd.Flags().GetString("client-key"); err == nil && path != "" {
		if _, err := readKeyFile(flagClientKey, path, clientKeyAlternatives); err != nil {
			return err
		}
	}
	paths, _ := cmd.Flags().GetStringArray("old-key")
	for _, path := range paths {
		if _, err := readKeyFile(flagOldKey, path, oldKeyAlternatives); err != nil {
			return err
		}
	}
	return nil
}

// readKeyFile reads the key from the file a key flag names. Key flags take
// only a file, so the key itself never lands in shell history or the process
// list. The error never repeats the value, which may be a key; alternatives
// names the other ways to supply it.
func readKeyFile(flag, path, alternatives string) (string, error) {
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return "", fmt.Errorf(
			"%s takes a path to a key file, and the value given is not a readable file. To pass the key itself, use %s",
			flag, alternatives,
		)
	}
	data, err := os.ReadFile(path) // #nosec G304 -- the user's own key file
	if err != nil {
		return "", fmt.Errorf("failed to read the %s file: %w", flag, err)
	}
	return strings.TrimSpace(string(data)), nil
}

// resolveOldClientKey resolves and VALIDATES the key for a rotated client-managed
// key version. Candidates (key files, from repeatable --old-key flags) are
// tried first, then the interactive prompt. A key is
// accepted only if it decrypts sample, a ciphertext under that key version.
// Without a usable sample, a v2 proof served by an older server is checked
// instead, and with neither the first resolvable candidate is accepted
// (AES-GCM authentication is the backstop). No env-var tier on purpose: a stale
// DOTENV_CLIENT_KEY must never silently masquerade as an old key.
func resolveOldClientKey(
	keyVersion string,
	hist *dotenv.EncryptionKeyVersion,
	sample string,
	candidates []string,
	prompt func() (string, error),
) (string, error) {
	verify := func(value string) (bool, error) {
		if isCiphertext(sample) {
			_, err := decryptUnderOldKey(sample, value, hist)
			return err == nil, nil
		}
		if hist == nil || !strings.HasPrefix(hist.KeyCheck, "v2:") {
			return true, nil
		}
		return dotenv.VerifyKeyProof(value, hist.KeyCheckSalt, hist.KeyCheckIterations, hist.KeyCheck)
	}

	for _, candidate := range candidates {
		value, err := readKeyFile(flagOldKey, candidate, oldKeyAlternatives)
		if err != nil {
			return "", err
		}
		ok, verr := verify(value)
		if verr != nil {
			return "", fmt.Errorf("failed to verify old key: %w", verr)
		}
		if ok {
			return value, nil
		}
	}

	ui.PrintInfof("Key v%s is needed to decrypt this data.", keyVersion)
	for range 3 {
		value, err := prompt()
		if err != nil {
			return "", fmt.Errorf("old key v%s is required: %w", keyVersion, err)
		}
		ok, verr := verify(value)
		if verr != nil {
			return "", fmt.Errorf("failed to verify old key: %w", verr)
		}
		if ok {
			return value, nil
		}
		ui.PrintWarningf("that key does not match key v%s — try again.", keyVersion)
	}

	return "", fmt.Errorf("could not resolve a valid key for key version %s", keyVersion)
}

// promptForClientKey prompts the user to enter their encryption key.
func promptForClientKey() (string, error) {
	keyStr, err := ui.Password("Enter encryption key")
	if err != nil {
		return "", fmt.Errorf("failed to read encryption key: %w", err)
	}
	if keyStr == "" {
		return "", fmt.Errorf("encryption key cannot be empty")
	}
	return strings.TrimSpace(keyStr), nil
}

// projectIsClientManaged reports whether the project uses client-managed
// encryption.
func projectIsClientManaged(ctx context.Context, client *dotenv.Client, projectSlug string) (bool, error) {
	return (&keyResolver{client: client, project: projectSlug}).clientManaged(ctx)
}

// decryptUnderOldKey decrypts content with an old client key, deriving the data
// key from the key version's salt when it has one.
func decryptUnderOldKey(content, keyValue string, hist *dotenv.EncryptionKeyVersion) (string, error) {
	salt, iterations := "", 0
	if hist != nil {
		salt, iterations = hist.KeyCheckSalt, hist.KeyCheckIterations
	}
	c, err := newProjectCipher(keyValue, salt, iterations)
	if err != nil {
		return "", err
	}
	return c.decrypt(content)
}

// isCiphertext reports whether value has the base64(IV + ciphertext + tag)
// shape, i.e. can be used to test a key.
func isCiphertext(value string) bool {
	raw, err := base64.StdEncoding.DecodeString(value)
	return err == nil && len(raw) >= 28
}
