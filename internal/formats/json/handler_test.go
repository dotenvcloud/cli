package json

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGeneratedOutputParsesBackToTheSameValues(t *testing.T) {
	data := map[string]string{
		"PLAIN":       "value",
		"EMPTY":       "",
		"SPACES":      "two words",
		"PADDED":      "  padded  ",
		"QUOTES":      `say "hi" and 'bye'`,
		"BACKSLASH":   `C:\path\to\file`,
		"MULTILINE":   "line1\nline2",
		"TAB":         "a\tb",
		"HASH":        "abc#def",
		"DOLLAR":      "pa$$word$HOME",
		"EQUALS":      "a=b=c",
		"BOOL_LIKE":   "true",
		"NUMBER_LIKE": "0123",
		"FLOAT_LIKE":  "1.50",
		"NULL_LIKE":   "null",
		"UNICODE":     "café ✓",
	}

	out, err := NewHandler(nil).GenerateString(data)
	require.NoError(t, err)

	parsed, err := NewHandler(nil).ParseString(out)
	require.NoError(t, err)

	for key, want := range data {
		assert.Equal(t, want, parsed[key], "key %s", key)
	}
}
