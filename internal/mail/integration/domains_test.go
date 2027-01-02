package integration

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/mail/core"
	"github.com/kongken/mono/internal/mail/ent/domain"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/order"
	"github.com/kongken/mono/internal/mail/ent/plan"
	"github.com/kongken/mono/internal/mail/fakegoogle"
	"github.com/kongken/mono/internal/mail/provider"
)

const own = "own.example.test"

func (w *world) grantDomain(user, name string, term time.Duration) string {
	w.t.Helper()
	w.fake.SetClock(w.clock.now)
	id, err := w.core.GrantDomain(w.ctx(), w.admin, uuid.NewString(), core.GrantDomainInput{UserID: user, PlanID: w.plan(plan.KindCustomDomain, mainDomain).ID, Name: name, ExpiresAt: w.clock.now().Add(term)})
	w.must(err)
	return id
}

// activeDomain grants a domain and brings it into use.
func (w *world) activeDomain(user, name string, term time.Duration) string {
	w.t.Helper()
	id := w.grantDomain(user, name, term)
	w.tick()
	w.fake.SetDNS(name, fakegoogle.VerificationToken(name))
	w.must(w.core.VerifyDomain(w.ctx(), user, id))
	w.domain(id, domain.StatusActive)
	return id
}

func (w *world) domain(id string, want domain.Status) core.DomainInfo {
	w.t.Helper()
	d, err := w.core.Domain(w.ctx(), id)
	w.must(err)
	if d.Status != want {
		w.t.Fatalf("domain is %s (%s), want %s", d.Status, d.LastErrorCode, want)
	}
	return d
}

func (w *world) addBox(user, domainID, local string) (string, error) {
	return w.core.CreateDomainMailbox(w.ctx(), user, uuid.NewString(), core.NewMailbox{DomainID: domainID, LocalPart: local, Given: "三", Family: "张"})
}

func (w *world) box(user, domainID, local string) string {
	w.t.Helper()
	id, err := w.addBox(user, domainID, local)
	w.must(err)
	w.tick()
	w.status(id, mailbox.StatusActive)
	return id
}

func TestDomainFromGrantToMailboxes(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.grantDomain(user, " Own.Example.Test. ", 90*day)
	if d := w.domain(id, domain.StatusProvisioning); d.Name != own || d.HostDomain != mainDomain || d.Max != 3 {
		t.Fatalf("domain %+v", d)
	}
	_, err := w.addBox(user, id, "early")
	w.refused(err, "domain_not_active")
	w.tick()
	if d := w.domain(id, domain.StatusPendingDNS); d.VerificationToken != fakegoogle.VerificationToken(own) {
		t.Fatalf("token %q", d.VerificationToken)
	}
	w.refused(w.core.VerifyDomain(w.ctx(), user, id), "dns_not_found")
	w.domain(id, domain.StatusPendingDNS)
	_, err = w.addBox(user, id, "early")
	w.refused(err, "domain_not_active")
	w.fake.SetDNS(own, fakegoogle.VerificationToken(own))
	w.must(w.core.VerifyDomain(w.ctx(), user, id))
	w.must(w.core.VerifyDomain(w.ctx(), user, id))
	w.domain(id, domain.StatusActive)

	first := w.box(user, id, "Boss")
	if a := w.account("boss@" + own); a.Marker != first || a.GivenName != "三" {
		t.Fatalf("account %+v", a)
	}
	_, err = w.core.SetPassword(w.ctx(), user, first, "correct horse battery")
	w.must(err)
	_, err = w.addBox(user, id, "BOSS")
	w.refused(err, "address_in_use")
	w.box(user, id, "second")

	// The plan allows three: of several requests for the last place one succeeds.
	var wg sync.WaitGroup
	errs := make([]error, 6)
	for i := range errs {
		wg.Go(func() { _, errs[i] = w.addBox(user, id, fmt.Sprintf("race%d", i)) })
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		if err == nil {
			won++
		} else {
			w.refused(err, "domain_full")
		}
	}
	if won != 1 {
		t.Fatalf("%d requests took the last place", won)
	}
	// Mailboxes on custom domains do not use up the configured domain, nor the other way round.
	if usage, err := w.core.DomainUsage(w.ctx()); err != nil || usage[0].Used != 0 {
		t.Fatalf("usage %+v %v", usage, err)
	}
	// Removing a mailbox stops it and keeps its place until it is deleted.
	w.must(w.core.DeleteDomainMailbox(w.ctx(), user, id, first))
	w.tick()
	if m := w.status(first, mailbox.StatusCancelled); m.AutoDelete || !w.account("boss@"+own).Suspended {
		t.Fatalf("removed mailbox %+v", m)
	}
	_, err = w.addBox(user, id, "late")
	w.refused(err, "domain_full")
	if o := w.get(first).Edges.Order; o.Status != order.StatusActive {
		t.Fatalf("removing one mailbox ended the domain's order: %s", o.Status)
	}
}

func TestDomainNamesThatAreRefused(t *testing.T) {
	w := newWorld(t, 5)
	p := w.plan(plan.KindCustomDomain, mainDomain)
	grant := func(name, planID string) error {
		_, err := w.core.GrantDomain(w.ctx(), w.admin, uuid.NewString(), core.GrantDomainInput{UserID: uuid.NewString(), PlanID: planID, Name: name, ExpiresAt: w.clock.now().Add(day)})
		return err
	}
	for _, name := range []string{mainDomain, "sub." + mainDomain, "example.test", otherDomain} {
		w.refused(grant(name, p.ID), "domain_reserved")
	}
	for _, name := range []string{"", "nodot", "*.own.example.test", "a@own.example.test", "own..example.test", "-own.example.test", "own.example.test/x"} {
		w.refused(grant(name, p.ID), "invalid_domain")
	}
	w.refused(grant(own, w.plan(plan.KindMailbox, mainDomain).ID), "plan_kind_mismatch")
	w.must(grant(own, p.ID))
	w.refused(grant("OWN.example.test", p.ID), "domain_in_use")
	var wg sync.WaitGroup
	errs := make([]error, 5)
	for i := range errs {
		wg.Go(func() { errs[i] = grant("race.example.test", p.ID) })
	}
	wg.Wait()
	if n := len(slices.DeleteFunc(errs, func(err error) bool { return err != nil })); n != 1 {
		t.Fatalf("%d grants of one name", n)
	}
	if n := w.db.Order.Query().CountX(w.ctx()); n != 2 {
		t.Fatalf("%d orders", n)
	}
}

// A domain that is in the Workspace already, or gets there by other hands, is never adopted, never
// changed and never deleted.
func TestForeignDomainsAreLeftAlone(t *testing.T) {
	t.Run("already there", func(t *testing.T) {
		w := newWorld(t, 5)
		w.fake.AddDomain(own, fakegoogle.WorkspaceDomain{Verified: true, Created: w.clock.now().Add(-time.Hour)})
		w.fake.AddUser(fakegoogle.User{Email: "someone@" + own})
		user := uuid.NewString()
		id := w.grantDomain(user, own, 90*day)
		w.tick()
		if d := w.domain(id, domain.StatusFailed); d.LastErrorCode != "domain_taken" {
			t.Fatalf("code %q", d.LastErrorCode)
		}
		before := w.fake.Total()
		_, err := w.addBox(user, id, "x")
		w.refused(err, "domain_not_active")
		if w.fake.Total() != before {
			t.Fatal("work on a foreign domain reached Google")
		}
		w.must(w.core.CancelDomain(w.ctx(), w.admin, id, w.domain(id, domain.StatusFailed).Revision))
		w.tick()
		w.domain(id, domain.StatusDeleted)
		if d, ok := w.fake.Domain(own); !ok || !d.Verified || len(w.fake.Users()) != 1 {
			t.Fatal("the foreign domain changed")
		}
	})
	t.Run("of another customer, added by hand later", func(t *testing.T) {
		w := newWorld(t, 5)
		w.fake.ForeignDomain(own)
		id := w.grantDomain(uuid.NewString(), own, 90*day)
		w.tick()
		if d := w.domain(id, domain.StatusProvisioning); d.LastErrorCode != "address_conflict" {
			t.Fatalf("code %q", d.LastErrorCode)
		}
		w.clock.advance(time.Minute)
		w.fake.AddDomain(own, fakegoogle.WorkspaceDomain{Created: w.clock.now()})
		w.clock.advance(time.Hour)
		w.tick()
		d := w.domain(id, domain.StatusFailed)
		if d.LastErrorCode != "domain_taken" {
			t.Fatalf("code %q", d.LastErrorCode)
		}
		w.must(w.core.CancelDomain(w.ctx(), w.admin, id, d.Revision))
		w.tick()
		if _, ok := w.fake.Domain(own); !ok {
			t.Fatal("a domain added by hand was deleted")
		}
	})
}

func TestAddingADomainSurvivesALostAnswer(t *testing.T) {
	w := newWorld(t, 5)
	w.fake.DropResponse(func(r fakegoogle.Request) bool {
		return r.Method == http.MethodPost && strings.HasSuffix(r.Path, "/domains")
	})
	id := w.grantDomain(uuid.NewString(), own, 90*day)
	w.tick()
	w.domain(id, domain.StatusProvisioning)
	w.fake.DropResponse(nil)
	w.restart()
	w.clock.advance(time.Hour)
	w.tick()
	w.domain(id, domain.StatusPendingDNS)
	if n := w.fake.Count(http.MethodPost, "/directory/customer"); n != 1 {
		t.Fatalf("the domain was added %d times", n)
	}
}

func TestSuspendingADomainStopsItsMailboxes(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.activeDomain(user, own, 90*day)
	a, b := w.box(user, id, "a"), w.box(user, id, "b")
	_, err := w.core.CreateGroup(w.ctx(), user, "g1", id, "team", "团队")
	w.must(err)
	w.must(w.core.Suspend(w.ctx(), w.admin, b, w.get(b).Revision))
	w.must(w.core.SuspendDomain(w.ctx(), w.admin, id, w.domain(id, domain.StatusActive).Revision))
	_, err = w.core.SetPassword(w.ctx(), user, a, "correct horse battery")
	w.refused(err, "mailbox_not_active")
	_, err = w.core.Groups(w.ctx(), user, id)
	w.refused(err, "domain_not_active")
	w.tick()
	if !w.account("a@"+own).Suspended || !w.account("b@"+own).Suspended {
		t.Fatal("a mailbox of a suspended domain still works")
	}
	if len(w.fake.Groups(own)) != 1 {
		t.Fatal("suspending a domain, which can be undone, deleted its group")
	}
	w.must(w.core.ResumeDomain(w.ctx(), w.admin, id, w.domain(id, domain.StatusSuspended).Revision))
	w.tick()
	if w.account("a@"+own).Suspended || !w.account("b@"+own).Suspended {
		t.Fatal("resuming the domain did not restore exactly what was in use")
	}
	// A mailbox that is being made while the domain gets suspended does not end up usable.
	c, err := w.addBox(user, id, "c")
	w.must(err)
	w.must(w.core.SuspendDomain(w.ctx(), w.admin, id, w.domain(id, domain.StatusActive).Revision))
	w.tick()
	w.status(c, mailbox.StatusActive)
	if !w.account("c@" + own).Suspended {
		t.Fatal("the new mailbox works although its domain is suspended")
	}
}

func TestDomainExpiryAndExtension(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.activeDomain(user, own, 10*day)
	pending := w.grantDomain(user, "pending.example.test", 10*day)
	a, held := w.box(user, id, "a"), w.box(user, id, "held")
	w.must(w.core.Suspend(w.ctx(), w.admin, held, w.get(held).Revision))
	w.clock.advance(10 * day)
	_, err := w.addBox(user, id, "late")
	w.refused(err, "domain_not_active")
	w.tick()
	w.domain(id, domain.StatusExpired)
	w.domain(pending, domain.StatusExpired)
	w.status(a, mailbox.StatusExpired)
	w.status(held, mailbox.StatusSuspended)
	if !w.account("a@" + own).Suspended {
		t.Fatal("the mailbox still works")
	}
	for _, d := range []string{id, pending} {
		o := w.domain(d, domain.StatusExpired).Edges.Order
		w.must(w.core.ExtendOrder(w.ctx(), w.admin, o.ID, o.Revision, w.clock.now().Add(30*day)))
	}
	w.tick()
	w.domain(id, domain.StatusActive)
	w.domain(pending, domain.StatusPendingDNS)
	w.status(a, mailbox.StatusActive)
	w.status(held, mailbox.StatusSuspended)
	if w.account("a@"+own).Suspended || !w.account("held@"+own).Suspended {
		t.Fatal("extending restored the wrong mailboxes")
	}
}

func TestDeletingADomain(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.activeDomain(user, own, 90*day)
	a, gone := w.box(user, id, "a"), w.box(user, id, "gone")
	_, err := w.core.CreateGroup(w.ctx(), user, "g1", id, "team", "团队")
	w.must(err)
	w.must(w.core.CancelDomain(w.ctx(), w.admin, id, w.domain(id, domain.StatusActive).Revision))
	w.tick()
	d := w.domain(id, domain.StatusCancelled)
	if d.AutoDelete || d.Edges.Order.Status != order.StatusCancelled || !w.account("a@"+own).Suspended {
		t.Fatalf("cancelled domain %+v", d.Domain)
	}
	if n := len(w.fake.Groups(own)); n != 0 {
		t.Fatalf("%d groups of the cancelled domain still pass mail on", n)
	}
	logs, _, err := w.core.ListAudit(w.ctx(), core.AuditFilter{Target: "domain:" + id, Action: "domain.groups_delete"})
	if err != nil || len(logs) != 1 || logs[0].Result != "ok" {
		t.Fatalf("audit %v %v", logs, err)
	}
	// One made by hand in the meantime goes with the domain.
	w.fake.AddGroup(fakegoogle.Group{Email: "late@" + own})
	w.status(a, mailbox.StatusCancelled)
	w.clock.advance(30*day - time.Second)
	w.refused(w.core.ConfirmDeleteDomain(w.ctx(), w.admin, id, d.Revision), "retention_not_over")
	w.clock.advance(100 * day)
	w.tick()
	w.domain(id, domain.StatusCancelled) // nobody confirmed
	list, _, err := w.core.ListDomains(w.ctx(), core.DomainFilter{AwaitingDeletion: true})
	if err != nil || len(list) != 1 {
		t.Fatalf("awaiting deletion: %v %v", list, err)
	}
	// Somebody made an account on the domain in Google's console: it must survive.
	stray := w.fake.AddUser(fakegoogle.User{Email: "stray@" + own})
	w.must(w.core.ConfirmDeleteDomain(w.ctx(), w.admin, id, d.Revision))
	for range 4 {
		w.tick()
		w.clock.advance(20 * time.Minute)
	}
	w.status(a, mailbox.StatusDeleted)
	w.status(gone, mailbox.StatusDeleted)
	w.domain(id, domain.StatusCancelled)
	if _, ok := w.fake.UserByEmail("stray@" + own); !ok {
		t.Fatal("an unknown account was deleted")
	}
	w.fake.Remove(stray.ID)
	w.clock.advance(time.Hour)
	w.tick()
	w.domain(id, domain.StatusDeleted)
	if _, ok := w.fake.Domain(own); ok || len(w.fake.Groups(own)) != 0 {
		t.Fatal("the domain or its groups are still in the Workspace")
	}
	if _, ok := w.fake.Domain(mainDomain); !ok {
		t.Fatal("the configured mail domain is gone")
	}
	// The name can be granted again.
	w.activeDomain(uuid.NewString(), own, 10*day)
}

// Suspended for 30 days is enough, for the domain and for the mailboxes that stopped with it.
func TestDeletingASuspendedDomain(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.activeDomain(user, own, 400*day)
	a := w.box(user, id, "a")
	w.must(w.core.SuspendDomain(w.ctx(), w.admin, id, w.domain(id, domain.StatusActive).Revision))
	w.tick()
	w.clock.advance(20 * day)
	w.must(w.core.DeleteDomainMailbox(w.ctx(), user, id, a)) // stopped 20 days later on its own account
	w.clock.advance(10 * day)
	w.refused(w.core.ConfirmDeleteDomain(w.ctx(), w.admin, id, w.domain(id, domain.StatusSuspended).Revision), "retention_not_over")
	w.clock.advance(20 * day)
	w.must(w.core.ConfirmDeleteDomain(w.ctx(), w.admin, id, w.domain(id, domain.StatusSuspended).Revision))
	for range 3 {
		w.tick()
		w.clock.advance(20 * time.Minute)
	}
	w.domain(id, domain.StatusDeleted)
}

func TestDomainDeletionHaltsOnAMismatch(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.activeDomain(user, own, 90*day)
	w.must(w.core.CancelDomain(w.ctx(), w.admin, id, w.domain(id, domain.StatusActive).Revision))
	w.clock.advance(31 * day)
	// Deleted and added again by hand, with an older date than the claim.
	w.fake.AddDomain(own, fakegoogle.WorkspaceDomain{Verified: true, Created: w.clock.now().Add(-1000 * day)})
	w.must(w.core.ConfirmDeleteDomain(w.ctx(), w.admin, id, w.domain(id, domain.StatusCancelled).Revision))
	w.tick()
	w.clock.advance(day)
	w.tick()
	if d := w.domain(id, domain.StatusCancelled); d.LastErrorCode != "ownership_mismatch" {
		t.Fatalf("code %q", d.LastErrorCode)
	}
	if _, ok := w.fake.Domain(own); !ok || w.fake.Count(http.MethodDelete, "/") != 0 {
		t.Fatal("something was deleted")
	}
}

func TestClosingAnAccountWithADomain(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.activeDomain(user, own, 90*day)
	a := w.box(user, id, "a")
	for i, name := range []string{"team", "sales"} {
		_, err := w.core.CreateGroup(w.ctx(), user, fmt.Sprintf("g%d", i), id, name, "团队")
		w.must(err)
	}
	// Google fails after the first group: the account is closed all the same, the rest follows.
	var failing atomic.Bool // the jobs of a tick call Google at the same time
	w.fake.FailWith(func(r fakegoogle.Request) int {
		if r.Method == http.MethodDelete && failing.Swap(true) {
			return http.StatusServiceUnavailable
		}
		return 0
	})
	w.must(w.core.CloseAccount(w.ctx(), user))
	w.tick()
	if d := w.domain(id, domain.StatusCancelled); d.LastErrorCode != "provider_unavailable" || len(w.fake.Groups(own)) != 1 {
		t.Fatalf("during the outage: %q, %d groups", d.LastErrorCode, len(w.fake.Groups(own)))
	}
	w.fake.FailWith(nil)
	w.clock.advance(time.Minute)
	w.tick()
	if d := w.domain(id, domain.StatusCancelled); d.LastErrorCode != "" || len(w.fake.Groups(own)) != 0 {
		t.Fatalf("after the outage: %q, %d groups still pass mail on", d.LastErrorCode, len(w.fake.Groups(own)))
	}
	if d := w.domain(id, domain.StatusCancelled); d.UserID != nil || !d.AutoDelete || w.get(a).UserID != nil || !w.account("a@"+own).Suspended {
		t.Fatalf("domain %+v", d.Domain)
	}
	w.clock.advance(30*day - 2*time.Minute) // a minute before the end of the retention
	w.tick()
	w.status(a, mailbox.StatusCancelled)
	w.domain(id, domain.StatusCancelled)
	// The mailbox and the domain are due together and deleted at the same time: the domain goes with the mailbox when
	// that is quick enough, and waits for a later attempt otherwise.
	for range 4 {
		w.clock.advance(20 * time.Minute)
		w.tick()
	}
	w.status(a, mailbox.StatusDeleted)
	w.domain(id, domain.StatusDeleted)
}

func TestAliases(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.activeDomain(user, own, 90*day)
	a, b := w.box(user, id, "a"), w.box(user, id, "b")
	create := func(mutation, box, local string) (string, error) {
		return w.core.CreateAlias(w.ctx(), user, mutation, id, box, local)
	}
	for range 2 {
		alias, err := create("m1", a, "Sales")
		if err != nil || alias != "sales@"+own {
			t.Fatalf("alias %q %v", alias, err)
		}
	}
	_, err := create("m1", a, "other")
	w.refused(err, "mutation_reused")
	_, err = create("m2", b, "sales")
	w.refused(err, "address_in_use")
	_, err = create("m3", b, "a") // the address of a mailbox
	w.refused(err, "address_in_use")
	// The answer is lost; the repetition finds the alias it made.
	w.fake.DropResponse(func(r fakegoogle.Request) bool { return r.Method == http.MethodPost })
	_, err = create("m4", a, "info")
	w.refused(err, "provider_unavailable")
	w.fake.DropResponse(nil)
	if _, err = create("m4", a, "info"); err != nil {
		t.Fatal(err)
	}
	list, err := w.core.MailboxAliases(w.ctx(), user, id, a)
	if err != nil || !slices.Equal(list, []string{"sales@" + own, "info@" + own}) {
		t.Fatalf("aliases %v %v", list, err)
	}
	w.refused(w.core.DeleteAlias(w.ctx(), user, id, b, "sales@"+own), "not_found")
	w.refused(w.core.DeleteAlias(w.ctx(), user, id, a, "a@"+own), "not_found")
	w.must(w.core.DeleteAlias(w.ctx(), user, id, a, "sales@"+own))
	if got := w.fake.Settings("a@" + own).Aliases; !slices.Equal(got, []string{"info@" + own}) {
		t.Fatalf("left %v", got)
	}
	w.fake.EditSettings("b@"+own, func(s *fakegoogle.Settings) {
		for i := range 30 {
			s.Aliases = append(s.Aliases, fmt.Sprintf("n%d@%s", i, own))
		}
	})
	_, err = create("m5", b, "more")
	w.refused(err, "too_many_aliases")
}

func TestGroupsAndMembers(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.activeDomain(user, own, 90*day)
	w.box(user, id, "a")
	create := func(mutation, local string) (provider.Group, error) {
		return w.core.CreateGroup(w.ctx(), user, mutation, id, local, "团队")
	}
	g, err := create("g1", "Team")
	w.must(err)
	again, err := create("g1", "team")
	if err != nil || again.ID != g.ID || g.Email != "team@"+own || g.Name != "团队" {
		t.Fatalf("group %+v, repeated %+v %v", g, again, err)
	}
	_, err = create("g2", "team")
	w.refused(err, "address_in_use")
	_, err = create("g3", "a")
	w.refused(err, "address_in_use")
	w.fake.DropResponse(func(r fakegoogle.Request) bool { return r.Method == http.MethodPost })
	_, err = create("g4", "lost")
	w.refused(err, "provider_unavailable")
	w.fake.DropResponse(nil)
	if _, err = create("g4", "lost"); err != nil {
		t.Fatal(err)
	}

	add := func(mutation, email string) (provider.Member, error) {
		return w.core.AddGroupMember(w.ctx(), user, mutation, id, g.ID, email)
	}
	m, err := add("a1", "Friend@Example.com")
	w.must(err)
	for _, mutation := range []string{"a1", "a2"} {
		if same, err := add(mutation, "Friend@example.com"); err != nil || same.ID != m.ID {
			t.Fatalf("added again: %+v %v, first %+v", same, err, m)
		}
	}
	_, err = add("a3", "not an address")
	w.refused(err, "invalid_member")
	members, err := w.core.GroupMembers(w.ctx(), user, id, g.ID)
	if err != nil || len(members) != 1 || members[0].Email != "Friend@example.com" {
		t.Fatalf("members %+v %v", members, err)
	}
	w.must(w.core.RemoveGroupMember(w.ctx(), user, id, g.ID, m.ID))
	w.refused(w.core.RemoveGroupMember(w.ctx(), user, id, g.ID, m.ID), "not_found")
	// A group of a configured domain is out of reach although the ID is right.
	staff := w.fake.AddGroup(fakegoogle.Group{Email: "staff@" + mainDomain})
	w.refused(w.core.DeleteGroup(w.ctx(), user, id, staff.ID), "not_found")
	w.refused(w.core.DeleteGroup(w.ctx(), user, id, "../users/1"), "not_found")
	w.must(w.core.DeleteGroup(w.ctx(), user, id, g.ID))

	// 50 at most, also when requests for the last place come together.
	for i := len(w.fake.Groups(own)); i < core.MaxGroups-1; i++ {
		w.fake.AddGroup(fakegoogle.Group{Email: fmt.Sprintf("n%d@%s", i, own)})
	}
	var wg sync.WaitGroup
	errs := make([]error, 6)
	for i := range errs {
		wg.Go(func() { _, errs[i] = create(fmt.Sprintf("race%d", i), fmt.Sprintf("race%d", i)) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			if r := core.ReasonOf(err); r != "too_many_groups" && r != "busy" {
				t.Fatalf("a refused group: %v", err)
			}
		}
	}
	if n := len(w.fake.Groups(own)); n != core.MaxGroups {
		t.Fatalf("%d groups", n)
	}
	_, err = create("last", "last")
	w.refused(err, "too_many_groups")
}

// domainCalls is every function of the owner of a domain.
func (w *world) domainCalls(user, id, box, group string) map[string]error {
	ctx := w.ctx()
	_, get := w.core.OwnedDomain(ctx, user, id)
	_, boxes := w.core.DomainMailboxes(ctx, user, id)
	_, create := w.addBox(user, id, "new"+uuid.NewString()[:6])
	_, aliases := w.core.MailboxAliases(ctx, user, id, box)
	_, alias := w.core.CreateAlias(ctx, user, uuid.NewString(), id, box, "alias")
	_, groups := w.core.Groups(ctx, user, id)
	_, newGroup := w.core.CreateGroup(ctx, user, uuid.NewString(), id, "group", "x")
	_, members := w.core.GroupMembers(ctx, user, id, group)
	_, add := w.core.AddGroupMember(ctx, user, uuid.NewString(), id, group, "x@example.com")
	return map[string]error{
		"get": get, "verify": w.core.VerifyDomain(ctx, user, id), "boxes": boxes, "create": create, "aliases": aliases, "alias": alias, "groups": groups, "group": newGroup,
		"members": members, "add": add, "remove member": w.core.RemoveGroupMember(ctx, user, id, group, "m1"), "delete group": w.core.DeleteGroup(ctx, user, id, group),
		"delete alias": w.core.DeleteAlias(ctx, user, id, box, "alias@"+own), "delete box": w.core.DeleteDomainMailbox(ctx, user, id, box),
	}
}

func TestForeignDomainIsNotFound(t *testing.T) {
	w := newWorld(t, 5)
	owner, stranger := uuid.NewString(), uuid.NewString()
	id := w.activeDomain(owner, own, 90*day)
	box := w.box(owner, id, "a")
	g, err := w.core.CreateGroup(w.ctx(), owner, "g", id, "team", "x")
	w.must(err)
	before := w.fake.Total()
	for name, err := range w.domainCalls(stranger, id, box, g.ID) {
		if core.ReasonOf(err) != "not_found" {
			t.Errorf("%s of a stranger: %v", name, err)
		}
	}
	if w.fake.Total() != before {
		t.Fatal("a refused call reached Google")
	}
	// A mailbox of the same owner that is not on this domain is not found on it either.
	elsewhere := w.provisioned(owner, "elsewhere", 90*day)
	_, err = w.core.CreateAlias(w.ctx(), owner, "x", id, elsewhere, "alias")
	w.refused(err, "not_found")
	w.refused(w.core.DeleteDomainMailbox(w.ctx(), owner, id, elsewhere), "not_found")
}

// When the domain that hosts a custom one is not managed any more, neither is touched.
func TestCustomDomainWithoutItsHostIsUnmanaged(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.activeDomain(user, own, 90*day)
	box := w.box(user, id, "a")
	pending := w.grantDomain(user, "pending.example.test", 90*day)
	w.forget(mainDomain)
	before := w.fake.Total()
	for name, err := range w.domainCalls(user, id, box, "g1") {
		switch name {
		case "get", "boxes", "create", "verify": // answered from the database
		case "delete box":
			w.must(err)
		default:
			if core.ReasonOf(err) != "unmanaged_domain" {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	w.tick()
	if d := w.domain(pending, domain.StatusFailed); d.LastErrorCode != "unmanaged_domain" {
		t.Fatalf("code %q", d.LastErrorCode)
	}
	if n := w.fake.Total(); n != before {
		t.Fatalf("%d requests went out", n-before)
	}
}
