package signature

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
)

func Sign(data []byte, key string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write(data)
	expectedMAC := mac.Sum(nil)

	return hex.EncodeToString(expectedMAC)
}
