package secrets

import (
	"strings"
	"unicode/utf16"
)

// EnvValues is getEnvSecrets: the values marked to be injected into agent
// shells, by name.
func EnvValues(vals []Value) map[string]string {
	out := map[string]string{}
	for _, v := range vals {
		if v.Env {
			out[v.Name] = v.Value
		}
	}
	return out
}

// RedactValues is redactSecretValues: each value of 6 or more UTF-16 units,
// in the table's order, replaced by [REDACTED:NAME].
func RedactValues(vals []Value, text string) string {
	if text == "" {
		return text
	}
	for _, v := range vals {
		if len(utf16.Encode([]rune(v.Value))) < 6 {
			continue
		}
		if strings.Contains(text, v.Value) {
			text = strings.ReplaceAll(text, v.Value, "[REDACTED:"+v.Name+"]")
		}
	}
	return text
}
