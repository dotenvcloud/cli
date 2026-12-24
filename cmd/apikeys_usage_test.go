package cmd

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPrintAPIKeyUsageShowsOnlyTheExportForm(t *testing.T) {
	var out bytes.Buffer

	printAPIKeyUsage(&out, "tok_123")

	assert.Contains(t, out.String(), "export DOTENV_API_KEY=tok_123")
	assert.NotContains(t, out.String(), "--api-key")
}
