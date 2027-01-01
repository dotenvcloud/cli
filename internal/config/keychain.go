package config

import (
	"errors"
	"os"
	"sync"
	"time"

	"github.com/zalando/go-keyring"
)

const keychainService = "dotenv-cli"

var keychainTimeout = 10 * time.Second

var (
	errKeychainDisabled    = errors.New("keychain disabled by " + EnvNoKeychain)
	errKeychainUnavailable = errors.New("keychain did not respond")
)

type keychainBackend interface {
	Get(service, user string) (string, error)
	Set(service, user, password string) error
	Delete(service, user string) error
}

type osKeychain struct{}

func (osKeychain) Get(service, user string) (string, error) { return keyring.Get(service, user) }
func (osKeychain) Set(service, user, password string) error {
	return keyring.Set(service, user, password)
}
func (osKeychain) Delete(service, user string) error { return keyring.Delete(service, user) }

// keychain reads and writes account credentials in the OS keychain, one entry
// per credential, and remembers what it has seen for the life of the process.
var keychain = newKeychainStore(osKeychain{})

type keychainStore struct {
	mu          sync.Mutex
	backend     keychainBackend
	values      map[string]string
	unavailable bool
}

func newKeychainStore(backend keychainBackend) *keychainStore {
	return &keychainStore{backend: backend, values: map[string]string{}}
}

func keychainEnabled() bool {
	return !parseBool(os.Getenv(EnvNoKeychain))
}

func keychainEntry(id, field string) string {
	return id + "/" + field
}

// call runs op against the backend, giving up after keychainTimeout; after a
// timeout the keychain is treated as unavailable for the rest of the process.
func (k *keychainStore) call(op func() error) error {
	if k.unavailable {
		return errKeychainUnavailable
	}
	done := make(chan error, 1)
	go func() { done <- op() }()
	select {
	case err := <-done:
		return err
	case <-time.After(keychainTimeout):
		k.unavailable = true
		return errKeychainUnavailable
	}
}

func (k *keychainStore) get(entry string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if value, ok := k.values[entry]; ok {
		if value == "" {
			return "", keyring.ErrNotFound
		}
		return value, nil
	}
	var value string
	err := k.call(func() (err error) {
		value, err = k.backend.Get(keychainService, entry)
		return err
	})
	if errors.Is(err, keyring.ErrNotFound) {
		k.values[entry] = ""
	}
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
	if k.values[entry] == value {
		return nil
	}
	if err := k.call(func() error { return k.backend.Set(keychainService, entry, value) }); err != nil {
		return err
	}
	k.values[entry] = value
	return nil
}

func (k *keychainStore) delete(entry string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if value, ok := k.values[entry]; ok && value == "" {
		return nil
	}
	err := k.call(func() error { return k.backend.Delete(keychainService, entry) })
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	k.values[entry] = ""
	return nil
}

// readAuth returns auth with its credentials read from the keychain entries
// under auth.KeychainID. A missing entry leaves that credential empty.
func (k *keychainStore) readAuth(stored *AuthData, oauth bool) (AuthData, error) {
	auth := *stored
	for _, field := range accountCredentialFields(&auth, oauth) {
		value, err := k.get(keychainEntry(auth.KeychainID, field.name))
		if err != nil && !errors.Is(err, keyring.ErrNotFound) {
			return AuthData{}, err
		}
		*field.value = value
	}
	return auth, nil
}

// saveAuth stores auth's credentials under id, removing the entries of empty
// ones. On failure it removes the entries it wrote.
func (k *keychainStore) saveAuth(id string, auth *AuthData, oauth bool) error {
	var written []string
	for _, field := range accountCredentialFields(auth, oauth) {
		entry := keychainEntry(id, field.name)
		var err error
		if *field.value != "" {
			err = k.set(entry, *field.value)
			written = append(written, entry)
		} else {
			err = k.delete(entry)
		}
		if err != nil {
			for _, w := range written {
				_ = k.delete(w)
			}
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

func accountCredentialFields(auth *AuthData, oauth bool) []credentialField {
	fields := credentialFields(auth)
	if oauth {
		return fields[1:]
	}
	return fields[:1]
}

func withoutCredentials(stored *AuthData) AuthData {
	auth := *stored
	for _, field := range credentialFields(&auth) {
		*field.value = ""
	}
	return auth
}
