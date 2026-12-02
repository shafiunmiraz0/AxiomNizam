package systemaudit

import (
	"encoding/json"
	"strings"
)

const redactedValue = "[REDACTED]"

// parseAndRedact decodes a JSON body and recursively masks sensitive fields.
// Non-JSON bodies are returned as a truncated string.
func parseAndRedact(data []byte) interface{} {
	if len(data) == 0 {
		return nil
	}

	var v interface{}
	if err := json.Unmarshal(data, &v); err != nil {
		return truncateString(string(data), 4096)
	}
	return redactValue(v, 0)
}

func redactValue(v interface{}, depth int) interface{} {
	if depth > 10 {
		return "[TRUNCATED]"
	}

	switch typed := v.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(typed))
		for key, value := range typed {
			if isSensitiveKey(key) {
				out[key] = redactedValue
				continue
			}
			out[key] = redactValue(value, depth+1)
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(typed))
		for i, value := range typed {
			out[i] = redactValue(value, depth+1)
		}
		return out
	case string:
		return truncateString(typed, 4096)
	default:
		return typed
	}
}

func isSensitiveKey(key string) bool {
	normalized := normalizeKey(key)
	if normalized == "" {
		return false
	}
	switch normalized {
	case "password", "passwd", "passphrase", "secret", "clientsecret",
		"token", "accesstoken", "refreshtoken", "idtoken", "mfatoken",
		"authorization", "apikey", "xapikey", "privatekey", "totp",
		"creditcard", "cardnumber", "cvv", "ssn", "socialsecuritynumber",
		"cookie", "setcookie":
		return true
	}
	for _, marker := range []string{
		"password", "passwd", "secret", "token", "apikey", "privatekey",
		"credential", "authorization", "totp", "cardnumber", "cvv", "ssn",
	} {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	return false
}

func normalizeKey(key string) string {
	key = strings.ToLower(strings.TrimSpace(key))
	key = strings.ReplaceAll(key, "_", "")
	key = strings.ReplaceAll(key, "-", "")
	key = strings.ReplaceAll(key, " ", "")
	return key
}

func truncateString(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "...(truncated)"
}
