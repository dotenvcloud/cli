package cmd

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
)

var serverAPIKeyAbilities = []string{
	"*",
	"secret:read", "secret:write", "secret:decrypt", "secret:history", "secret:restore", "secret:purge",
	"key:retrieve", "key:rotate",
	"project:create", "project:read", "project:update", "project:delete",
	"target:create", "target:read", "target:update", "target:delete",
	"environment:create", "environment:read", "environment:update", "environment:delete",
	"team:create", "team:read", "team:update", "team:delete",
	"organization:create", "organization:read", "organization:update", "organization:delete",
	"api-token:create", "api-token:read", "api-token:update", "api-token:delete",
	"member:create", "member:read", "member:update", "member:delete",
	"billing:read", "billing:write",
}

func TestAPIKeyAbilitiesMatchServer(t *testing.T) {
	names := make([]string, 0, len(availableAbilities))
	for _, a := range availableAbilities {
		names = append(names, a.name)
	}
	assert.ElementsMatch(t, serverAPIKeyAbilities, names)
}

func TestAPIKeysCreateHelpListsServerAbilities(t *testing.T) {
	listed := regexp.MustCompile(`(?m)^\s+(\S+)\s{2,}`).FindAllStringSubmatch(newAPIKeysCreateCmd().Long, -1)
	names := make([]string, 0, len(listed))
	for _, m := range listed {
		names = append(names, m[1])
	}
	assert.ElementsMatch(t, serverAPIKeyAbilities, names)
}

func TestAPIKeysExampleUsesServerAbilities(t *testing.T) {
	m := regexp.MustCompile(`--abilities="([^"]+)"`).FindStringSubmatch(newAPIKeysCmd().Example)
	if assert.Len(t, m, 2) {
		for _, a := range regexp.MustCompile(`,`).Split(m[1], -1) {
			assert.Contains(t, serverAPIKeyAbilities, a)
		}
	}
}
