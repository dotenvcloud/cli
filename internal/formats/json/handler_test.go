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

func TestParseRefusesTrailingData(t *testing.T) {
	for _, content := range []string{`{"A":"x"} trailing`, `{"A":"x"}{"B":"y"}`} {
		if _, err := NewHandler(nil).ParseString(content); err == nil {
			t.Errorf("ParseString(%q) accepted trailing data", content)
		}
	}
	if _, err := NewHandler(nil).ParseString("{\"A\":\"x\"}\n"); err != nil {
		t.Errorf("trailing whitespace refused: %v", err)
	}
}

func TestParseKeepsNumberLiterals(t *testing.T) {
	got, err := NewHandler(nil).ParseString(`{"A":12345678901234567890,"B":1.0,"C":1e21,"D":-0.50}`)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"A": "12345678901234567890", "B": "1.0", "C": "1e21", "D": "-0.50"}, got)
}
