package cmd

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/internal/ui"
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
		buf := &bytes.Buffer{}
		orig := ui.Stdout
		ui.Stdout = buf
		printOrganizations(orgs, verbose)
		ui.Stdout = orig

		assert.Contains(t, buf.String(), testOrgULIDA)
		assert.NotContains(t, buf.String(), "()")
	}
}

func TestVerifyAPIKeyOrgAsksTheGivenAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/organizations", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		attributes := `{"ulid":"` + testOrgULIDA + `","name":"` + testOrgName + `"}`
		_, _ = w.Write([]byte(`{"data":[{"type":"organizations","id":"7","attributes":` + attributes + `}]}`))
	}))
	defer srv.Close()

	org, err := verifyAPIKeyOrg(context.Background(), srv.URL, "dek_test_0123456789abcdef0123456789abcdef")

	require.NoError(t, err)
	assert.Equal(t, testOrgULIDA, organizationInfo(org).ULID)
	assert.Equal(t, testOrgName, organizationInfo(org).Name)
}
