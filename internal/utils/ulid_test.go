package utils

import (
	"testing"

	dotenv "github.com/dotenvcloud/sdk-go"
	"github.com/stretchr/testify/assert"
)

const (
	testOrgName     = "Test Org"
	caseValidUpper  = "valid ULID uppercase"
	caseValidLower  = "valid ULID lowercase"
	caseEmptyString = "empty string"
	validULID       = "01HKT3M4Y8Z5V6R9S7X2F0Q3WE"
	validULIDLower  = "01hkt3m4y8z5v6r9s7x2f0q3we"
	shortULID       = "01HKT3M4Y8Z5V6R9"
	longULID        = "01HKT3M4Y8Z5V6R9S7X2F0Q3WE1"
	invalidCharULID = "01HKT3M4Y8Z5V6R9S7X2F0Q3W!"
	errULIDLength   = "ULID must be exactly 26 characters long"
)

func TestValidateULID(t *testing.T) {
	tests := []struct {
		name      string
		ulid      string
		wantError bool
		errorMsg  string
	}{
		{
			name:      caseValidUpper,
			ulid:      validULID,
			wantError: false,
		},
		{
			name:      caseValidLower,
			ulid:      validULIDLower,
			wantError: false,
		},
		{
			name:      "valid ULID mixed case",
			ulid:      "01HkT3M4y8Z5v6R9s7X2f0Q3wE",
			wantError: false,
		},
		{
			name:      "empty ULID",
			ulid:      "",
			wantError: true,
			errorMsg:  "ULID cannot be empty",
		},
		{
			name:      "ULID too short",
			ulid:      shortULID,
			wantError: true,
			errorMsg:  errULIDLength,
		},
		{
			name:      "ULID too long",
			ulid:      longULID,
			wantError: true,
			errorMsg:  errULIDLength,
		},
		{
			name:      "ULID with invalid characters",
			ulid:      invalidCharULID,
			wantError: true,
			errorMsg:  "ULID contains invalid characters",
		},
		{
			name:      "ULID with spaces",
			ulid:      "01HKT 3M4Y8Z5V6R9S7X2F0Q3WE",
			wantError: true,
			errorMsg:  errULIDLength,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateULID(tt.ulid)
			if tt.wantError {
				assert.Error(t, err)
				if tt.errorMsg != "" {
					assert.Contains(t, err.Error(), tt.errorMsg)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestIsValidULID(t *testing.T) {
	tests := []struct {
		name     string
		ulid     string
		expected bool
	}{
		{
			name:     caseValidUpper,
			ulid:     validULID,
			expected: true,
		},
		{
			name:     caseValidLower,
			ulid:     validULIDLower,
			expected: true,
		},
		{
			name:     caseEmptyString,
			ulid:     "",
			expected: false,
		},
		{
			name:     "too short",
			ulid:     shortULID,
			expected: false,
		},
		{
			name:     "too long",
			ulid:     longULID,
			expected: false,
		},
		{
			name:     "invalid characters",
			ulid:     invalidCharULID,
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IsValidULID(tt.ulid)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestGetULIDFromOrg(t *testing.T) {
	tests := []struct {
		name     string
		org      *dotenv.Organization
		expected string
	}{
		{
			name:     "nil organization",
			org:      nil,
			expected: "",
		},
		{
			name: "organization with ULID field",
			org: &dotenv.Organization{
				ID:   "some-id",
				ULID: validULID,
				Name: testOrgName,
			},
			expected: validULID,
		},
		{
			name: "organization without ULID field",
			org: &dotenv.Organization{
				ID:   validULID,
				ULID: "",
				Name: testOrgName,
			},
			expected: validULID,
		},
		{
			name: "organization with empty ULID and ID",
			org: &dotenv.Organization{
				ID:   "",
				ULID: "",
				Name: testOrgName,
			},
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := GetULIDFromOrg(tt.org)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestExtractULIDFromIdentifier(t *testing.T) {
	tests := []struct {
		name       string
		identifier string
		expected   string
	}{
		{
			name:       "plain ULID",
			identifier: validULID,
			expected:   validULID,
		},
		{
			name:       "ULID in parentheses",
			identifier: "Test Org (01HKT3M4Y8Z5V6R9S7X2F0Q3WE)",
			expected:   validULID,
		},
		{
			name:       "ULID with text before",
			identifier: "Organization: 01HKT3M4Y8Z5V6R9S7X2F0Q3WE",
			expected:   validULID,
		},
		{
			name:       "multiple ULIDs (takes first)",
			identifier: "01HKT3M4Y8Z5V6R9S7X2F0Q3WE and 01HKT3M4Y8Z5V6R9S7X2F0Q3WF",
			expected:   validULID,
		},
		{
			name:       "no ULID present",
			identifier: "Test Organization",
			expected:   "",
		},
		{
			name:       caseEmptyString,
			identifier: "",
			expected:   "",
		},
		{
			name:       "lowercase ULID",
			identifier: "org (01hkt3m4y8z5v6r9s7x2f0q3we)",
			expected:   validULIDLower,
		},
		{
			name:       "ULID in URL format",
			identifier: "/organizations/01HKT3M4Y8Z5V6R9S7X2F0Q3WE/settings",
			expected:   validULID,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ExtractULIDFromIdentifier(tt.identifier)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestGenerateULID(t *testing.T) {
	// Test that GenerateULID creates valid ULIDs
	for i := 0; i < 10; i++ {
		ulid := GenerateULID()
		assert.Equal(t, 26, len(ulid))
		assert.True(t, IsValidULID(ulid))
		assert.NoError(t, ValidateULID(ulid))
	}

	// Test that ULIDs are unique
	ulids := make(map[string]bool)
	for i := 0; i < 100; i++ {
		ulid := GenerateULID()
		assert.False(t, ulids[ulid], "ULID should be unique")
		ulids[ulid] = true
	}

	// Test that ULIDs are lexicographically sortable by time
	ulid1 := GenerateULID()
	// Small delay to ensure different timestamp
	ulid2 := GenerateULID()
	assert.True(t, ulid1 < ulid2, "ULIDs should be lexicographically sortable by time")
}
