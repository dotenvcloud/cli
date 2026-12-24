package cmd

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	dotenv "github.com/dotenvcloud/sdk-go"
)

const (
	permissionProjectRead   = "project:read"
	permissionSecretDecrypt = "secret:decrypt"
	testProjectID           = "api"
	testUpgradeURL          = "https://dotenv.cloud/o/abc/billing"
)

func TestForbiddenErrorNamesTheRequiredPermission(t *testing.T) {
	forbidden := &dotenv.ErrForbidden{Resource: resourceProject, ID: testProjectID, RequiredPermission: permissionSecretDecrypt}

	assert.EqualError(t, handleForbiddenError(forbidden, nil),
		"access denied: this API key lacks the 'secret:decrypt' permission to access project 'api'")
	assert.EqualError(t, handleForbiddenError(&dotenv.ErrForbidden{RequiredPermission: permissionProjectRead}, nil),
		"access denied: this API key lacks the 'project:read' permission for this request")
}

func TestPlanLimitErrorShowsTheUpgradeLink(t *testing.T) {
	var sdkErr error = &dotenv.ErrPlanLimitExceeded{
		Message:    "Your organization has exceeded its project limit. Please upgrade your plan to continue.",
		Resource:   "projects",
		UpgradeURL: testUpgradeURL,
	}

	assert.EqualError(t, HandleAPIError(fmt.Errorf("create project: %w", sdkErr)),
		"plan limit exceeded: Your organization has exceeded its project limit. Please upgrade your plan to continue.\n"+
			"Upgrade: https://dotenv.cloud/o/abc/billing")
}

func TestPlanLimitErrorDoesNotRepeatALinkTheMessageHas(t *testing.T) {
	var sdkErr error = &dotenv.ErrPlanLimitExceeded{
		Message:    "Monthly API call limit reached for Acme. Raise your overage cap or upgrade: https://dotenv.cloud/o/abc/billing",
		UpgradeURL: testUpgradeURL,
	}

	assert.EqualError(t, HandleAPIError(sdkErr),
		"plan limit exceeded: Monthly API call limit reached for Acme. Raise your overage cap or upgrade: https://dotenv.cloud/o/abc/billing")
}

func TestPlanLimitErrorWithoutALink(t *testing.T) {
	var sdkErr error = &dotenv.ErrPlanLimitExceeded{Message: "Project limit reached"}

	assert.EqualError(t, HandleAPIError(sdkErr), "plan limit exceeded: Project limit reached")
}

func TestPaymentOverdueErrorShowsThePayLink(t *testing.T) {
	var sdkErr error = &dotenv.ErrPaymentOverdue{
		Message: "This organization is suspended until its overdue invoices are paid.",
		PayURL:  "https://dotenv.cloud/pay/inv_1",
	}

	assert.EqualError(t, HandleAPIError(fmt.Errorf("pull: %w", sdkErr)),
		"payment overdue: This organization is suspended until its overdue invoices are paid.\n"+
			"Pay the overdue invoice: https://dotenv.cloud/pay/inv_1")
}

func TestPaymentOverdueErrorWithoutALink(t *testing.T) {
	var sdkErr error = &dotenv.ErrPaymentOverdue{Message: "Suspended."}

	assert.EqualError(t, HandleAPIError(sdkErr), "payment overdue: Suspended.")
}

func TestOrgListForbiddenErrorNamesThePermissionWhenItIsKnown(t *testing.T) {
	forbidden := &dotenv.ErrForbidden{Resource: "organizations", RequiredPermission: permissionProjectRead}

	assert.EqualError(t, orgListForbiddenError(forbidden, nil),
		"access denied: this API key lacks the 'project:read' permission to access organizations")
}

func TestOrgListForbiddenErrorHintsAtOAuthOnlyForAnAPIKey(t *testing.T) {
	assert.EqualError(t, orgListForbiddenError(&dotenv.ErrForbidden{}, nil), errOrgListNeedsOAuth.Error())
	assert.EqualError(t, orgListForbiddenError(&dotenv.ErrForbidden{}, oauthAccount(time.Now().Add(time.Hour))),
		"access denied: your account lacks permission for this request")
}
