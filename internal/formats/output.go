package formats

import (
	"fmt"
	"sort"
	"strings"
)

var (
	shellEscaper      = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`")
	dockerfileEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`)
)

// GenerateShell renders the secrets as sorted `export KEY="value"` lines.
func GenerateShell(data map[string]string) string {
	lines := make([]string, 0, len(data))
	for _, k := range sortedKeys(data) {
		lines = append(lines, `export `+k+`="`+shellEscaper.Replace(data[k])+`"`)
	}
	return strings.Join(lines, "\n") + "\n"
}

// GenerateDockerfile renders the secrets as sorted `ENV KEY="value"` lines. A
// value with a line break is refused: an ENV instruction cannot hold one.
func GenerateDockerfile(data map[string]string) (string, error) {
	lines := make([]string, 0, len(data))
	for _, k := range sortedKeys(data) {
		if strings.ContainsAny(data[k], "\r\n") {
			return "", fmt.Errorf("secret %s contains a line break, which a Dockerfile ENV instruction cannot hold", k)
		}
		lines = append(lines, `ENV `+k+`="`+dockerfileEscaper.Replace(data[k])+`"`)
	}
	return strings.Join(lines, "\n") + "\n", nil
}

func sortedKeys(data map[string]string) []string {
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
