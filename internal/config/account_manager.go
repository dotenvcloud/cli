package config

import (
	"fmt"
	"time"

	"github.com/dotenvcloud/cli/internal/constants"
)

const (
	accountFieldAuth                   = "auth"
	accountFieldOrganization           = "organization"
	accountFieldOrganizationFetchedAt  = "organization_fetched_at"
	accountFieldOrganizations          = "organizations"
	accountFieldCurrentOrganization    = "current_organization"
	accountFieldOrganizationsFetchedAt = "organizations_fetched_at"
)

// AccountManager manages accounts in the configuration
type AccountManager struct {
	config *Config
	loader *Loader
}

// NewAccountManager creates a new account manager
func NewAccountManager(configPath string) (*AccountManager, error) {
	loader := NewLoader(configPath)

	config, err := loader.Load()
	if err != nil {
		// If config doesn't exist, create default
		if !loader.Exists() {
			config = DefaultConfig()
			if saveErr := loader.Save(config); saveErr != nil {
				return nil, fmt.Errorf("failed to create default config: %w", saveErr)
			}
		} else {
			return nil, fmt.Errorf("failed to load config: %w", err)
		}
	}

	// Check for legacy config
	if config.HasLegacyConfig() {
		return nil, fmt.Errorf("old configuration format detected. Please run 'dotenv init' to set up the new account system")
	}

	return &AccountManager{
		config: config,
		loader: loader,
	}, nil
}

// Create creates a new account
func (am *AccountManager) Create(name, apiURL, authType string) error {
	return am.create(name, apiURL, authType, nil)
}

func (am *AccountManager) create(name, apiURL, authType string, updates map[string]any) error {
	if name == "" {
		return fmt.Errorf("account name cannot be empty")
	}

	if authType != constants.AuthTypeOAuth && authType != constants.AuthTypeAPIKey {
		return fmt.Errorf("invalid auth type: %s (must be 'oauth' or 'api_key')", authType)
	}

	if apiURL == "" {
		apiURL = constants.LegacyAPIURL
	}

	return am.mutate(func(cfg *Config) error {
		if existing, exists := cfg.Accounts[name]; exists && !existing.CredentialsUnreadable() {
			return fmt.Errorf("account name already exists: %s", name)
		}
		delete(cfg.Accounts, name)

		account := &Account{
			Name:      name,
			AuthType:  authType,
			APIURL:    apiURL,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
			LastUsed:  time.Now(),
		}
		for key, value := range updates {
			applyAccountUpdate(account, key, value)
		}

		return cfg.AddAccount(name, account)
	})
}

// mutate applies change to the configuration on disk under the config lock
// and keeps the result as this manager's view.
func (am *AccountManager) mutate(change func(*Config) error) error {
	var updated *Config
	err := am.loader.Update(func(cfg *Config) error {
		if err := change(cfg); err != nil {
			return err
		}
		updated = cfg
		return nil
	})
	if err != nil {
		return err
	}
	am.config = updated
	return nil
}

// CreateWithAPIKey creates a new API key account
func (am *AccountManager) CreateWithAPIKey(name, apiURL, apiKey string, orgInfo *OrgInfo) error {
	updates := map[string]any{
		accountFieldAuth: AuthData{
			APIKey: apiKey,
		},
		accountFieldOrganization:          orgInfo,
		accountFieldOrganizationFetchedAt: time.Now(),
	}

	return am.create(name, apiURL, constants.AuthTypeAPIKey, updates)
}

// CreateWithOAuth creates a new OAuth account
func (am *AccountManager) CreateWithOAuth(name, apiURL string, tokens TokenResponse, orgs []OrgInfo, selectedOrgULID string) error {
	updates := map[string]any{
		accountFieldAuth: AuthData{
			AccessToken:           tokens.AccessToken,
			RefreshToken:          tokens.RefreshToken,
			TokenType:             tokens.TokenType,
			ExpiresAt:             time.Now().Add(time.Duration(tokens.ExpiresIn) * time.Second),
			RefreshTokenExpiresAt: time.Now().Add(60 * 24 * time.Hour), // 60 days default (matching web app)
		},
		accountFieldOrganizations:          orgs,
		accountFieldCurrentOrganization:    selectedOrgULID,
		accountFieldOrganizationsFetchedAt: time.Now(),
	}

	return am.create(name, apiURL, constants.AuthTypeOAuth, updates)
}

// Update updates an existing account
func (am *AccountManager) Update(name string, updates map[string]any) error {
	return am.mutate(func(cfg *Config) error {
		account, exists := cfg.Accounts[name]
		if !exists {
			return fmt.Errorf("account '%s' not found", name)
		}

		for key, value := range updates {
			applyAccountUpdate(&account, key, value)
		}

		account.UpdatedAt = time.Now()
		account.LastUsed = time.Now()

		cfg.Accounts[name] = account
		return nil
	})
}

func applyAccountUpdate(account *Account, key string, value any) {
	if applyStringField(account, key, value) {
		return
	}
	if applyComplexField(account, key, value) {
		return
	}
	applyTimeField(account, key, value)
}

func applyStringField(account *Account, key string, value any) bool {
	v, ok := value.(string)
	if !ok {
		return false
	}
	switch key {
	case "auth_type":
		account.AuthType = v
	case "api_url":
		account.APIURL = v
	case accountFieldCurrentOrganization:
		account.CurrentOrganization = v
	default:
		return false
	}
	return true
}

func applyComplexField(account *Account, key string, value any) bool {
	switch key {
	case accountFieldAuth:
		if v, ok := value.(AuthData); ok {
			if v.KeychainID == "" {
				v.KeychainID = account.Auth.KeychainID
			}
			account.Auth = v
			return true
		}
	case accountFieldOrganizations:
		if v, ok := value.([]OrgInfo); ok {
			account.Organizations = v
			return true
		}
	case accountFieldOrganization:
		if v, ok := value.(*OrgInfo); ok {
			account.Organization = v
			return true
		}
	}
	return false
}

func applyTimeField(account *Account, key string, value any) {
	v, ok := value.(time.Time)
	if !ok {
		return
	}
	t := v
	switch key {
	case accountFieldOrganizationsFetchedAt:
		account.OrganizationsFetchedAt = &t
	case accountFieldOrganizationFetchedAt:
		account.OrganizationFetchedAt = &t
	}
}

// Use sets an account as the current active account
func (am *AccountManager) Use(name string) error {
	return am.mutate(func(cfg *Config) error {
		if err := cfg.SetCurrentAccount(name); err != nil {
			return err
		}

		account := cfg.Accounts[name]
		account.LastUsed = time.Now()
		cfg.Accounts[name] = account
		return nil
	})
}

// List returns all account names
func (am *AccountManager) List() []string {
	return am.config.ListAccounts()
}

// Get returns an account by name
func (am *AccountManager) Get(name string) (*Account, error) {
	account, exists := am.config.Accounts[name]
	if !exists {
		return nil, fmt.Errorf("Account not found: %s", name)
	}
	return &account, nil
}

// GetCurrent returns the current account
func (am *AccountManager) GetCurrent() (*Account, error) {
	return am.config.GetCurrentAccount()
}

// Remove removes an account
func (am *AccountManager) Remove(name string) error {
	return am.mutate(func(cfg *Config) error {
		return cfg.RemoveAccount(name)
	})
}

// Rename renames an account
func (am *AccountManager) Rename(oldName, newName string) error {
	return am.mutate(func(cfg *Config) error {
		return cfg.RenameAccount(oldName, newName)
	})
}

// RefreshToken updates OAuth tokens
func (am *AccountManager) RefreshToken(name string, tokens TokenResponse) error {
	updates := map[string]any{
		accountFieldAuth: AuthData{
			AccessToken:           tokens.AccessToken,
			RefreshToken:          tokens.RefreshToken,
			TokenType:             tokens.TokenType,
			ExpiresAt:             time.Now().Add(time.Duration(tokens.ExpiresIn) * time.Second),
			RefreshTokenExpiresAt: time.Now().Add(60 * 24 * time.Hour), // 60 days default (matching web app)
		},
	}

	return am.Update(name, updates)
}

// SetOrganization sets the current organization for an OAuth account
func (am *AccountManager) SetOrganization(accountName, orgULID string) error {
	return am.mutate(func(cfg *Config) error {
		account, exists := cfg.Accounts[accountName]
		if !exists {
			return fmt.Errorf("account '%s' not found", accountName)
		}

		if !account.IsOAuth() {
			return fmt.Errorf("cannot change organization for API key account")
		}

		if err := account.SetCurrentOrganization(orgULID); err != nil {
			return err
		}

		cfg.Accounts[accountName] = account
		return nil
	})
}

// RefreshOrganizations updates the organization list for an account
// Returns true if the current organization was removed
func (am *AccountManager) RefreshOrganizations(accountName string, orgs []OrgInfo) (bool, error) {
	orgWasRemoved := false
	err := am.mutate(func(cfg *Config) error {
		account, exists := cfg.Accounts[accountName]
		if !exists {
			return fmt.Errorf("account '%s' not found", accountName)
		}
		orgWasRemoved = refreshAccountOrganizations(&account, orgs)
		account.UpdatedAt = time.Now()
		cfg.Accounts[accountName] = account
		return nil
	})
	return orgWasRemoved, err
}

// refreshAccountOrganizations stores orgs on account and reports whether its
// current organization was removed.
func refreshAccountOrganizations(account *Account, orgs []OrgInfo) bool {
	now := time.Now()
	if !account.IsOAuth() {
		if len(orgs) > 0 {
			account.Organization = &orgs[0]
			account.OrganizationFetchedAt = &now
		}
		return false
	}

	account.Organizations = orgs
	account.OrganizationsFetchedAt = &now

	if account.CurrentOrganization == "" {
		return false
	}
	for _, org := range orgs {
		if org.ULID == account.CurrentOrganization {
			return false
		}
	}

	account.CurrentOrganization = ""
	if len(orgs) > 0 {
		account.CurrentOrganization = orgs[0].ULID
	}
	return true
}

// TokenResponse represents OAuth token response
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
}
