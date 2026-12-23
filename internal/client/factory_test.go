package client

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dotenvcloud/cli/internal/config"
	"github.com/dotenvcloud/cli/internal/constants"
)

const (
	caseCustomBaseURL      = "with custom base URL"
	customBaseURL          = "https://custom.api.com"
	testBaseURL            = "https://api.test.com"
	testAPIKey             = "test-api-key"
	testOrgULID            = "test-org"
	caseInsecureSkipVerify = "with insecure skip verify"
	testAccessToken        = "test-access-token"
	testOrgName            = "Test Org"
)

func TestNewFactory(t *testing.T) {
	tests := []struct {
		name           string
		defaultBaseURL string
		expected       string
	}{
		{
			name:           caseCustomBaseURL,
			defaultBaseURL: customBaseURL,
			expected:       customBaseURL,
		},
		{
			name:           "with empty base URL",
			defaultBaseURL: "",
			expected:       "https://api.dotenv.cloud",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			factory := NewFactory(tt.defaultBaseURL)
			assert.NotNil(t, factory)
			assert.Equal(t, tt.expected, factory.defaultBaseURL)
		})
	}
}

func TestNewClient(t *testing.T) {
	factory := NewFactory(testBaseURL)

	tests := []struct {
		name     string
		opts     Options
		validate func(t *testing.T, client interface{})
	}{
		{
			name: "with API key",
			opts: Options{
				BaseURL: testBaseURL,
				APIKey:  testAPIKey,
			},
			validate: func(t *testing.T, client interface{}) {
				assert.NotNil(t, client)
			},
		},
		{
			name: "with bearer token",
			opts: Options{
				BaseURL:     testBaseURL,
				BearerToken: "test-bearer-token",
			},
			validate: func(t *testing.T, client interface{}) {
				assert.NotNil(t, client)
			},
		},
		{
			name: "with organization",
			opts: Options{
				BaseURL:      testBaseURL,
				APIKey:       testAPIKey,
				Organization: testOrgULID,
			},
			validate: func(t *testing.T, client interface{}) {
				assert.NotNil(t, client)
			},
		},
		{
			name: caseInsecureSkipVerify,
			opts: Options{
				BaseURL:            testBaseURL,
				APIKey:             testAPIKey,
				InsecureSkipVerify: true,
			},
			validate: func(t *testing.T, client interface{}) {
				assert.NotNil(t, client)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := factory.NewClient(tt.opts)
			tt.validate(t, client)
		})
	}
}

func TestNewUnauthenticatedClient(t *testing.T) {
	factory := NewFactory(testBaseURL)

	tests := []struct {
		name               string
		baseURL            string
		insecureSkipVerify bool
	}{
		{
			name:               caseCustomBaseURL,
			baseURL:            customBaseURL,
			insecureSkipVerify: false,
		},
		{
			name:               caseInsecureSkipVerify,
			baseURL:            testBaseURL,
			insecureSkipVerify: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := factory.NewUnauthenticatedClient(tt.baseURL, tt.insecureSkipVerify)
			assert.NotNil(t, client)
		})
	}
}

func TestNewClientFromAPIKey(t *testing.T) {
	factory := NewFactory(testBaseURL)

	tests := []struct {
		name         string
		apiKey       string
		baseURL      string
		organization string
	}{
		{
			name:         "with all parameters",
			apiKey:       testAPIKey,
			baseURL:      testBaseURL,
			organization: testOrgULID,
		},
		{
			name:         "without organization",
			apiKey:       testAPIKey,
			baseURL:      testBaseURL,
			organization: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := factory.NewClientFromAPIKey(tt.apiKey, tt.baseURL, tt.organization)
			assert.NotNil(t, client)
		})
	}
}

//nolint:funlen // table-driven test covers many account-shape variants; splitting hurts readability
func TestNewClientFromAccount(t *testing.T) {
	factory := NewFactory(testBaseURL)

	tests := []struct {
		name        string
		account     *config.Account
		includeOrg  bool
		expectError bool
		errorMsg    string
	}{
		{
			name: "OAuth account with valid token",
			account: &config.Account{
				Name:     "test-oauth",
				APIURL:   testBaseURL,
				AuthType: constants.AuthTypeOAuth,
				Auth: config.AuthData{
					AccessToken: testAccessToken,
					TokenType:   constants.TokenTypeBearer,
					ExpiresAt:   *futureTime(3600), // 1 hour from now
				},
				Organizations: []config.OrgInfo{
					{ULID: testOrgULID, Name: testOrgName},
				},
				CurrentOrganization: testOrgULID,
			},
			includeOrg:  true,
			expectError: false,
		},
		{
			name: "OAuth account with expired token",
			account: &config.Account{
				Name:     "test-oauth-expired",
				APIURL:   testBaseURL,
				AuthType: constants.AuthTypeOAuth,
				Auth: config.AuthData{
					AccessToken: testAccessToken,
					TokenType:   constants.TokenTypeBearer,
					ExpiresAt:   *pastTime(3600), // 1 hour ago
				},
			},
			includeOrg:  false,
			expectError: true,
			errorMsg:    "OAuth token expired",
		},
		{
			name: "API key account",
			account: &config.Account{
				Name:     "test-apikey",
				APIURL:   testBaseURL,
				AuthType: constants.AuthTypeAPIKey,
				Auth: config.AuthData{
					APIKey: testAPIKey,
				},
				Organization: &config.OrgInfo{
					ULID: testOrgULID,
					Name: testOrgName,
				},
			},
			includeOrg:  true,
			expectError: false,
		},
		{
			name: "API key account without key",
			account: &config.Account{
				Name:     "test-no-key",
				APIURL:   testBaseURL,
				AuthType: constants.AuthTypeAPIKey,
				Auth: config.AuthData{
					APIKey: "",
				},
			},
			includeOrg:  false,
			expectError: true,
			errorMsg:    "no API key found",
		},
		{
			name: "account without organization when required",
			account: &config.Account{
				Name:     "test-no-org",
				APIURL:   testBaseURL,
				AuthType: constants.AuthTypeAPIKey,
				Auth: config.AuthData{
					APIKey: testAPIKey,
				},
			},
			includeOrg:  true,
			expectError: true,
			errorMsg:    "no organization selected",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := factory.NewClientFromAccount(tt.account, tt.includeOrg)

			if tt.expectError {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errorMsg)
				assert.Nil(t, client)
			} else {
				require.NoError(t, err)
				assert.NotNil(t, client)
			}
		})
	}
}

// Helper functions for testing
func futureTime(seconds int) *time.Time {
	t := time.Now().Add(time.Duration(seconds) * time.Second)
	return &t
}

func pastTime(seconds int) *time.Time {
	t := time.Now().Add(-time.Duration(seconds) * time.Second)
	return &t
}
