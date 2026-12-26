package media

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
)

func mac(secret, data string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(data))
	return hex.EncodeToString(m.Sum(nil))
}

// PassHash is what gets stored for a link password.
func PassHash(secret, password string) string { return mac(secret, "pw|"+password) }

// PassKey is added to links after the correct password is entered.
func PassKey(secret string, id int, passHash string) string {
	return mac(secret, "key|"+strconv.Itoa(id)+"|"+passHash)[:16]
}
