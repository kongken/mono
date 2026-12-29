package fakegoogle

import (
	"context"
	"net/http"
	"slices"
)

type grantKey struct{}

func withGrant(ctx context.Context, g grant) context.Context {
	return context.WithValue(ctx, grantKey{}, g)
}

const (
	scopePrefix = "https://www.googleapis.com/auth/"
	scopeUser   = scopePrefix + "admin.directory.user"
)

// admin wraps a handler that needs the administrator subject and one of the scopes.
func admin(h http.HandlerFunc, scopes ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		g, _ := r.Context().Value(grantKey{}).(grant)
		for _, s := range scopes {
			if g.scope == s && g.subject == AdminSubject {
				h(w, r)
				return
			}
		}
		apiError(w, http.StatusForbidden, "insufficientPermissions")
	}
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /directory/users/{key}", admin(s.getUser, scopeUser))
	s.mux.HandleFunc("POST /directory/users", admin(s.insertUser, scopeUser))
	s.mux.HandleFunc("PUT /directory/users/{key}", admin(s.updateUser, scopeUser))
	s.mux.HandleFunc("DELETE /directory/users/{key}", admin(s.deleteUser, scopeUser))
}

// find looks an account up by ID or address; the caller holds the lock.
func (s *Server) find(key string) *User {
	if u := s.users[key]; u != nil {
		return u
	}
	for _, u := range s.users {
		if u.Email == key || (s.settings[u.Email] != nil && slices.Contains(s.settings[u.Email].Aliases, key)) {
			return u
		}
	}
	return nil
}

func userJSON(u *User) map[string]any {
	out := map[string]any{"id": u.ID, "primaryEmail": u.Email, "suspended": u.Suspended}
	if u.Marker != "" {
		out["externalIds"] = []map[string]string{{"value": u.Marker, "type": "custom", "customType": "ozmail"}}
	}
	return out
}

func (s *Server) getUser(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.find(r.PathValue("key"))
	if u == nil {
		apiError(w, http.StatusNotFound, "notFound")
		return
	}
	out := userJSON(u)
	set := s.settingsOf(u.Email)
	out["isEnrolledIn2Sv"], out["isEnforcedIn2Sv"] = set.TwoStep, set.Enforced
	writeJSON(w, out)
}

func (s *Server) insertUser(w http.ResponseWriter, r *http.Request) {
	in := readJSON(r)
	email, _ := in["primaryEmail"].(string)
	password, _ := in["password"].(string)
	name, _ := in["name"].(map[string]any)
	given, _ := name["givenName"].(string)
	family, _ := name["familyName"].(string)
	if email == "" || len(password) < 8 || given == "" || family == "" {
		apiError(w, http.StatusBadRequest, "invalid")
		return
	}
	marker := ""
	if ids, _ := in["externalIds"].([]any); len(ids) == 1 {
		if id, _ := ids[0].(map[string]any); id["type"] == "custom" && id["customType"] == "ozmail" {
			marker, _ = id["value"].(string)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.domains[domainOf(email)]; d == nil || !d.Verified {
		apiError(w, http.StatusBadRequest, "invalid")
		return
	}
	if s.addressTaken(email) {
		apiError(w, http.StatusConflict, "duplicate")
		return
	}
	writeJSON(w, userJSON(s.addUser(User{Email: email, Password: password, GivenName: given, FamilyName: family, Marker: marker})))
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	in := readJSON(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.find(r.PathValue("key"))
	if u == nil {
		apiError(w, http.StatusNotFound, "notFound")
		return
	}
	if p, ok := in["password"].(string); ok {
		if len(p) < 8 || p == "password" {
			apiError(w, http.StatusBadRequest, "invalid")
			return
		}
		u.Password = p
	}
	if v, ok := in["suspended"].(bool); ok {
		u.Suspended = v
	}
	if name, ok := in["name"].(map[string]any); ok {
		u.GivenName, _ = name["givenName"].(string)
		u.FamilyName, _ = name["familyName"].(string)
	}
	writeJSON(w, userJSON(u))
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.find(r.PathValue("key"))
	if u == nil {
		apiError(w, http.StatusNotFound, "notFound")
		return
	}
	delete(s.users, u.ID)
	w.WriteHeader(http.StatusNoContent)
}
