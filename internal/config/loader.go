package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"

	"github.com/dotenvcloud/cli/internal/config/crypto"
	"github.com/dotenvcloud/cli/internal/constants"
	"github.com/dotenvcloud/cli/internal/ui"
)

// Loader handles configuration loading and saving
type Loader struct {
	path   string
	crypto *crypto.SimpleCrypto
}

// NewLoader creates a new configuration loader
func NewLoader(path string) *Loader {
	if path == "" {
		// Check for DOTENV_CONFIG_DIR environment variable
		if configDir := os.Getenv("DOTENV_CONFIG_DIR"); configDir != "" {
			path = filepath.Join(configDir, "config.yaml")
		} else {
			path, _ = ConfigPath()
		}
	}

	return &Loader{
		path:   path,
		crypto: crypto.NewSimpleCrypto(),
	}
}

// Load reads and decrypts the configuration
func (l *Loader) Load() (*Config, error) {
	// Check if config file exists
	if _, err := os.Stat(l.path); os.IsNotExist(err) {
		// Return default config if file doesn't exist
		return DefaultConfig(), nil
	}

	// Read file
	data, err := os.ReadFile(l.path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config: %w", err)
	}

	// Parse YAML
	var config Config
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}

	// Check for legacy configuration
	if config.HasLegacyConfig() {
		return nil, fmt.Errorf("old configuration format detected. Please run 'dotenv init' to set up the new account system")
	}

	for name := range config.Accounts {
		account := config.Accounts[name]
		auth, err := l.readAuth(&account)
		if err != nil {
			stored := account.Auth
			account.unreadableAuth = &stored
			account.Auth = withoutCredentials(&account.Auth)
			account.Auth.KeychainID = ""
			warnUnreadable(name)
		} else {
			account.Auth = auth
		}
		config.Accounts[name] = account
	}

	// Validate configuration
	if err := l.validate(&config); err != nil {
		return nil, fmt.Errorf("invalid configuration: %w", err)
	}

	return &config, nil
}

// Update reads the configuration, applies change and writes the result while
// holding the config lock, so concurrent CLI invocations never overwrite each
// other's edits. Nothing is written when change returns an error.
func (l *Loader) Update(change func(*Config) error) error {
	lock, err := l.lock()
	if err != nil {
		return err
	}
	defer lock.release()

	config, err := l.Load()
	if err != nil {
		return err
	}
	if err := change(config); err != nil {
		return err
	}
	return l.write(config)
}

// Save replaces the configuration with config. Use Update to change the
// configuration on disk.
func (l *Loader) Save(config *Config) error {
	lock, err := l.lock()
	if err != nil {
		return err
	}
	defer lock.release()

	return l.write(config)
}

func (l *Loader) lock() (*fileLock, error) {
	if err := os.MkdirAll(filepath.Dir(l.path), 0700); err != nil {
		return nil, fmt.Errorf("failed to create config directory: %w", err)
	}
	return acquireFileLock(l.path+".lock", 5*time.Second)
}

// write stores the credentials and atomically writes config; the caller holds
// the lock. Keychain entries of accounts no longer in the file are deleted.
func (l *Loader) write(config *Config) error {
	dir := filepath.Dir(l.path)
	previousIDs := l.storedKeychainIDs()

	configCopy := *config
	configCopy.Accounts = make(map[string]Account)
	keptIDs := map[string]bool{}
	for name := range config.Accounts {
		account := config.Accounts[name]
		auth, err := l.storeAuth(name, &account)
		if err != nil {
			return err
		}
		account.Auth = auth
		configCopy.Accounts[name] = account
		keptIDs[auth.KeychainID] = true
	}

	// Marshal to YAML
	data, err := yaml.Marshal(&configCopy)
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	tmp, err := os.CreateTemp(dir, filepath.Base(l.path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("failed to write config: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("failed to write config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("failed to write config: %w", err)
	}

	if err := os.Rename(tmp.Name(), l.path); err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}

	for _, id := range previousIDs {
		if !keptIDs[id] {
			keychain.deleteAuth(id)
		}
	}

	return nil
}

// readAuth returns the account's credentials from the keychain or, for an
// account stored in the file, decrypted from it. OAuth tokens that cannot be
// decrypted are kept as written, for files from before tokens were encrypted.
func (l *Loader) readAuth(account *Account) (AuthData, error) {
	auth := account.Auth
	if auth.KeychainID != "" {
		var err error
		if auth, err = keychain.readAuth(&auth, account.IsOAuth()); err != nil {
			return AuthData{}, err
		}
	} else if auth.APIKey != "" {
		decrypted, err := l.crypto.Decrypt(auth.APIKey)
		if err != nil {
			return AuthData{}, err
		}
		auth.APIKey = decrypted
	}
	if auth.KeychainID == "" {
		auth.AccessToken = l.tryDecrypt(auth.AccessToken)
		auth.RefreshToken = l.tryDecrypt(auth.RefreshToken)
	}

	withAuth := *account
	withAuth.Auth = auth
	if withAuth.GetToken() == "" {
		return AuthData{}, errors.New("no saved credentials")
	}
	return auth, nil
}

// storeAuth returns the auth to write for an account: the credentials move to
// the keychain when one is available and are encrypted into the file
// otherwise. An account whose credentials could not be read keeps its stored
// auth until it logs in again.
func (l *Loader) storeAuth(name string, account *Account) (AuthData, error) {
	if account.CredentialsUnreadable() {
		return *account.unreadableAuth, nil
	}

	auth := account.Auth
	if keychainEnabled() {
		if auth.KeychainID == "" {
			auth.KeychainID = uuid.NewString()
		}
		if keychain.saveAuth(auth.KeychainID, &auth, account.IsOAuth()) == nil {
			return withoutCredentials(&auth), nil
		}
	}

	auth.KeychainID = ""
	for _, field := range credentialFields(&auth) {
		if *field.value == "" {
			continue
		}
		encrypted, err := l.crypto.Encrypt(*field.value)
		if err != nil {
			return AuthData{}, fmt.Errorf("failed to encrypt %s for account %s: %w", field.name, name, err)
		}
		*field.value = encrypted
	}
	return auth, nil
}

// storedKeychainIDs returns the keychain IDs in the file as it is on disk.
func (l *Loader) storedKeychainIDs() []string {
	data, err := os.ReadFile(l.path)
	if err != nil {
		return nil
	}
	var stored Config
	if yaml.Unmarshal(data, &stored) != nil {
		return nil
	}
	var ids []string
	for name := range stored.Accounts {
		if id := stored.Accounts[name].Auth.KeychainID; id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

var warnedUnreadable sync.Map

func warnUnreadable(name string) {
	if _, warned := warnedUnreadable.LoadOrStore(name, true); !warned {
		fmt.Fprintf(ui.Stderr, "%s %s\n", ui.Warning("!"), UnreadableCredentialsError(name))
	}
}

// Exists checks if configuration file exists
func (l *Loader) Exists() bool {
	_, err := os.Stat(l.path)
	return err == nil
}

// validate ensures the configuration is valid
func (l *Loader) validate(config *Config) error {
	if config.Version == "" {
		return fmt.Errorf("missing version")
	}

	for name := range config.Accounts {
		account := config.Accounts[name]
		if err := l.validateAccount(name, &account); err != nil {
			return err
		}
		config.Accounts[name] = account
	}

	if config.CurrentAccount != "" {
		if _, exists := config.Accounts[config.CurrentAccount]; !exists {
			return fmt.Errorf("current account '%s' not found", config.CurrentAccount)
		}
	}

	return nil
}

func (l *Loader) validateAccount(name string, account *Account) error {
	if account.AuthType != constants.AuthTypeOAuth && account.AuthType != constants.AuthTypeAPIKey {
		return fmt.Errorf("account %s: invalid auth type '%s'", name, account.AuthType)
	}

	if account.APIURL == "" {
		account.APIURL = constants.LegacyAPIURL
	}

	if account.AuthType == constants.AuthTypeOAuth {
		return validateOAuthAccount(name, account)
	}
	return validateAPIKeyAccount(name, account)
}

func validateOAuthAccount(name string, account *Account) error {
	if len(account.Organizations) == 0 {
		return fmt.Errorf("account %s: OAuth account has no organizations", name)
	}
	if account.CurrentOrganization == "" {
		return nil
	}
	for _, org := range account.Organizations {
		if org.ULID == account.CurrentOrganization {
			return nil
		}
	}
	return fmt.Errorf("account %s: current organization '%s' not found", name, account.CurrentOrganization)
}

func validateAPIKeyAccount(name string, account *Account) error {
	if account.Organization == nil {
		return fmt.Errorf("account %s: API key account missing organization info", name)
	}
	if account.Auth.APIKey == "" && !account.CredentialsUnreadable() {
		return fmt.Errorf("account %s: API key account missing API key", name)
	}
	return nil
}

// Backup creates a backup of the current configuration
func (l *Loader) Backup() error {
	if !l.Exists() {
		return nil // Nothing to backup
	}

	source, err := os.Open(l.path)
	if err != nil {
		return err
	}
	defer source.Close()

	backupPath := l.path + ".backup"
	// 0600: the backup is a full copy of the config (encrypted credentials and
	// all) and must not be world-readable like os.Create's umask default.
	dest, err := os.OpenFile(backupPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer dest.Close()

	_, err = io.Copy(dest, source)
	return err
}

// RestoreBackup restores configuration from backup
func (l *Loader) RestoreBackup() error {
	backupPath := l.path + ".backup"
	if _, err := os.Stat(backupPath); os.IsNotExist(err) {
		return fmt.Errorf("no backup found")
	}

	return os.Rename(backupPath, l.path)
}

// tryDecrypt decrypts a stored credential, returning the original value
// unchanged when it cannot be decrypted (e.g. a plaintext value written by a
// config from before OAuth tokens were encrypted). This makes the move to
// encrypting tokens backward-compatible without a migration step.
func (l *Loader) tryDecrypt(value string) string {
	if value == "" {
		return value
	}
	if decrypted, err := l.crypto.Decrypt(value); err == nil {
		return decrypted
	}
	return value
}

// Path returns the configuration file path
func (l *Loader) Path() string {
	return l.path
}
