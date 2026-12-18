package seoplatform

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// NonceStore remembers nonces. Seen must record the key and report whether it was already there, atomically.
// Behind several app instances use a shared store (for example Redis SET NX PX).
type NonceStore interface {
	Seen(key string, ttl time.Duration) (bool, error)
}

// MemoryNonceStore is enough for a single process.
type MemoryNonceStore struct {
	mu sync.Mutex
	m  map[string]time.Time
}

func NewMemoryNonceStore() *MemoryNonceStore { return &MemoryNonceStore{m: map[string]time.Time{}} }

func (s *MemoryNonceStore) Seen(key string, ttl time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if len(s.m) > 10_000 {
		for k, exp := range s.m {
			if exp.Before(now) {
				delete(s.m, k)
			}
		}
	}
	if exp, ok := s.m[key]; ok && exp.After(now) {
		return true, nil
	}
	s.m[key] = now.Add(ttl)
	return false, nil
}

var nonceRe = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

type verified struct {
	capability  string
	idempotency string
}

// canonical is the signed message: the same lines, in the same order, as the reference signer.
func canonical(method, pathAndQuery, siteID, keyID string, ts int64, nonce, idem, capability string, body []byte) []byte {
	sum := sha256.Sum256(body)
	return []byte(strings.Join([]string{"seo-platform-v1", strings.ToUpper(method), pathAndQuery, siteID, keyID, strconv.FormatInt(ts, 10), nonce, idem, capability, hex.EncodeToString(sum[:])}, "\n"))
}

func parsePublicKey(b64 string) (ed25519.PublicKey, error) {
	der, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(b64, "="))
	if err != nil {
		return nil, err
	}
	k, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, err
	}
	pk, ok := k.(ed25519.PublicKey)
	if !ok {
		return nil, errNotEd25519
	}
	return pk, nil
}

type sdkError string

func (e sdkError) Error() string { return string(e) }

const errNotEd25519 = sdkError("platform key is not Ed25519")

// verifyRequest checks, in order: header shape, site/key, clock, signature, then the nonce
// (so a forged request can never burn a real nonce). It returns "" or the failure code.
func verifyRequest(h http.Header, method, pathAndQuery string, body []byte, reg *Registration, pub ed25519.PublicKey, nonces NonceStore, now time.Time) (verified, string) {
	ts, err := strconv.ParseInt(h.Get(hTimestamp), 10, 64)
	capability, nonce, sig, idem := h.Get(hCapability), h.Get(hNonce), h.Get(hSignature), h.Get(hIdempotency)
	if err != nil || !nonceRe.MatchString(nonce) || sig == "" || (capability != "" && !isCapability(capability)) || len(idem) > 128 {
		return verified{}, "bad_signature"
	}
	if h.Get(hSite) != reg.SiteID || h.Get(hKey) != reg.KeyID {
		return verified{}, "unknown_site"
	}
	if d := now.Unix() - ts; d > int64(MaxSkew/time.Second) || d < -int64(MaxSkew/time.Second) {
		return verified{}, "stale"
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(sig, "="))
	if err != nil || !ed25519.Verify(pub, canonical(method, pathAndQuery, reg.SiteID, reg.KeyID, ts, nonce, idem, capability, body), raw) {
		return verified{}, "bad_signature"
	}
	seen, err := nonces.Seen(reg.SiteID+":"+nonce, NonceTTL)
	if err != nil || seen {
		return verified{}, "replay"
	}
	return verified{capability: capability, idempotency: idem}, ""
}
