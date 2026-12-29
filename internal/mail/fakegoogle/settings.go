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
	scopeSecurity = scopePrefix + "admin.directory.user.security"
	scopeBasic    = scopePrefix + "gmail.settings.basic"
	scopeSharing  = scopePrefix + "gmail.settings.sharing"
	scopeReports  = scopePrefix + "admin.reports.usage.readonly"
)

// App is a third-party application with access to an account.
type App struct {
	ClientID string
	Name     string
	Scopes   []string
}

// Settings are the settings of one account; tests read and prepare them through Settings and
// EditSettings.
type Settings struct {
	Aliases []string
	// Forwarding maps the registered targets to whether they are confirmed.
	Forwarding  map[string]bool
	AutoEnabled bool
	AutoAddress string
	AutoAction  string
	Vacation    map[string]any
	TwoStep     bool
	Enforced    bool
	SignOuts    int
	Apps        []App
	// ReportDaysAgo is the age of the newest storage report; 0 means there is none.
	ReportDaysAgo int
	UsedMB        int64
	TotalMB       int64
}

// Settings returns the settings of the account with this address.
func (s *Server) Settings(email string) Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return *s.settingsOf(email)
}

// EditSettings changes them behind the service's back.
func (s *Server) EditSettings(email string, f func(*Settings)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(s.settingsOf(email))
}

func (s *Server) settingsOf(email string) *Settings {
	if s.settings[email] == nil {
		s.settings[email] = &Settings{Forwarding: map[string]bool{}, Vacation: map[string]any{}}
	}
	return s.settings[email]
}

func (s *Server) settingsRoutes() {
	s.mux.HandleFunc("GET /directory/users/{key}/aliases", admin(s.account(func(w http.ResponseWriter, _ *http.Request, u *User) {
		var out []map[string]string
		for _, a := range s.settingsOf(u.Email).Aliases {
			out = append(out, map[string]string{"alias": a, "primaryEmail": u.Email})
		}
		writeJSON(w, map[string]any{"aliases": out})
	}), scopeUser))
	s.mux.HandleFunc("POST /directory/users/{key}/signOut", admin(s.account(func(w http.ResponseWriter, _ *http.Request, u *User) {
		s.settingsOf(u.Email).SignOuts++
		w.WriteHeader(http.StatusNoContent)
	}), scopeSecurity))
	s.mux.HandleFunc("GET /directory/users/{key}/tokens", admin(s.account(func(w http.ResponseWriter, _ *http.Request, u *User) {
		var out []map[string]any
		for _, a := range s.settingsOf(u.Email).Apps {
			out = append(out, map[string]any{"clientId": a.ClientID, "displayText": a.Name, "scopes": a.Scopes})
		}
		writeJSON(w, map[string]any{"items": out})
	}), scopeSecurity))
	s.mux.HandleFunc("DELETE /directory/users/{key}/tokens/{client}", admin(s.account(func(w http.ResponseWriter, r *http.Request, u *User) {
		set := s.settingsOf(u.Email)
		i := slices.IndexFunc(set.Apps, func(a App) bool { return a.ClientID == r.PathValue("client") })
		if i < 0 {
			apiError(w, http.StatusNotFound, "notFound")
			return
		}
		set.Apps = slices.Delete(set.Apps, i, i+1)
		w.WriteHeader(http.StatusNoContent)
	}), scopeSecurity))
	s.mux.HandleFunc("GET /reports/usage/users/{key}/dates/{date}", admin(s.account(func(w http.ResponseWriter, r *http.Request, u *User) {
		set := s.settingsOf(u.Email)
		day, err := time.Parse(time.DateOnly, r.PathValue("date"))
		newest := time.Now().UTC().AddDate(0, 0, -set.ReportDaysAgo).Truncate(24 * time.Hour)
		if err != nil || set.ReportDaysAgo == 0 || day.After(newest) {
			apiError(w, http.StatusBadRequest, "invalid")
			return
		}
		param := func(name string, v int64) map[string]string {
			return map[string]string{"name": "accounts:" + name, "intValue": strconv.FormatInt(v, 10)}
		}
		writeJSON(w, map[string]any{"usageReports": []any{map[string]any{"parameters": []any{param("used_quota_in_mb", set.UsedMB), param("gmail_used_quota_in_mb", set.UsedMB/2), param("total_quota_in_mb", set.TotalMB)}}}})
	}), scopeReports))

	mine := func(h func(http.ResponseWriter, *http.Request, *Settings), scopes ...string) http.HandlerFunc {
		return s.owner(func(w http.ResponseWriter, r *http.Request, email string) {
			s.mu.Lock()
			defer s.mu.Unlock()
			h(w, r, s.settingsOf(email))
		}, scopes...)
	}
	auto := func(set *Settings) map[string]any {
		return map[string]any{"enabled": set.AutoEnabled, "emailAddress": set.AutoAddress, "disposition": set.AutoAction}
	}
	status := func(ok bool) string {
		if ok {
			return "accepted"
		}
		return "pending"
	}
	const base = "/gmail/users/me/settings/"
	s.mux.HandleFunc("GET "+base+"autoForwarding", mine(func(w http.ResponseWriter, _ *http.Request, set *Settings) { writeJSON(w, auto(set)) }, scopeBasic))
	s.mux.HandleFunc("PUT "+base+"autoForwarding", mine(func(w http.ResponseWriter, r *http.Request, set *Settings) {
		in := readJSON(r)
		on, _ := in["enabled"].(bool)
		if on {
			to, _ := in["emailAddress"].(string)
			if !set.Forwarding[to] {
				apiError(w, http.StatusBadRequest, "invalid")
				return
			}
			set.AutoAddress = to
			set.AutoAction, _ = in["disposition"].(string)
		}
		set.AutoEnabled = on
		writeJSON(w, auto(set))
	}, scopeSharing))
	s.mux.HandleFunc("GET "+base+"forwardingAddresses", mine(func(w http.ResponseWriter, _ *http.Request, set *Settings) {
		var out []map[string]string
		for email, ok := range set.Forwarding {
			out = append(out, map[string]string{"forwardingEmail": email, "verificationStatus": status(ok)})
		}
		slices.SortFunc(out, func(a, b map[string]string) int { return strings.Compare(a["forwardingEmail"], b["forwardingEmail"]) })
		writeJSON(w, map[string]any{"forwardingAddresses": out})
	}, scopeBasic))
	s.mux.HandleFunc("POST "+base+"forwardingAddresses", mine(func(w http.ResponseWriter, r *http.Request, set *Settings) {
		to, _ := readJSON(r)["forwardingEmail"].(string)
		if _, ok := set.Forwarding[to]; ok {
			apiError(w, http.StatusConflict, "alreadyExists")
			return
		}
		set.Forwarding[to] = false
		writeJSON(w, map[string]string{"forwardingEmail": to, "verificationStatus": "pending"})
	}, scopeSharing))
	s.mux.HandleFunc("GET "+base+"vacation", mine(func(w http.ResponseWriter, _ *http.Request, set *Settings) { writeJSON(w, set.Vacation) }, scopeBasic))
	s.mux.HandleFunc("PUT "+base+"vacation", mine(func(w http.ResponseWriter, r *http.Request, set *Settings) {
		set.Vacation = readJSON(r)
		writeJSON(w, set.Vacation)
	}, scopeBasic))
}

// account resolves the {key} of the path and holds the lock while h runs.
func (s *Server) account(h func(http.ResponseWriter, *http.Request, *User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		u := s.find(r.PathValue("key"))
		if u == nil {
			apiError(w, http.StatusNotFound, "notFound")
			return
		}
		h(w, r, u)
	}
}

// String keeps test failures readable.
func (a App) String() string { return fmt.Sprintf("%s(%s)", a.Name, a.ClientID) }
