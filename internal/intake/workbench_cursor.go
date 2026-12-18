package intake

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"

	"team-workbench-bot/internal/workbenchapi"
)

// A scoped, authenticated wrapper is returned to the chat; the provider only
// sees its original cursor. Live local and upstream permissions are still required.
type scopedCursors struct{ key []byte }

func pageScope(s workbenchapi.Subject, op workbenchapi.Operation, p ProjectBinding) [7]string {
	return [7]string{s.Tenant, s.AppID, s.OpenID, string(op), p.ID, p.RemoteID, p.RouteTag}
}

func (c scopedCursors) tag(scope [7]string, raw string) []byte {
	h := hmac.New(sha256.New, c.key)
	h.Write([]byte("human-harness/workbench-page/v1\x00"))
	// Fixed-size, length-delimited via JSON: subject and other fields cannot
	// be confused even if they contain separators.
	buf, _ := json.Marshal(scope)
	h.Write(buf)
	h.Write([]byte{0})
	h.Write([]byte(raw))
	return h.Sum(nil)
}

func (c scopedCursors) seal(scope [7]string, raw string) string {
	enc := base64.RawURLEncoding
	return enc.EncodeToString([]byte(raw)) + "." + enc.EncodeToString(c.tag(scope, raw))
}

func (c scopedCursors) open(scope [7]string, token string) (string, bool) {
	if len(token) > base64.RawURLEncoding.EncodedLen(128)+1+base64.RawURLEncoding.EncodedLen(sha256.Size) {
		return "", false
	} // 128 raw bytes + separator + 32-byte MAC in base64url.
	left, right, ok := strings.Cut(token, ".")
	if !ok {
		return "", false
	}
	enc := base64.RawURLEncoding.Strict()
	raw, err := enc.DecodeString(left)
	if err != nil || len(raw) == 0 || !workbenchapi.ValidCursor(string(raw)) {
		return "", false
	}
	mac, err := enc.DecodeString(right)
	if err != nil || !hmac.Equal(mac, c.tag(scope, string(raw))) {
		return "", false
	}
	return string(raw), true
}
