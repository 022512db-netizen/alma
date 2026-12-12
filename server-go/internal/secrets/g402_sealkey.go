package secrets

import "encoding/base64"

// SealKey is provider-key-routes.ts sealKey: value sealed with key
// ("enc:", checked to open to the same value), else "plain:" + base64 (no
// key, or the seal failed).
func SealKey(key []byte, value string) string {
	if s, err := sealValue(key, value); err == nil {
		return s
	}
	return plainPrefix + base64.StdEncoding.EncodeToString([]byte(value))
}
