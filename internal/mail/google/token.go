package google

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/kongken/mono/internal/mail/provider"
)

// ServiceAccount is a parsed Google service account key.
type ServiceAccount struct {
	Email string
	KeyID string
	key   *rsa.PrivateKey
}

// ParseServiceAccount reads the JSON key file format. The token_uri in the file is ignored: the
// token endpoint is fixed.
func ParseServiceAccount(raw []byte) (ServiceAccount, error) {
	var f struct {
		Type       string `json:"type"`
		Email      string `json:"client_email"`
		KeyID      string `json:"private_key_id"`
		PrivateKey string `json:"private_key"`
	}
	// The errors never repeat the input: it is a credential.
	if err := json.Unmarshal(raw, &f); err != nil {
		return ServiceAccount{}, errors.New("service account key is not JSON")
	}
	if f.Type != "service_account" || f.Email == "" || f.PrivateKey == "" {
		return ServiceAccount{}, errors.New("service account key needs type service_account, client_email and private_key")
	}
	block, _ := pem.Decode([]byte(f.PrivateKey))
	if block == nil {
		return ServiceAccount{}, errors.New("service account private_key is not PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return ServiceAccount{}, errors.New("service account private_key is not a PKCS#8 key")
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return ServiceAccount{}, errors.New("service account private_key is not an RSA key")
	}
	return ServiceAccount{Email: f.Email, KeyID: f.KeyID, key: key}, nil
}

const (
	assertionTTL = 10 * time.Minute
	// tokenMargin retires a token before Google does.
	tokenMargin = 2 * time.Minute
	// maxTokens bounds the cache; it is emptied when full.
	maxTokens = 2000
)

type tokenKey struct{ subject, scope string }

type cachedToken struct {
	value   string
	expires time.Time
}

// tokenSource exchanges signed assertions for access tokens, one per subject and scope, so a scope
// the administrator has not delegated only breaks the calls that need it.
type tokenSource struct {
	account  ServiceAccount
	endpoint string
	http     *http.Client
	now      func() time.Time

	mu    sync.Mutex
	cache map[tokenKey]cachedToken
}

func newTokenSource(a ServiceAccount, endpoint string, hc *http.Client) *tokenSource {
	return &tokenSource{account: a, endpoint: endpoint, http: hc, now: time.Now, cache: map[tokenKey]cachedToken{}}
}

func (s *tokenSource) forget(subject, scope string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cache, tokenKey{subject, scope})
}

func (s *tokenSource) token(ctx context.Context, subject, scope string) (string, error) {
	k := tokenKey{subject, scope}
	now := s.now()
	s.mu.Lock()
	if t, ok := s.cache[k]; ok && t.expires.After(now) {
		s.mu.Unlock()
		return t.value, nil
	}
	s.mu.Unlock()

	assertion := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": s.account.Email, "sub": subject, "scope": scope, "aud": s.endpoint,
		"iat": now.Unix(), "exp": now.Add(assertionTTL).Unix(),
	})
	assertion.Header["kid"] = s.account.KeyID
	signed, err := assertion.SignedString(s.account.key)
	if err != nil {
		return "", &Error{Reason: "sign_assertion", kind: provider.ErrUnauthorized}
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {signed}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", &Error{Reason: "bad_request_url", kind: provider.ErrInvalid}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := s.http.Do(req)
	if err != nil {
		return "", transportError(ctx, "", err)
	}
	defer res.Body.Close()
	var body struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
		Error       string `json:"error"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&body)
	if res.StatusCode != http.StatusOK {
		e := &Error{Status: res.StatusCode, Reason: cleanReason(body.Error), kind: provider.ErrTemporary}
		switch body.Error {
		case "unauthorized_client", "access_denied", "invalid_scope", "invalid_client":
			// The delegation does not cover this scope (or this client at all).
			e.kind = provider.ErrUnauthorized
		case "invalid_grant":
			// The subject does not exist yet or is suspended.
			e.kind = provider.ErrNotReady
		}
		return "", e
	}
	if decodeErr != nil || body.AccessToken == "" {
		return "", &Error{Status: res.StatusCode, Reason: "unreadable_response", kind: provider.ErrTemporary}
	}
	life := max(time.Duration(body.ExpiresIn)*time.Second-tokenMargin, 0)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cache) >= maxTokens {
		clear(s.cache)
	}
	s.cache[k] = cachedToken{value: body.AccessToken, expires: now.Add(life)}
	return body.AccessToken, nil
}
