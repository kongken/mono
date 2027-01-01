package google_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kongken/mono/internal/mail/fakegoogle"
	"github.com/kongken/mono/internal/mail/google"
	"github.com/kongken/mono/internal/mail/managed"
	"github.com/kongken/mono/internal/mail/provider"
)

const domain = "mail.example.test"

func domains() *managed.Domains { return managed.New(registry{}) }

// registry hosts domain; its entries are custom domains and whether they are verified.
type registry map[string]bool

func (r registry) HostedDomain(_ context.Context, name string) (string, error) {
	if name != domain {
		return "", provider.ErrUnmanaged
	}
	return fakegoogle.AdminSubject, nil
}

func (r registry) CustomDomain(_ context.Context, name string) (string, bool, error) {
	verified, ok := r[name]
	if !ok {
		return "", false, provider.ErrUnmanaged
	}
	return domain, verified, nil
}

// domainPart is what the operations on a whole domain get for an address: its domain, or the bad
// input itself.
func domainPart(email string) string {
	_, d, ok := strings.Cut(email, "@")
	if !ok {
		return email
	}
	return d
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
		"SetForwarding":     func(ctx context.Context) error { return c.SetForwarding(ctx, a, provider.Forwarding{}) },
		"GetVacation":       func(ctx context.Context) error { _, err := c.GetVacation(ctx, a); return err },
		"SetVacation":       func(ctx context.Context) error { _, err := c.SetVacation(ctx, a, provider.Vacation{}); return err },
		"SignOut":           func(ctx context.Context) error { return c.SignOut(ctx, a) },
		"ListAppTokens":     func(ctx context.Context) error { _, err := c.ListAppTokens(ctx, a); return err },
		"RevokeAppToken":    func(ctx context.Context) error { return c.RevokeAppToken(ctx, a, "client") },
		"GetStorage":        func(ctx context.Context) error { _, err := c.GetStorage(ctx, a); return err },
		"GetDomain":         func(ctx context.Context) error { _, err := c.GetDomain(ctx, domainPart(email)); return err },
		"AddDomain":         func(ctx context.Context) error { return c.AddDomain(ctx, domainPart(email)) },
		"VerificationToken": func(ctx context.Context) error { _, err := c.VerificationToken(ctx, domainPart(email)); return err },
		"VerifyDomain":      func(ctx context.Context) error { return c.VerifyDomain(ctx, domainPart(email)) },
		"DeleteDomain":      func(ctx context.Context) error { return c.DeleteDomain(ctx, domainPart(email)) },
		"CreateAlias":       func(ctx context.Context) error { return c.CreateAlias(ctx, a, "x@"+domain) },
		"DeleteAlias":       func(ctx context.Context) error { return c.DeleteAlias(ctx, a, "x@"+domain) },
		"ListGroups":        func(ctx context.Context) error { _, err := c.ListGroups(ctx, domainPart(email)); return err },
		"CreateGroup":       func(ctx context.Context) error { _, err := c.CreateGroup(ctx, email, "g"); return err },
		"FindGroup":         func(ctx context.Context) error { _, err := c.FindGroup(ctx, email); return err },
		"DeleteGroup":       func(ctx context.Context) error { return c.DeleteGroup(ctx, domainPart(email), "g1") },
		"ListMembers":       func(ctx context.Context) error { _, err := c.ListMembers(ctx, domainPart(email), "g1"); return err },
		"AddMember": func(ctx context.Context) error {
			_, err := c.AddMember(ctx, domainPart(email), "g1", "x@example.com")
			return err
		},
		"RemoveMember": func(ctx context.Context) error { return c.RemoveMember(ctx, domainPart(email), "g1", "m1") },
		"OpenMessage":  func(ctx context.Context) error { _, err := c.OpenMessage(ctx, a, "m1"); return err },
	}
}

func TestUnmanagedTargetsAreRefusedBeforeAnyRequest(t *testing.T) {
	fake := fakegoogle.New(t)
	c := fake.Client(t, domains())
	listed := operations(c, "")
	for i := range reflect.TypeOf(c).NumMethod() {
		// CheckHosting is for a domain that is not managed yet; see TestCheckHostingOnlyReads.
		if name := reflect.TypeOf(c).Method(i).Name; listed[name] == nil && name != "CheckHosting" {
			t.Errorf("operation %s is missing from this test", name)
		}
	}
	for _, email := range []string{
		"a@unmanaged.example.test", "a@sub.mail.example.test", "a@example.test", "a@xmail.example.test",
		"a@mail.example.test.evil.example", "a@MAIL.example.test", "a@", "@mail.example.test", "", "mail.example.test@other.example.test",
	} {
		for name, op := range operations(c, email) {
			if email == "@mail.example.test" && slices.Contains([]string{"ListGroups", "DeleteGroup", "ListMembers", "AddMember", "RemoveMember"}, name) {
				continue // for these the argument is the domain, which is managed
			}
			if err := op(t.Context()); !errors.Is(err, provider.ErrUnmanaged) {
				t.Errorf("%s(%q) = %v", name, email, err)
			}
		}
	}
	if n := fake.Total(); n != 0 {
		t.Fatalf("%d requests reached Google", n)
	}
}

// A hosted mail domain can never be added, verified or deleted; a custom domain can, but its
// accounts and groups are out of reach until its owner proved control of it.
func TestDomainOperationsAreForCustomDomainsOnly(t *testing.T) {
	fake := fakegoogle.New(t)
	c := fake.Client(t, managed.New(registry{"pending.example.test": false, "own.example.test": true}))
	whole := []string{"GetDomain", "AddDomain", "VerificationToken", "VerifyDomain", "DeleteDomain"}
	inside := func(name string) bool {
		return !slices.Contains(whole, name) && name != "CreateAlias" && name != "DeleteAlias"
	}
	for name, op := range operations(c, "a@"+domain) {
		if slices.Contains(whole, name) {
			if err := op(t.Context()); !errors.Is(err, provider.ErrUnmanaged) {
				t.Errorf("%s on a hosted mail domain = %v", name, err)
			}
		}
	}
	for name, op := range operations(c, "a@pending.example.test") {
		if err := op(t.Context()); inside(name) != errors.Is(err, provider.ErrUnmanaged) && name != "CreateAlias" && name != "DeleteAlias" {
			t.Errorf("%s on an unverified domain = %v", name, err)
		}
	}
	if n := fake.Count("DELETE", "/directory/customer") + fake.Count("POST", "/directory/customer"); n != 2 {
		t.Fatalf("%d changes of domains", n)
	}
	for _, r := range fake.Requests() {
		if strings.HasSuffix(r.Path, "/domains") && r.Method == http.MethodGet {
			t.Fatal("the domains of the customer were listed")
		}
		if strings.Contains(r.Path, domain) {
			t.Fatalf("a hosted domain was touched: %s %s", r.Method, r.Path)
		}
	}
	for name, op := range operations(c, "a@own.example.test") {
		if err := op(t.Context()); inside(name) && errors.Is(err, provider.ErrUnmanaged) {
			t.Errorf("%s on a verified domain = %v", name, err)
		}
	}
	// An alias lies on the domain of its account.
	a := provider.Account{Email: "a@own.example.test", ProviderID: "1"}
	if err := c.CreateAlias(t.Context(), a, "a@"+domain); !errors.Is(err, provider.ErrUnmanaged) {
		t.Errorf("an alias on another managed domain: %v", err)
	}
}

// The one operation on a domain that is not managed yet: it reads the domain and one address on it, acts
// as the administrator that was entered, and sends nothing for what is not a domain and an address.
func TestCheckHostingOnlyReads(t *testing.T) {
	fake := fakegoogle.New(t)
	c := fake.Client(t, domains())
	for _, in := range [][2]string{{"", fakegoogle.AdminSubject}, {"a@new.example.test", fakegoogle.AdminSubject}, {"new.example.test", ""}, {"new.example.test", "admin"}, {"new.example.test", "@x"}, {"new.example.test", "x@"}} {
		if _, err := c.CheckHosting(t.Context(), in[0], in[1]); !errors.Is(err, provider.ErrUnmanaged) {
			t.Errorf("CheckHosting(%q, %q) = %v", in[0], in[1], err)
		}
	}
	if _, err := c.CheckHosting(t.Context(), "..", fakegoogle.AdminSubject); !errors.Is(err, provider.ErrInvalid) {
		t.Errorf("a path instead of a domain: %v", err)
	}
	if n := fake.Total(); n != 0 {
		t.Fatalf("%d requests reached Google", n)
	}
	fake.AddDomain("new.example.test", fakegoogle.WorkspaceDomain{Verified: true})
	d, err := c.CheckHosting(t.Context(), "new.example.test", fakegoogle.AdminSubject)
	if err != nil || d.Name != "new.example.test" || !d.Verified {
		t.Fatalf("CheckHosting = %+v, %v", d, err)
	}
	var paths []string
	for _, r := range fake.Requests() {
		if r.Method != http.MethodGet || r.Subject != fakegoogle.AdminSubject {
			t.Errorf("%s %s as %s", r.Method, r.Path, r.Subject)
		}
		paths = append(paths, r.Path)
	}
	if want := []string{"/directory/customer/my_customer/domains/new.example.test", "/directory/users/postmaster@new.example.test"}; !slices.Equal(paths, want) {
		t.Fatalf("requests %q, want %q", paths, want)
	}
	// Having looked at it does not make it managed.
	if _, err = c.GetUser(t.Context(), provider.Account{Email: "a@new.example.test"}); !errors.Is(err, provider.ErrUnmanaged) {
		t.Errorf("GetUser on a candidate = %v", err)
	}
}

// counting is a registry that counts how often it is asked, which is a database query each time.
type counting struct {
	registry
	asked *atomic.Int32
}

func (c counting) HostedDomain(ctx context.Context, name string) (string, error) {
	c.asked.Add(1)
	return c.registry.HostedDomain(ctx, name)
}

// A page of conversations takes a call per line, and one look at the domain for all of them.
func TestAPageOfConversationsLooksTheDomainUpOnce(t *testing.T) {
	fake := fakegoogle.New(t)
	u := fake.AddUser(fakegoogle.User{Email: "a@" + domain})
	for _, id := range []string{"1", "2", "3"} {
		fake.Deliver(u.Email, fakegoogle.Mail{ID: "m" + id, Thread: "t" + id, Subject: id})
	}
	var asked atomic.Int32
	c := fake.Client(t, managed.New(counting{registry{}, &asked}))
	page, _, err := c.ListThreads(t.Context(), provider.Account{Email: u.Email, ProviderID: u.ID}, provider.ThreadQuery{PageSize: 10})
	if err != nil || len(page) != 3 || asked.Load() != 1 {
		t.Fatalf("%d conversations, %d lookups, %v", len(page), asked.Load(), err)
	}
}

func TestGroupsOfAnotherDomainAreOutOfReach(t *testing.T) {
	fake := fakegoogle.New(t)
	c := fake.Client(t, managed.New(registry{"own.example.test": true}))
	g := fake.AddGroup(fakegoogle.Group{Email: "staff@" + domain, Members: []fakegoogle.Member{{ID: "m1", Email: "x@example.com"}}})
	ctx, own := t.Context(), "own.example.test"
	_, listed := c.ListMembers(ctx, own, g.ID)
	_, added := c.AddMember(ctx, own, g.ID, "y@example.com")
	for name, err := range map[string]error{"list": listed, "add": added, "remove": c.RemoveMember(ctx, own, g.ID, "m1"), "delete": c.DeleteGroup(ctx, own, g.ID)} {
		if !errors.Is(err, provider.ErrNotFound) {
			t.Errorf("%s = %v", name, err)
		}
	}
	if left := fake.Groups(domain); len(left) != 1 || len(left[0].Members) != 1 {
		t.Fatalf("the group changed: %+v", left)
	}
}

// An ID such as ".." names the parent in a path: deleting the token ".." of an account could be
// read as deleting the account. No such request leaves, whatever the callers checked.
func TestIDsCannotNameAnotherResource(t *testing.T) {
	fake := fakegoogle.New(t)
	c := fake.Client(t, domains())
	u := fake.AddUser(fakegoogle.User{Email: "a@" + domain})
	g := fake.AddGroup(fakegoogle.Group{Email: "g@" + domain})
	a := provider.Account{Email: u.Email, ProviderID: u.ID}
	for _, id := range []string{"", ".", ".."} {
		for name, op := range map[string]func(context.Context) error{
			"RevokeAppToken": func(ctx context.Context) error { return c.RevokeAppToken(ctx, a, id) },
			"RemoveMember":   func(ctx context.Context) error { return c.RemoveMember(ctx, domain, g.ID, id) },
			"DeleteGroup":    func(ctx context.Context) error { return c.DeleteGroup(ctx, domain, id) },
			"DeleteUser": func(ctx context.Context) error {
				return c.DeleteUser(ctx, provider.Account{Email: u.Email, ProviderID: id})
			},
			"SetSuspended": func(ctx context.Context) error {
				return c.SetSuspended(ctx, provider.Account{Email: u.Email, ProviderID: id}, true)
			},
			"GetThread":      func(ctx context.Context) error { _, err := c.GetThread(ctx, a, id); return err },
			"OpenMessage":    func(ctx context.Context) error { _, err := c.OpenMessage(ctx, a, id); return err },
			"OpenAttachment": func(ctx context.Context) error { _, _, err := c.OpenAttachment(ctx, a, id, "1"); return err },
		} {
			before := fake.Total()
			if err := op(t.Context()); !errors.Is(err, provider.ErrInvalid) {
				t.Errorf("%s(%q) = %v", name, id, err)
			}
			// Removing a member looks at the group first, which is fine.
			if n := fake.Total() - before; n > 0 && name != "RemoveMember" {
				t.Errorf("%s(%q) sent %d requests", name, id, n)
			}
		}
	}
	if n := fake.Count(http.MethodDelete, "/"); n != 0 {
		t.Fatalf("%d deletions left", n)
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
