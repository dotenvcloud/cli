package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	dotenv "github.com/dotenvcloud/sdk-go"
)

const (
	testOrgULIDA = "01AAAAAAAAAAAAAAAAAAAAAAAA"
	testOrgULIDB = "01BBBBBBBBBBBBBBBBBBBBBBBB"
	testOrgName  = "Acme"
)

func TestOrganizationOptionsNameEachOrganizationByULID(t *testing.T) {
	orgs := []*dotenv.Organization{
		{ULID: testOrgULIDA, Name: testOrgName},
		{ULID: testOrgULIDB, Name: testOrgName},
	}

	assert.Equal(t, []string{
		testOrgName + " (" + testOrgULIDA + ")",
		testOrgName + " (" + testOrgULIDB + ")",
	}, organizationOptions(orgs))
}

func TestPickOrganizationReturnsTheSelectedOrganization(t *testing.T) {
	orgs := []*dotenv.Organization{
		{ULID: testOrgULIDA, Name: testOrgName},
		{ULID: testOrgULIDB, Name: "Beta"},
	}

	info := pickOrganization(orgs, "Beta ("+testOrgULIDB+")")

	require.NotNil(t, info)
	assert.Equal(t, testOrgULIDB, info.ULID)
	assert.Equal(t, "Beta", info.Name)
	assert.Nil(t, pickOrganization(orgs, "Gone (01CCCCCCCCCCCCCCCCCCCCCCCC)"))
}

func TestOrganizationInfoFallsBackToTheID(t *testing.T) {
	assert.Equal(t, "42", organizationInfo(&dotenv.Organization{ID: "42", Name: testOrgName}).ULID)
	assert.Equal(t, testOrgULIDA, organizationInfo(&dotenv.Organization{ID: "42", ULID: testOrgULIDA}).ULID)
}

func TestPrintOrganizationsShowsEachOrganizationULID(t *testing.T) {
	orgs := []*dotenv.UserOrganization{{ID: "7", ULID: testOrgULIDA, Name: testOrgName, Role: "owner"}}

	t.Setenv("DOTENV_CONFIG_DIR", t.TempDir())

	for _, verbose := range []bool{false, true} {
		buf := captureUI(t)
		oldVerbose := authInfoVerbose
		authInfoVerbose = verbose
		printOrganizations(orgs)
		authInfoVerbose = oldVerbose

		assert.Contains(t, buf.String(), testOrgULIDA)
		assert.NotContains(t, buf.String(), "()")
	}
}
