package google_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/kongken/mono/internal/mail/config"
	"github.com/kongken/mono/internal/mail/fakegoogle"
	"github.com/kongken/mono/internal/mail/google"
	"github.com/kongken/mono/internal/mail/managed"
	"github.com/kongken/mono/internal/mail/provider"
)

const domain = "mail.example.test"

func domains() *managed.Domains {
	return managed.New([]config.Domain{{Domain: domain, AdminSubject: fakegoogle.AdminSubject, MaxAccounts: 1}})
}

// Every operation of the adapter, against one address. A new operation belongs in this list: the
// test below proves that none of them sends anything for a target that is not managed.
func operations(c *google.Client, email string) map[string]func(context.Context) error {
	a := provider.Account{Email: email, ProviderID: "100000000000000000001"}
	return map[string]func(context.Context) error{
		"GetUser":       func(ctx context.Context) error { _, err := c.GetUser(ctx, a); return err },
		"GetUser/email": func(ctx context.Context) error { _, err := c.GetUser(ctx, provider.Account{Email: email}); return err },
		"CreateUser": func(ctx context.Context) error {
			_, err := c.CreateUser(ctx, provider.NewUser{Email: email, GivenName: "A", FamilyName: "B", Password: "long enough", Marker: "m"})
			return err
		},
		"SetSuspended": func(ctx context.Context) error { return c.SetSuspended(ctx, a, true) },
		"SetPassword":  func(ctx context.Context) error { return c.SetPassword(ctx, a, "long enough") },
		"DeleteUser":   func(ctx context.Context) error { return c.DeleteUser(ctx, a) },
		"ListLabels":   func(ctx context.Context) error { _, err := c.ListLabels(ctx, a); return err },
		"ListThreads": func(ctx context.Context) error {
			_, _, err := c.ListThreads(ctx, a, provider.ThreadQuery{PageSize: 1})
			return err
		},
		"GetThread":      func(ctx context.Context) error { _, err := c.GetThread(ctx, a, "t1"); return err },
		"OpenAttachment": func(ctx context.Context) error { _, _, err := c.OpenAttachment(ctx, a, "m1", "1"); return err },
		"GetProfile":     func(ctx context.Context) error { _, err := c.GetProfile(ctx, a); return err },
		"UpdateName":     func(ctx context.Context) error { return c.UpdateName(ctx, a, "A", "B") },
		"ListAliases":    func(ctx context.Context) error { _, err := c.ListAliases(ctx, a); return err },
		"GetForwarding":  func(ctx context.Context) error { _, err := c.GetForwarding(ctx, a); return err },
		"AddForwardingAddress": func(ctx context.Context) error {
			_, err := c.AddForwardingAddress(ctx, a, "x@example.com")
			return err
		},
		"SetForwarding":  func(ctx context.Context) error { return c.SetForwarding(ctx, a, provider.Forwarding{}) },
		"GetVacation":    func(ctx context.Context) error { _, err := c.GetVacation(ctx, a); return err },
		"SetVacation":    func(ctx context.Context) error { _, err := c.SetVacation(ctx, a, provider.Vacation{}); return err },
		"SignOut":        func(ctx context.Context) error { return c.SignOut(ctx, a) },
		"ListAppTokens":  func(ctx context.Context) error { _, err := c.ListAppTokens(ctx, a); return err },
		"RevokeAppToken": func(ctx context.Context) error { return c.RevokeAppToken(ctx, a, "client") },
		"GetStorage":     func(ctx context.Context) error { _, err := c.GetStorage(ctx, a); return err },
		"OpenMessage":    func(ctx context.Context) error { _, err := c.OpenMessage(ctx, a, "m1"); return err },
	}
}

func TestUnmanagedTargetsAreRefusedBeforeAnyRequest(t *testing.T) {
	fake := fakegoogle.New(t)
	c := fake.Client(t, domains())
	listed := operations(c, "")
	for i := range reflect.TypeOf(c).NumMethod() {
		if name := reflect.TypeOf(c).Method(i).Name; listed[name] == nil {
			t.Errorf("operation %s is missing from this test", name)
		}
	}
	for _, email := range []string{
		"a@unmanaged.example.test", "a@sub.mail.example.test", "a@example.test", "a@xmail.example.test",
		"a@mail.example.test.evil.example", "a@MAIL.example.test", "a@", "@mail.example.test", "", "mail.example.test@other.example.test",
	} {
		for name, op := range operations(c, email) {
			if err := op(t.Context()); !errors.Is(err, provider.ErrUnmanaged) {
				t.Errorf("%s(%q) = %v", name, email, err)
			}
		}
	}
	if n := fake.Total(); n != 0 {
		t.Fatalf("%d requests reached Google", n)
	}
}

func TestChangesAddressTheAccountByID(t *testing.T) {
	fake := fakegoogle.New(t)
	c := fake.Client(t, domains())
	u := fake.AddUser(fakegoogle.User{Email: "a@" + domain, Password: "before before"})
	byName := provider.Account{Email: u.Email}
	for name, err := range map[string]error{
		"suspend": c.SetSuspended(t.Context(), byName, true), "password": c.SetPassword(t.Context(), byName, "after after"), "delete": c.DeleteUser(t.Context(), byName),
	} {
		if !errors.Is(err, provider.ErrInvalid) {
			t.Errorf("%s without a provider ID = %v", name, err)
		}
	}
	if fake.Total() != 0 {
		t.Fatal("a change by address was sent")
	}
	if err := c.SetSuspended(t.Context(), provider.Account{Email: u.Email, ProviderID: u.ID}, true); err != nil {
		t.Fatal(err)
	}
}

func TestErrorsAreClassifiedAndNameNobody(t *testing.T) {
	fake := fakegoogle.New(t)
	c := fake.Client(t, domains())
	const email = "somebody@" + domain
	get := func() error { _, err := c.GetUser(t.Context(), provider.Account{Email: email}); return err }
	check := func(what string, err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", what, err, want)
		}
		if err != nil && (strings.Contains(err.Error(), "@") || strings.Contains(err.Error(), "somebody") || strings.Contains(err.Error(), "http://")) {
			t.Errorf("%s: the error names the target: %v", what, err)
		}
	}
	check("missing", get(), provider.ErrNotFound)
	for code, want := range map[int]error{429: provider.ErrTemporary, 500: provider.ErrTemporary, 503: provider.ErrTemporary, 403: provider.ErrUnauthorized, 400: provider.ErrInvalid, 409: provider.ErrConflict, 401: provider.ErrTemporary, 302: provider.ErrTemporary} {
		fake.FailWith(func(fakegoogle.Request) int { return code })
		check(http.StatusText(code), get(), want)
	}
	fake.FailWith(nil)
	fake.DropResponse(func(fakegoogle.Request) bool { return true })
	check("dropped", get(), provider.ErrTemporary)
	fake.DropResponse(nil)
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := c.GetUser(canceled, provider.Account{Email: email})
	check("canceled", err, provider.ErrTemporary)

	fresh := fake.Client(t, domains())
	fake.DenyScope("https://www.googleapis.com/auth/admin.directory.user")
	_, err = fresh.GetUser(t.Context(), provider.Account{Email: email})
	check("scope", err, provider.ErrUnauthorized)
}

func TestTokensAreReusedPerSubjectAndScope(t *testing.T) {
	fake := fakegoogle.New(t)
	c := fake.Client(t, domains())
	for range 3 {
		_, _ = c.GetUser(t.Context(), provider.Account{Email: "a@" + domain})
	}
	if tokens := fake.Total() - len(fake.Requests()); tokens != 1 {
		t.Fatalf("%d token requests for three calls", tokens)
	}
	for _, r := range fake.Requests() {
		if r.Subject != fakegoogle.AdminSubject || strings.Contains(r.Scope, " ") {
			t.Fatalf("call %+v", r)
		}
	}
}

// The token must not follow a redirect to another host.
func TestRedirectsAreNotFollowed(t *testing.T) {
	leaked := false
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked = true }))
	defer elsewhere.Close()
	fake := fakegoogle.New(t)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, elsewhere.URL, http.StatusFound) }))
	defer api.Close()
	e := fake.Endpoints()
	e.Directory = api.URL
	c, err := google.New(fake.ServiceAccount(), domains(), google.WithEndpoints(e))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.GetUser(t.Context(), provider.Account{Email: "a@" + domain}); !errors.Is(err, provider.ErrTemporary) || leaked {
		t.Fatalf("err %v, leaked %v", err, leaked)
	}
}

func TestServiceAccountErrorsDoNotRepeatTheKey(t *testing.T) {
	for _, raw := range []string{`secret-not-json`, `{"type":"service_account","client_email":"x@example.test","private_key":"secret-not-pem"}`, `{"type":"authorized_user"}`, `{}`} {
		if _, err := google.ParseServiceAccount([]byte(raw)); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", raw, err)
		}
	}
}
