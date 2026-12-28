package auth

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
)

// A known browser is one where someone proved an account is theirs: they signed in, accepted an
// invite or reset the password there. Its cookie never signs anyone in. It only gives the
// owner's sign-ins their own limit, so strangers guessing at the account can't lock them out.
//
// The cookie is a random nonce and an HMAC over the nonce and the email it is for: nothing is
// stored, and it doesn't say whose it is.

const (
	browserNonceBytes = 16
	// browserKeyInfo separates this key from the other uses of ENCRYPTION_KEY.
	browserKeyInfo = "simdesk known browser v1"
)

// BrowserKey derives the key that signs known-browser cookies from ENCRYPTION_KEY.
func BrowserKey(encryptionKey []byte) ([]byte, error) {
	return hkdf.Key(sha256.New, encryptionKey, nil, browserKeyInfo, sha256.Size)
}

// newBrowserToken is a known-browser cookie's value for email (normalised).
func (s *Service) newBrowserToken(email string) string {
	nonce := make([]byte, browserNonceBytes)
	_, _ = rand.Read(nonce) // never fails (crypto/rand)
	return base64.RawURLEncoding.EncodeToString(append(nonce, s.browserMAC(nonce, email)...))
}

// browserLimitKey is the rate-limit key of a known browser for email, or "" when token wasn't
// issued for that email.
func (s *Service) browserLimitKey(email, token string) string {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(b) != browserNonceBytes+sha256.Size {
		return ""
	}
	nonce, mac := b[:browserNonceBytes], b[browserNonceBytes:]
	if !hmac.Equal(mac, s.browserMAC(nonce, email)) {
		return ""
	}
	return keyPrefixLoginBrowser + hex.EncodeToString(nonce)
}

func (s *Service) browserMAC(nonce []byte, email string) []byte {
	m := hmac.New(sha256.New, s.opts.BrowserKey)
	m.Write(nonce)
	m.Write([]byte(email))
	return m.Sum(nil)
}
