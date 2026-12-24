package cmd

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	dotenv "github.com/dotenvcloud/sdk-go"
)

func TestValidationErrorListsEachFieldInOrder(t *testing.T) {
	var sdkErr error = &dotenv.ErrValidation{Errors: map[string]string{
		"slug": "The slug has already been taken.",
		"name": "The name field is required.",
	}}
	err := fmt.Errorf("create project: %w", sdkErr)

	assert.EqualError(t, HandleAPIError(err),
		"validation failed: name: The name field is required.; slug: The slug has already been taken.")
}
