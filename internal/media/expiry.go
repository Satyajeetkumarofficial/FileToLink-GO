package media

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

func expMAC(secret string, mediaID int64, exp string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(strconv.FormatInt(mediaID, 10) + "|" + exp))
	return hex.EncodeToString(m.Sum(nil))[:16]
}

// ExpiringHash returns a link hash that stops working at until.
func ExpiringHash(secret string, mediaID int64, until time.Time) string {
	exp := strconv.FormatInt(until.Unix(), 36)
	return exp + "." + expMAC(secret, mediaID, exp)
}

func validExpiring(secret string, mediaID int64, got string) bool {
	exp, mac, ok := strings.Cut(got, ".")
	if !ok || !hmac.Equal([]byte(expMAC(secret, mediaID, exp)), []byte(mac)) {
		return false
	}
	t, err := strconv.ParseInt(exp, 36, 64)
	return err == nil && time.Now().Unix() < t
}
