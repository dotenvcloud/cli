package env

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/dotenvcloud/cli/internal/formats"
)

// Parser implements ENV format parsing
type Parser struct {
	options *formats.Options
}

// NewParser creates a new ENV parser
func NewParser(opts *formats.Options) *Parser {
	if opts == nil {
		opts = formats.DefaultOptions()
	}
	return &Parser{options: opts}
}

// parseState tracks multiline parsing state.
type parseState struct {
	currentKey   string
	currentValue strings.Builder
	inMultiline  bool
	quote        string
}

// Parse parses ENV content from a reader
func (p *Parser) Parse(r io.Reader) (map[string]string, error) {
	result := make(map[string]string)
	scanner := bufio.NewScanner(r)
	lineNum := 0
	st := &parseState{}

	for scanner.Scan() {
		lineNum++
		line := scanner.Text()

		if st.inMultiline {
			if err := p.handleMultilineContinuation(line, lineNum, result, st); err != nil {
				return nil, err
			}
			continue
		}

		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if err := p.parseAssignment(line, lineNum, result, st); err != nil {
			return nil, err
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading input: %w", err)
	}

	if st.inMultiline {
		return nil, fmt.Errorf("unclosed quote for key '%s'", st.currentKey)
	}

	return result, nil
}

func (p *Parser) handleMultilineContinuation(line string, lineNum int, result map[string]string, st *parseState) error {
	if st.quote == "" {
		return nil
	}
	idx := closingQuote(line, st.quote)
	if idx < 0 {
		st.currentValue.WriteString(line)
		st.currentValue.WriteString("\n")
		return nil
	}
	st.currentValue.WriteString(line[:idx])
	result[st.currentKey] = p.processValue(st.currentValue.String(), st.quote)
	closingQuote := st.quote
	st.inMultiline = false
	st.quote = ""
	rest := strings.TrimSpace(line[idx+len(closingQuote):])
	if rest != "" && !strings.HasPrefix(rest, "#") {
		return fmt.Errorf("line %d: unexpected content after closing quote", lineNum)
	}
	return nil
}

func (p *Parser) parseAssignment(line string, lineNum int, result map[string]string, st *parseState) error {
	before, after, ok := strings.Cut(line, "=")
	if !ok {
		if p.options.StrictMode {
			return fmt.Errorf("line %d: missing '=' in assignment", lineNum)
		}
		return nil
	}

	key := strings.TrimSpace(before)
	key = strings.TrimPrefix(key, "export ")
	key = strings.TrimSpace(key)
	value := after

	if !isValidKey(key) {
		return fmt.Errorf("line %d: invalid key '%s'", lineNum, key)
	}
	if p.options.StrictMode {
		if _, exists := result[key]; exists {
			return fmt.Errorf("line %d: duplicate key '%s'", lineNum, key)
		}
	}

	value = strings.TrimLeft(value, " \t")
	if value != "" && (value[0] == '"' || value[0] == '\'') {
		p.handleQuotedValue(key, value, result, st)
		return nil
	}

	if idx := strings.Index(value, " #"); idx >= 0 {
		value = value[:idx]
	}
	if p.options.TrimSpace {
		value = strings.TrimRight(value, " \t")
	}
	result[key] = p.processValue(value, "")
	return nil
}

// closingQuote returns the index of the first quote in s that ends a value
// opened with quote, or -1. Inside double quotes a backslash escapes the next
// character; single quotes have no escapes.
func closingQuote(s, quote string) int {
	for i := 0; i < len(s); i++ {
		switch {
		case quote == `"` && s[i] == '\\':
			i++
		case s[i] == quote[0]:
			return i
		}
	}
	return -1
}

func (p *Parser) handleQuotedValue(key, value string, result map[string]string, st *parseState) {
	quote := string(value[0])
	value = value[1:]
	if idx := closingQuote(value, quote); idx >= 0 {
		result[key] = p.processValue(value[:idx], quote)
		return
	}
	st.currentKey = key
	st.currentValue.Reset()
	st.currentValue.WriteString(value)
	st.currentValue.WriteString("\n")
	st.inMultiline = true
	st.quote = quote
}

// ParseString parses ENV content from a string
func (p *Parser) ParseString(content string) (map[string]string, error) {
	return p.Parse(strings.NewReader(content))
}

// ParseFile parses ENV content from a file
func (p *Parser) ParseFile(filename string) (map[string]string, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	return p.Parse(file)
}

// processValue follows dotenv quoting: escape sequences are decoded only in
// double-quoted values, and single-quoted values are never interpolated.
func (p *Parser) processValue(value, quote string) string {
	if quote == `"` {
		value = processEscapes(value)
	}

	if p.options.ExpandVariables && quote != "'" {
		value = p.interpolateVariables(value)
	}

	return value
}

// processEscapes decodes \n, \r, \t, \\ and \" in one pass; any other
// backslash sequence is kept as written.
func processEscapes(value string) string {
	if !strings.Contains(value, `\`) {
		return value
	}

	var b strings.Builder
	b.Grow(len(value))
	for i := 0; i < len(value); i++ {
		if value[i] != '\\' || i == len(value)-1 {
			b.WriteByte(value[i])
			continue
		}
		i++
		switch value[i] {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case '\\', '"':
			b.WriteByte(value[i])
		default:
			b.WriteByte('\\')
			b.WriteByte(value[i])
		}
	}
	return b.String()
}

// interpolateVariables expands ${VAR} and $VAR references
func (p *Parser) interpolateVariables(value string) string {
	// Pattern for ${VAR} or ${VAR:-default}
	re := regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(:-([^}]*))?\}`)

	value = re.ReplaceAllStringFunc(value, func(match string) string {
		parts := re.FindStringSubmatch(match)
		varName := parts[1]
		defaultValue := parts[3]

		// Look up variable
		if val, ok := p.options.Variables[varName]; ok {
			return val
		}

		// Check environment
		if val := os.Getenv(varName); val != "" {
			return val
		}

		// Use default if provided
		if defaultValue != "" {
			return defaultValue
		}

		// Keep original if not found
		return match
	})

	// Also handle simple $VAR format
	re2 := regexp.MustCompile(`\$([A-Za-z_][A-Za-z0-9_]*)`)
	value = re2.ReplaceAllStringFunc(value, func(match string) string {
		varName := match[1:]

		if val, ok := p.options.Variables[varName]; ok {
			return val
		}

		if val := os.Getenv(varName); val != "" {
			return val
		}

		return match
	})

	return value
}

// isValidKey checks if a key is valid
func isValidKey(key string) bool {
	if key == "" {
		return false
	}

	// Must start with letter or underscore
	if !isLetter(rune(key[0])) && key[0] != '_' {
		return false
	}

	// Rest must be alphanumeric or underscore
	for _, r := range key {
		if !isLetter(r) && !isDigit(r) && r != '_' {
			return false
		}
	}

	return true
}

// Helper functions
func isLetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func isDigit(r rune) bool {
	return r >= '0' && r <= '9'
}

// ParseExtended parses with additional metadata
func (p *Parser) ParseExtended(r io.Reader) (*formats.ParseResult, error) {
	result := &formats.ParseResult{
		Data:     make(map[string]string),
		Comments: make(map[string]string),
		Order:    make([]string, 0),
		Metadata: make(map[string]any),
	}

	scanner := bufio.NewScanner(r)
	lineNum := 0
	lastComment := ""

	for scanner.Scan() {
		lineNum++
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)

		// Capture comments
		if strings.HasPrefix(trimmed, "#") {
			lastComment = strings.TrimSpace(trimmed[1:])
			continue
		}

		// Skip empty lines
		if trimmed == "" {
			lastComment = ""
			continue
		}

		// Parse assignment
		if before, after, ok := strings.Cut(line, "="); ok {
			key := strings.TrimSpace(before)
			value := strings.TrimSpace(after)

			result.Data[key] = p.processValue(value, `"`)
			result.Order = append(result.Order, key)

			if lastComment != "" && p.options.PreserveComments {
				result.Comments[key] = lastComment
			}

			lastComment = ""
		}
	}

	return result, scanner.Err()
}
