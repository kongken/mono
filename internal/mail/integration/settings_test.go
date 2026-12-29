package integration

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/mail/core"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/fakegoogle"
	"github.com/kongken/mono/internal/mail/provider"
)

const box = "settings@" + mainDomain

// settings is every self-service function with valid arguments.
func (w *world) settings(user, id string) map[string]func() error {
	ctx := w.ctx()
	return map[string]func() error{
		"name":           func() error { _, err := w.core.UpdateName(ctx, user, id, "三", "张"); return err },
		"aliases":        func() error { _, err := w.core.Aliases(ctx, user, id); return err },
		"profile":        func() error { _, err := w.core.Profile(ctx, user, id); return err },
		"forwarding":     func() error { _, err := w.core.Forwarding(ctx, user, id); return err },
		"forwarding off": func() error { _, err := w.core.SetForwarding(ctx, user, id, provider.Forwarding{}); return err },
		"forwarding on": func() error {
			_, err := w.core.SetForwarding(ctx, user, id, provider.Forwarding{Enabled: true, Address: "me@example.com", Disposition: provider.DispositionKeep})
			return err
		},
		"vacation": func() error { _, err := w.core.Vacation(ctx, user, id); return err },
		"set vacation": func() error {
			_, err := w.core.SetVacation(ctx, user, id, provider.Vacation{Enabled: true, Subject: "away"})
			return err
		},
		"sign out": func() error { return w.core.SignOut(ctx, user, id) },
		"apps":     func() error { _, err := w.core.AppTokens(ctx, user, id); return err },
		"revoke":   func() error { return w.core.RevokeAppToken(ctx, user, id, "client-1") },
		"storage":  func() error { _, err := w.core.Storage(ctx, user, id); return err },
	}
}

func TestSettingsNeedAnActiveMailboxOfOnesOwn(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.provisioned(user, "settings", 10*day)
	w.fake.EditSettings(box, func(s *fakegoogle.Settings) { s.ReportDaysAgo = 3 })
	for name, do := range w.settings(user, id) {
		if err := do(); err != nil {
			t.Errorf("the owner's %s: %v", name, err)
		}
	}
	before := w.fake.Total()
	for _, do := range w.settings(uuid.NewString(), id) {
		w.refused(do(), "not_found")
	}
	w.must(w.core.Suspend(w.ctx(), w.admin, id, w.get(id).Revision))
	for _, do := range w.settings(user, id) {
		w.refused(do(), "mailbox_not_active")
	}
	if w.fake.Total() != before {
		t.Fatal("a refused call reached Google")
	}
}

func TestNameAliasesAndSecurity(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.provisioned(user, "settings", 10*day)
	m, err := w.core.UpdateName(w.ctx(), user, id, " 三 ", "张")
	w.must(err)
	if u := w.account(box); u.GivenName != "三" || u.FamilyName != "张" || m.GivenName != "三" || m.FamilyName != "张" {
		t.Fatalf("name: %+v, %+v", u, m)
	}
	for _, bad := range []string{"", " ", strings.Repeat("字", 61), "a\nb", "<b>"} {
		_, err = w.core.UpdateName(w.ctx(), user, id, bad, "张")
		w.refused(err, "invalid_name")
	}
	w.fake.EditSettings(box, func(s *fakegoogle.Settings) {
		s.Aliases, s.TwoStep = []string{"Alias@" + mainDomain}, true
		s.Apps = []fakegoogle.App{{ClientID: "client-1.apps", Name: "日历同步", Scopes: []string{"calendar"}}, {ClientID: "client-2", Name: "other"}}
	})
	aliases, err := w.core.Aliases(w.ctx(), user, id)
	if err != nil || len(aliases) != 1 || aliases[0] != "alias@"+mainDomain {
		t.Fatalf("aliases %v %v", aliases, err)
	}
	p, err := w.core.Profile(w.ctx(), user, id)
	if err != nil || !p.TwoStepEnrolled || p.TwoStepEnforced {
		t.Fatalf("profile %+v %v", p, err)
	}
	apps, err := w.core.AppTokens(w.ctx(), user, id)
	if err != nil || len(apps) != 2 || apps[0].Name != "日历同步" {
		t.Fatalf("apps %+v %v", apps, err)
	}
	w.must(w.core.RevokeAppToken(w.ctx(), user, id, "client-1.apps"))
	w.must(w.core.RevokeAppToken(w.ctx(), user, id, "client-1.apps")) // revoked already
	for _, clientID := range []string{"../signOut", "..", "."} {
		before := w.fake.Total()
		w.refused(w.core.RevokeAppToken(w.ctx(), user, id, clientID), "app_not_found")
		if w.fake.Total() != before {
			t.Fatalf("revoking %q reached Google", clientID)
		}
	}
	w.must(w.core.SignOut(w.ctx(), user, id))
	if s := w.fake.Settings(box); len(s.Apps) != 1 || s.Apps[0].ClientID != "client-2" || s.SignOuts != 1 {
		t.Fatalf("settings %+v", s)
	}
}

func TestForwardingWaitsForTheTargetsConsent(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.provisioned(user, "settings", 10*day)
	on := provider.Forwarding{Enabled: true, Address: "Me@Example.com", Disposition: provider.DispositionArchive}
	f, err := w.core.SetForwarding(w.ctx(), user, id, on)
	w.must(err)
	if f.Enabled || len(f.Addresses) != 1 || f.Addresses[0] != (provider.ForwardingAddress{Email: "Me@example.com"}) {
		t.Fatalf("before the consent: %+v", f)
	}
	// Asking again does not register it twice, and still does not forward.
	f, err = w.core.SetForwarding(w.ctx(), user, id, on)
	if err != nil || f.Enabled || len(f.Addresses) != 1 {
		t.Fatalf("asked again: %+v %v", f, err)
	}
	w.fake.EditSettings(box, func(s *fakegoogle.Settings) { s.Forwarding["Me@example.com"] = true })
	f, err = w.core.SetForwarding(w.ctx(), user, id, on)
	if err != nil || !f.Enabled || f.Address != "Me@example.com" || f.Disposition != provider.DispositionArchive {
		t.Fatalf("after the consent: %+v %v", f, err)
	}
	f, err = w.core.SetForwarding(w.ctx(), user, id, provider.Forwarding{})
	if err != nil || f.Enabled {
		t.Fatalf("off: %+v %v", f, err)
	}
	for _, bad := range []string{"", "nobody", "a@b", "Name <a@example.com>", "a@example.com,b@example.com", "SETTINGS@" + mainDomain, strings.Repeat("a", 320) + "@example.com"} {
		_, err = w.core.SetForwarding(w.ctx(), user, id, provider.Forwarding{Enabled: true, Address: bad, Disposition: provider.DispositionKeep})
		w.refused(err, "invalid_forwarding_address")
	}
	_, err = w.core.SetForwarding(w.ctx(), user, id, provider.Forwarding{Enabled: true, Address: "a@example.com"})
	w.refused(err, "invalid_disposition")
	logs, _, err := w.core.ListAudit(w.ctx(), core.AuditFilter{Target: "mailbox:" + id})
	w.must(err)
	seen := map[string]bool{}
	for _, l := range logs {
		seen[l.Action+" "+l.Result] = true
	}
	for _, want := range []string{"mailbox.forwarding_request ok", "mailbox.forwarding_on ok", "mailbox.forwarding_off ok"} {
		if !seen[want] {
			t.Errorf("no record of %q in %v", want, seen)
		}
	}
}

func TestVacation(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.provisioned(user, "settings", 10*day)
	w.fake.EditSettings(box, func(s *fakegoogle.Settings) {
		s.Vacation = map[string]any{"enableAutoReply": false, "responseSubject": "old", "responseBodyHtml": "<b>old</b>"}
	})
	v, err := w.core.Vacation(w.ctx(), user, id)
	if err != nil || v.Enabled || !v.Formatted || v.Subject != "old" {
		t.Fatalf("read %+v %v", v, err)
	}
	start := w.clock.now().Truncate(time.Millisecond)
	want := provider.Vacation{Enabled: true, Subject: "休假", Body: "下周回来", Start: start, End: start.Add(7 * day), ContactsOnly: true, DomainOnly: true}
	v, err = w.core.SetVacation(w.ctx(), user, id, want)
	if err != nil || v != want {
		t.Fatalf("set %+v %v", v, err)
	}
	for reason, bad := range map[string]provider.Vacation{
		"empty_vacation":   {Enabled: true, Body: "  "},
		"invalid_period":   {Enabled: true, Subject: "x", Start: start, End: start},
		"invalid_vacation": {Subject: "a\r\nBcc: x"},
	} {
		_, err = w.core.SetVacation(w.ctx(), user, id, bad)
		w.refused(err, reason)
	}
}

func TestStorageUsesTheNewestReport(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.provisioned(user, "settings", 10*day)
	_, err := w.core.Storage(w.ctx(), user, id)
	w.refused(err, "provider_not_ready")
	w.fake.EditSettings(box, func(s *fakegoogle.Settings) { s.ReportDaysAgo, s.UsedMB, s.TotalMB = 3, 100, 30720 })
	u, err := w.core.Storage(w.ctx(), user, id)
	if err != nil || u.Used != 100<<20 || u.Mail != 50<<20 || u.Total != 30<<30 || u.AsOf.Format(time.DateOnly) != time.Now().UTC().AddDate(0, 0, -3).Format(time.DateOnly) {
		t.Fatalf("storage %+v %v", u, err)
	}
}

// Each function asks for its own scope: a missing one stops that function and no other.
func TestMissingScopesStopOnlyTheirFunction(t *testing.T) {
	const prefix = "https://www.googleapis.com/auth/"
	for scope, stops := range map[string][]string{
		"gmail.readonly":                {},
		"gmail.settings.basic":          {"forwarding", "forwarding off", "forwarding on", "vacation", "set vacation"},
		"gmail.settings.sharing":        {"forwarding off", "forwarding on"},
		"admin.directory.user.security": {"sign out", "apps", "revoke"},
		"admin.reports.usage.readonly":  {"storage"},
		// Without it the account cannot be checked, so nothing is done to it.
		"admin.directory.user": {"name", "aliases", "profile", "sign out", "apps", "revoke", "storage", "forwarding", "forwarding off", "forwarding on", "vacation", "set vacation"},
	} {
		t.Run(scope, func(t *testing.T) {
			w := newWorld(t, 5)
			user := uuid.NewString()
			id := w.provisioned(user, "settings", 10*day)
			w.fake.EditSettings(box, func(s *fakegoogle.Settings) { s.ReportDaysAgo = 3 })
			w.restart() // forget the tokens granted so far
			w.fake.DenyScope(prefix + scope)
			want := map[string]bool{}
			for _, name := range stops {
				want[name] = true
			}
			for name, do := range w.settings(user, id) {
				err := do()
				if want[name] {
					w.refused(err, "provider_unauthorized")
				} else if err != nil {
					t.Errorf("%s stopped as well: %v", name, err)
				}
			}
			w.status(id, mailbox.StatusActive)
		})
	}
}

// An account that was renamed or made anew in Google's console is not the one of the mailbox any
// more: its owner can neither read nor change anything through it.
func TestAnAccountThatNoLongerMatchesIsNotUsed(t *testing.T) {
	for name, c := range map[string]struct {
		reason string
		tamper func(w *world, a fakegoogle.User)
	}{
		"renamed": {"ownership_mismatch", func(w *world, a fakegoogle.User) {
			w.fake.Edit(a.ID, func(u *fakegoogle.User) { u.Email = "settings@unmanaged.example.test" })
		}},
		"recreated by hand": {"account_missing", func(w *world, a fakegoogle.User) {
			w.fake.Remove(a.ID)
			w.fake.AddUser(fakegoogle.User{Email: a.Email, Password: "somebody else"})
			w.fake.Deliver(a.Email, fakegoogle.Mail{ID: "m1", Thread: "t1", Labels: []string{"INBOX"}, Subject: "not yours", Text: "body"})
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, 5)
			user := uuid.NewString()
			id := w.provisioned(user, "settings", 10*day)
			_, err := w.core.Labels(w.ctx(), user, id)
			w.must(err)
			c.tamper(w, w.account(box))
			w.clock.advance(time.Minute) // reading trusts the last look for this long, changes never do
			before := len(w.fake.Requests())
			looks := w.fake.Count(http.MethodGet, "/directory/users/")
			for what, err := range w.reads(user, id) {
				if err == nil {
					t.Fatalf("%s can be read", what)
				}
				w.refused(err, c.reason)
			}
			for _, do := range w.settings(user, id) {
				w.refused(do(), c.reason)
			}
			_, err = w.core.SetPassword(w.ctx(), user, id, "correct horse battery")
			w.refused(err, c.reason)
			if n, looked := len(w.fake.Requests())-before, w.fake.Count(http.MethodGet, "/directory/users/")-looks; n != looked || n == 0 {
				t.Fatalf("%d requests, only %d of them to look at the account", n, looked)
			}
			logs, _, err := w.core.ListAudit(w.ctx(), core.AuditFilter{Target: "mailbox:" + id, Action: "mailbox.set_password"})
			if err != nil || len(logs) != 1 || logs[0].Result != c.reason {
				t.Fatalf("audit %v %v", logs, err)
			}
		})
	}
}
