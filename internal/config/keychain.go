package config

import (
	"errors"
	"os"
	"sync"

	"github.com/zalando/go-keyring"
)

const keychainService = "dotenv-cli"

var errKeychainDisabled = errors.New("keychain disabled by " + EnvNoKeychain)

// keychain reads and writes account credentials in the OS keychain, one entry
// per credential, and remembers the values it has seen for the life of the
// process.
var keychain = &keychainStore{values: map[string]string{}}

type keychainStore struct {
	mu     sync.Mutex
	values map[string]string
}

func keychainEnabled() bool {
	return !parseBool(os.Getenv(EnvNoKeychain))
}

func keychainEntry(id, field string) string {
	return id + "/" + field
}

func (k *keychainStore) get(entry string) (string, error) {
	if !keychainEnabled() {
		return "", errKeychainDisabled
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if value, ok := k.values[entry]; ok {
		return value, nil
	}
	value, err := keyring.Get(keychainService, entry)
	if err != nil {
		return "", err
	}
	k.values[entry] = value
	return value, nil
}

func (k *keychainStore) set(entry, value string) error {
	if !keychainEnabled() {
		return errKeychainDisabled
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if current, ok := k.values[entry]; ok && current == value {
		return nil
	}
	if err := keyring.Set(keychainService, entry, value); err != nil {
		return err
	}
	k.values[entry] = value
	return nil
}

func (k *keychainStore) delete(entry string) error {
	if !keychainEnabled() {
		return errKeychainDisabled
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.values, entry)
	if err := keyring.Delete(keychainService, entry); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return nil
}

// readAuth returns auth with its credentials read from the keychain entries
// under auth.KeychainID. A missing entry leaves that credential empty.
func (k *keychainStore) readAuth(stored *AuthData) (AuthData, error) {
	auth := *stored
	for _, field := range credentialFields(&auth) {
		value, err := k.get(keychainEntry(auth.KeychainID, field.name))
		if err != nil && !errors.Is(err, keyring.ErrNotFound) {
			return AuthData{}, err
		}
		*field.value = value
	}
	return auth, nil
}

// saveAuth stores auth's credentials under id, removing the entries of empty
// ones. On failure it removes every entry under id.
func (k *keychainStore) saveAuth(id string, auth *AuthData) error {
	for _, field := range credentialFields(auth) {
		entry := keychainEntry(id, field.name)
		var err error
		if *field.value != "" {
			err = k.set(entry, *field.value)
		} else {
			err = k.delete(entry)
		}
		if err != nil {
			k.deleteAuth(id)
			return err
		}
	}
	return nil
}

func (k *keychainStore) deleteAuth(id string) {
	for _, field := range credentialFields(&AuthData{}) {
		_ = k.delete(keychainEntry(id, field.name))
	}
}

type credentialField struct {
	name  string
	value *string
}

func credentialFields(auth *AuthData) []credentialField {
	return []credentialField{
		{"api_key", &auth.APIKey},
		{"access_token", &auth.AccessToken},
		{"refresh_token", &auth.RefreshToken},
	}
}

func withoutCredentials(stored *AuthData) AuthData {
	auth := *stored
	for _, field := range credentialFields(&auth) {
		*field.value = ""
	}
	return auth
}
