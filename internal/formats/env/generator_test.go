package env

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGeneratedOutputParsesBackToTheSameValues(t *testing.T) {
	data := map[string]string{
		"PLAIN":        "value",
		"BLANK":        "",
		"WORDS":        "two words",
		"PADDED":       "  padded  ",
		"QUOTES":       `say "hi" and 'bye'`,
		"BACKSLASH":    `C:\Program Files\tools\new`,
		"LINES":        "line1\nline2",
		"TABBED":       "a\tb",
		"HASH":         "abc#def",
		"DOLLAR":       "pa$$word$HOME",
		"EQUALS":       "a=b=c",
		"BOOL_LIKE":    "true",
		"NUMBER_LIKE":  "0123",
		"FLOAT_LIKE":   "1.50",
		"NULL_LIKE":    "null",
		"UNICODE":      "café ✓",
		"WIN_PATH":     `C:\path\to\file`,
		"LITERAL_BS_N": `a\nb`,
		"CR":           "a\rb",
		"SINGLE_ONLY":  "it's",
		"DOUBLE_ONLY":  `say "hi"`,
		"TRAILING_BS":  `ends\`,
	}

	out, err := NewGenerator(nil).GenerateString(data)
	require.NoError(t, err)

	parsed, err := NewParser(nil).ParseString(out)
	require.NoError(t, err)

	for key, want := range data {
		assert.Equal(t, want, parsed[key], "key %s", key)
	}
}
