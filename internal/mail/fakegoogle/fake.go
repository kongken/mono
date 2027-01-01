// Package fakegoogle is a local stand-in for the Google APIs the mail service calls, for tests
// only: it keeps accounts in memory, checks the signed assertion, the subject and the scope of
// every call the way Google does, and records what it was asked. Nothing here talks to Google.
package fakegoogle

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/kongken/mono/internal/mail/google"
)

// AdminSubject is the administrator the fake Workspace accepts.
const AdminSubject = "workspace-admin@mail.example.test"

// User is one account of the fake Workspace.
type User struct {
	ID         string
	Email      string
	GivenName  string
	FamilyName string
	Password   string
	Suspended  bool
	Marker     string
}

// Request is one API call as it arrived (token requests are not recorded).
type Request struct {
	Method  string
	Path    string
	Query   url.Values
	Subject string
	Scope   string
}

// Server is the fake. Its exported methods are safe for concurrent use.
type Server struct {
	http *httptest.Server
	key  *rsa.PrivateKey
	acct google.ServiceAccount

	mu           sync.Mutex
	nextID       int
	users        map[string]*User // by ID
	tokens       map[string]grant
	denied       map[string]bool // scopes without delegation
	admins       map[string]bool // administrators of the customer
	requests     []Request
	tokenCalls   int
	fail         func(r Request) int // status to answer with instead, 0 for none
	dropResponse func(r Request) bool
	mux          *http.ServeMux

	mail        map[string][]Mail // by address, oldest first
	labels      map[string][]Label
	attachments map[string][]byte
	cut         bool
	settings    map[string]*Settings
	domains     map[string]*WorkspaceDomain
	foreign     map[string]bool
	dns         map[string]string
	groups      map[string]*Group
	now         func() time.Time
}

type grant struct {
	subject, scope string
	admin          bool
}

const clientEmail = "mail-service@project.example.test"

// New starts the fake; it stops with the test.
func New(t testing.TB) *Server {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]string{
		"type": "service_account", "client_email": clientEmail, "private_key_id": "k1",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
	})
	acct, err := google.ParseServiceAccount(raw)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{key: key, acct: acct, users: map[string]*User{}, tokens: map[string]grant{}, denied: map[string]bool{}, admins: map[string]bool{AdminSubject: true}, mux: http.NewServeMux(),
		mail: map[string][]Mail{}, labels: map[string][]Label{}, attachments: map[string][]byte{}, settings: map[string]*Settings{},
		domains: map[string]*WorkspaceDomain{"mail.example.test": {Verified: true, Primary: true}, "other.example.test": {Verified: true}},
		foreign: map[string]bool{}, dns: map[string]string{}, groups: map[string]*Group{}, now: time.Now}
	s.routes()
	s.gmailRoutes()
	s.settingsRoutes()
	s.domainRoutes()
	s.http = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.http.Close)
	return s
}

// ServiceAccount is a key the fake accepts.
func (s *Server) ServiceAccount() google.ServiceAccount { return s.acct }

// Endpoints point the adapter at the fake.
func (s *Server) Endpoints() google.Endpoints {
	return google.Endpoints{Token: s.http.URL + "/token", Directory: s.http.URL + "/directory", Gmail: s.http.URL + "/gmail", Reports: s.http.URL + "/reports", SiteVerification: s.http.URL + "/site"}
}

// Client builds the real adapter against the fake.
func (s *Server) Client(t testing.TB, auth google.Authorizer) *google.Client {
	t.Helper()
	c, err := google.New(s.acct, auth, google.WithEndpoints(s.Endpoints()))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// AddUser creates an account outside the service, as an administrator would.
func (s *Server) AddUser(u User) User {
	s.mu.Lock()
	defer s.mu.Unlock()
	return *s.addUser(u)
}

func (s *Server) addUser(u User) *User {
	s.nextID++
	u.ID = fmt.Sprintf("1%020d", s.nextID)
	s.users[u.ID] = &u
	return &u
}

// UserByEmail returns a copy of the account with this primary address.
func (s *Server) UserByEmail(email string) (User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u := s.find(email); u != nil && u.Email == email {
		return *u, true
	}
	return User{}, false
}

// Users returns copies of every account.
func (s *Server) Users() []User {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []User{}
	for _, u := range s.users {
		out = append(out, *u)
	}
	return out
}

// Edit changes an account behind the service's back.
func (s *Server) Edit(id string, f func(*User)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(s.users[id])
}

// Remove deletes an account behind the service's back.
func (s *Server) Remove(id string) { s.mu.Lock(); delete(s.users, id); s.mu.Unlock() }

// SignIn reports whether a mail client could sign in with this password: the account exists, is
// not suspended and has that password.
func (s *Server) SignIn(email, password string) bool {
	u, ok := s.UserByEmail(email)
	return ok && !u.Suspended && u.Password == password
}

// DenyScope removes a scope from the domain-wide delegation; AllowScope puts it back.
func (s *Server) DenyScope(scope string)  { s.mu.Lock(); s.denied[scope] = true; s.mu.Unlock() }
func (s *Server) AllowScope(scope string) { s.mu.Lock(); delete(s.denied, scope); s.mu.Unlock() }

// AddAdmin appoints another administrator.
func (s *Server) AddAdmin(subject string) { s.mu.Lock(); s.admins[subject] = true; s.mu.Unlock() }

// FailWith answers matching calls with a status instead of handling them (0 handles them); nil
// clears it.
func (s *Server) FailWith(f func(r Request) int) { s.mu.Lock(); s.fail = f; s.mu.Unlock() }

// DropResponse handles matching calls and then breaks the connection, so the caller cannot know
// that they took effect; nil clears it.
func (s *Server) DropResponse(f func(r Request) bool) {
	s.mu.Lock()
	s.dropResponse = f
	s.mu.Unlock()
}

// Requests returns the API calls so far, token requests excluded.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

// Count counts the calls of a method whose path starts with prefix.
func (s *Server) Count(method, prefix string) int {
	n := 0
	for _, r := range s.Requests() {
		if r.Method == method && strings.HasPrefix(r.Path, prefix) {
			n++
		}
	}
	return n
}

// Total counts everything that reached the fake, token requests included.
func (s *Server) Total() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests) + s.tokenCalls
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/token" {
		s.token(w, r)
		return
	}
	s.mu.Lock()
	g, ok := s.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	req := Request{Method: r.Method, Path: r.URL.Path, Query: r.URL.Query(), Subject: g.subject, Scope: g.scope}
	s.requests = append(s.requests, req)
	fail, drop := s.fail, s.dropResponse
	s.mu.Unlock()
	if !ok {
		apiError(w, http.StatusUnauthorized, "authError")
		return
	}
	if fail != nil {
		if code := fail(req); code != 0 {
			apiError(w, code, "backendError")
			return
		}
	}
	if drop != nil && drop(req) {
		s.mux.ServeHTTP(httptest.NewRecorder(), r.WithContext(withGrant(r.Context(), g)))
		panic(http.ErrAbortHandler)
	}
	s.mux.ServeHTTP(w, r.WithContext(withGrant(r.Context(), g)))
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.tokenCalls++
	s.mu.Unlock()
	refuse := func(code string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "error_description": "test"})
	}
	_ = r.ParseForm()
	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(r.PostForm.Get("assertion"), claims, func(*jwt.Token) (any, error) { return &s.key.PublicKey, nil },
		jwt.WithValidMethods([]string{"RS256"}), jwt.WithAudience(s.http.URL+"/token"), jwt.WithIssuer(clientEmail), jwt.WithExpirationRequired())
	if err != nil || r.PostForm.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
		refuse("invalid_client")
		return
	}
	subject, _ := claims["sub"].(string)
	scope, _ := claims["scope"].(string)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.denied[scope] || scope == "" || strings.Contains(scope, " ") {
		refuse("unauthorized_client")
		return
	}
	if !s.admins[subject] {
		if u := s.find(subject); u == nil || u.Email != subject || u.Suspended {
			refuse("invalid_grant")
			return
		}
	}
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	tok := hex.EncodeToString(buf)
	s.tokens[tok] = grant{subject, scope, s.admins[subject]}
	writeJSON(w, map[string]any{"access_token": tok, "expires_in": int((time.Hour).Seconds()), "token_type": "Bearer"})
}

func apiError(w http.ResponseWriter, code int, reason string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	// Google's messages do name accounts; the adapter must not repeat them.
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{
		"code": code, "message": "message naming someone@mail.example.test", "errors": []map[string]string{{"reason": reason}},
	}})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request) map[string]any {
	out := map[string]any{}
	b, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(b, &out)
	return out
}
