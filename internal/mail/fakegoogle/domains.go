package fakegoogle

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	scopeDomain = scopePrefix + "admin.directory.domain"
	scopeGroup  = scopePrefix + "admin.directory.group"
	scopeSite   = scopePrefix + "siteverification"
)

// WorkspaceDomain is a domain of the fake customer.
type WorkspaceDomain struct {
	Verified bool
	Primary  bool
	Created  time.Time
}

// Group is a mail group of the fake.
type Group struct {
	ID      string
	Email   string
	Name    string
	Members []Member
}

// Member is a member of a group.
type Member struct{ ID, Email string }

// domainOf returns the part of an address after the @.
func domainOf(email string) string { return email[strings.LastIndexByte(email, '@')+1:] }

// VerificationToken is the TXT value the fake asks for.
func VerificationToken(name string) string { return "google-site-verification=" + b64([]byte(name)) }

// SetDNS publishes the TXT record of a domain.
func (s *Server) SetDNS(name, value string) { s.mu.Lock(); s.dns[name] = value; s.mu.Unlock() }

// SetClock makes the fake date new domains with now.
func (s *Server) SetClock(now func() time.Time) { s.mu.Lock(); s.now = now; s.mu.Unlock() }

// AddDomain puts a domain into the customer outside the service.
func (s *Server) AddDomain(name string, d WorkspaceDomain) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.domains[name] = &d
}

// ForeignDomain says that another Workspace customer already has the domain.
func (s *Server) ForeignDomain(name string) { s.mu.Lock(); s.foreign[name] = true; s.mu.Unlock() }

// Domain returns a domain of the customer.
func (s *Server) Domain(name string) (WorkspaceDomain, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.domains[name]; d != nil {
		return *d, true
	}
	return WorkspaceDomain{}, false
}

// AddGroup creates a group outside the service.
func (s *Server) AddGroup(g Group) Group {
	s.mu.Lock()
	defer s.mu.Unlock()
	return *s.addGroup(g)
}

func (s *Server) addGroup(g Group) *Group {
	s.nextID++
	g.ID = fmt.Sprintf("0%012dg", s.nextID)
	s.groups[g.ID] = &g
	return &g
}

// Groups returns the groups on a domain.
func (s *Server) Groups(domain string) []Group {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Group
	for _, g := range s.groups {
		if domainOf(g.Email) == domain {
			c := *g
			c.Members = slices.Clone(g.Members)
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b Group) int { return strings.Compare(a.Email, b.Email) })
	return out
}

// addressTaken reports whether an account, an alias or a group has the address.
func (s *Server) addressTaken(email string) bool {
	return s.find(email) != nil || s.findGroup(email) != nil
}

func (s *Server) findGroup(key string) *Group {
	if g := s.groups[key]; g != nil {
		return g
	}
	for _, g := range s.groups {
		if g.Email == key {
			return g
		}
	}
	return nil
}

func (s *Server) domainRoutes() {
	locked := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { s.mu.Lock(); defer s.mu.Unlock(); h(w, r) }
	}
	const base = "/directory/customer/my_customer/domains"
	render := func(name string, d *WorkspaceDomain) map[string]any {
		return map[string]any{"domainName": name, "verified": d.Verified, "isPrimary": d.Primary, "creationTime": strconv.FormatInt(d.Created.UnixMilli(), 10)}
	}
	s.mux.HandleFunc("GET "+base+"/{name}", admin(locked(func(w http.ResponseWriter, r *http.Request) {
		d := s.domains[r.PathValue("name")]
		if d == nil {
			apiError(w, http.StatusNotFound, "notFound")
			return
		}
		writeJSON(w, render(r.PathValue("name"), d))
	}), scopeDomain))
	s.mux.HandleFunc("POST "+base, admin(locked(func(w http.ResponseWriter, r *http.Request) {
		name, _ := readJSON(r)["domainName"].(string)
		if s.domains[name] != nil || s.foreign[name] {
			apiError(w, http.StatusConflict, "duplicate")
			return
		}
		s.domains[name] = &WorkspaceDomain{Created: s.now()}
		writeJSON(w, render(name, s.domains[name]))
	}), scopeDomain))
	s.mux.HandleFunc("DELETE "+base+"/{name}", admin(locked(func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		d := s.domains[name]
		if d == nil {
			apiError(w, http.StatusNotFound, "notFound")
			return
		}
		inUse := d.Primary
		for _, u := range s.users {
			inUse = inUse || domainOf(u.Email) == name
		}
		for _, g := range s.groups {
			inUse = inUse || domainOf(g.Email) == name
		}
		if inUse {
			apiError(w, http.StatusPreconditionFailed, "conditionNotMet")
			return
		}
		delete(s.domains, name)
		w.WriteHeader(http.StatusNoContent)
	}), scopeDomain))

	identifier := func(r *http.Request) string {
		site, _ := readJSON(r)["site"].(map[string]any)
		id, _ := site["identifier"].(string)
		return id
	}
	s.mux.HandleFunc("POST /site/token", admin(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"method": "DNS_TXT", "token": VerificationToken(identifier(r))})
	}, scopeSite))
	s.mux.HandleFunc("POST /site/webResource", admin(locked(func(w http.ResponseWriter, r *http.Request) {
		name := identifier(r)
		if r.URL.Query().Get("verificationMethod") != "DNS_TXT" || s.dns[name] != VerificationToken(name) {
			apiError(w, http.StatusBadRequest, "badRequest")
			return
		}
		if d := s.domains[name]; d != nil {
			d.Verified = true
		}
		writeJSON(w, map[string]string{"id": name})
	}), scopeSite))

	s.mux.HandleFunc("POST /directory/users/{key}/aliases", admin(s.account(func(w http.ResponseWriter, r *http.Request, u *User) {
		alias, _ := readJSON(r)["alias"].(string)
		if s.addressTaken(alias) {
			apiError(w, http.StatusConflict, "duplicate")
			return
		}
		set := s.settingsOf(u.Email)
		set.Aliases = append(set.Aliases, alias)
		writeJSON(w, map[string]string{"alias": alias})
	}), scopeUser))
	s.mux.HandleFunc("DELETE /directory/users/{key}/aliases/{alias}", admin(s.account(func(w http.ResponseWriter, r *http.Request, u *User) {
		set := s.settingsOf(u.Email)
		i := slices.Index(set.Aliases, r.PathValue("alias"))
		if i < 0 {
			apiError(w, http.StatusNotFound, "notFound")
			return
		}
		set.Aliases = slices.Delete(set.Aliases, i, i+1)
		w.WriteHeader(http.StatusNoContent)
	}), scopeUser))

	group := func(g *Group) map[string]string {
		return map[string]string{"id": g.ID, "email": g.Email, "name": g.Name, "directMembersCount": strconv.Itoa(len(g.Members))}
	}
	one := func(h func(w http.ResponseWriter, r *http.Request, g *Group)) http.HandlerFunc {
		return admin(locked(func(w http.ResponseWriter, r *http.Request) {
			g := s.findGroup(r.PathValue("key"))
			if g == nil {
				apiError(w, http.StatusNotFound, "notFound")
				return
			}
			h(w, r, g)
		}), scopeGroup)
	}
	s.mux.HandleFunc("GET /directory/groups", admin(locked(func(w http.ResponseWriter, r *http.Request) {
		var out []map[string]string
		for _, g := range s.groups {
			if domainOf(g.Email) == r.URL.Query().Get("domain") {
				out = append(out, group(g))
			}
		}
		slices.SortFunc(out, func(a, b map[string]string) int { return strings.Compare(a["email"], b["email"]) })
		writeJSON(w, map[string]any{"groups": out})
	}), scopeGroup))
	s.mux.HandleFunc("POST /directory/groups", admin(locked(func(w http.ResponseWriter, r *http.Request) {
		in := readJSON(r)
		email, _ := in["email"].(string)
		name, _ := in["name"].(string)
		if s.addressTaken(email) {
			apiError(w, http.StatusConflict, "duplicate")
			return
		}
		writeJSON(w, group(s.addGroup(Group{Email: email, Name: name})))
	}), scopeGroup))
	s.mux.HandleFunc("GET /directory/groups/{key}", one(func(w http.ResponseWriter, _ *http.Request, g *Group) { writeJSON(w, group(g)) }))
	s.mux.HandleFunc("DELETE /directory/groups/{key}", one(func(w http.ResponseWriter, _ *http.Request, g *Group) {
		delete(s.groups, g.ID)
		w.WriteHeader(http.StatusNoContent)
	}))
	s.mux.HandleFunc("GET /directory/groups/{key}/members", one(func(w http.ResponseWriter, _ *http.Request, g *Group) {
		var out []map[string]string
		for _, m := range g.Members {
			out = append(out, map[string]string{"id": m.ID, "email": m.Email, "role": "MEMBER"})
		}
		writeJSON(w, map[string]any{"members": out})
	}))
	s.mux.HandleFunc("POST /directory/groups/{key}/members", one(func(w http.ResponseWriter, r *http.Request, g *Group) {
		email, _ := readJSON(r)["email"].(string)
		if slices.ContainsFunc(g.Members, func(m Member) bool { return strings.EqualFold(m.Email, email) }) {
			apiError(w, http.StatusConflict, "duplicate")
			return
		}
		s.nextID++
		m := Member{ID: fmt.Sprintf("2%012d", s.nextID), Email: email}
		g.Members = append(g.Members, m)
		writeJSON(w, map[string]string{"id": m.ID, "email": m.Email, "role": "MEMBER"})
	}))
	s.mux.HandleFunc("DELETE /directory/groups/{key}/members/{member}", one(func(w http.ResponseWriter, r *http.Request, g *Group) {
		i := slices.IndexFunc(g.Members, func(m Member) bool { return m.ID == r.PathValue("member") })
		if i < 0 {
			apiError(w, http.StatusNotFound, "notFound")
			return
		}
		g.Members = slices.Delete(g.Members, i, i+1)
		w.WriteHeader(http.StatusNoContent)
	}))
}
