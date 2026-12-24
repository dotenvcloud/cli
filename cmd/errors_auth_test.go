package cmd

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/internal/config"
	"github.com/dotenvcloud/cli/internal/constants"
)

func oauthAccount(expiresAt time.Time) *config.Account {
	return &config.Account{AuthType: constants.AuthTypeOAuth, Auth: config.AuthData{ExpiresAt: expiresAt}}
}

func TestUnauthorizedErrorNamesTheCredentialInUse(t *testing.T) {
	assert.EqualError(t, handleUnauthorizedError(nil), "authentication failed: the API key is invalid or expired")
	assert.EqualError(t, handleUnauthorizedError(&config.Account{AuthType: constants.AuthTypeAPIKey}),
		"authentication failed: the API key is invalid or expired")
	assert.ErrorContains(t, handleUnauthorizedError(oauthAccount(time.Now().Add(-time.Minute))), "session has expired")
	assert.ErrorContains(t, handleUnauthorizedError(oauthAccount(time.Now().Add(time.Hour))), "Run 'dotenv login'")
}

func TestForbiddenErrorNamesWhatThePermissionWasMissingFor(t *testing.T) {
	project := &dotenv.ErrForbidden{Resource: "project", ID: "api"}

	assert.EqualError(t, handleForbiddenError(project, nil), "access denied: this API key lacks permission to access project 'api'")
	assert.EqualError(t, handleForbiddenError(project, oauthAccount(time.Now().Add(time.Hour))),
		"access denied: your account lacks permission to access project 'api'")
	assert.EqualError(t, handleForbiddenError(&dotenv.ErrForbidden{Resource: "secrets"}, nil),
		"access denied: this API key lacks permission to access secrets")
	assert.EqualError(t, handleForbiddenError(&dotenv.ErrForbidden{}, nil),
		"access denied: this API key lacks permission for this request")
}
