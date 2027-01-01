package integration

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/mail/core"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/order"
	"github.com/kongken/mono/internal/mail/ent/plan"
	"github.com/kongken/mono/internal/mail/fakegoogle"
)

// Scenario 1: granted, provisioning, active, password set, sign-in works.
func TestGrantedMailboxBecomesUsable(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.grant(user, "Alice", 90*day)
	m := w.status(id, mailbox.StatusProvisioning)
	if m.Email != "alice@"+mainDomain {
		t.Fatalf("address %q is not normalized", m.Email)
	}
	if w.fake.Total() != 0 {
		t.Fatal("granting called Google; only the worker may")
	}
	_, err := w.core.SetPassword(w.ctx(), user, id, "correct horse battery")
	w.refused(err, "mailbox_not_active")
	w.tick()
	m = w.status(id, mailbox.StatusActive)
	acct := w.account(m.Email)
	if acct.Marker != id || m.ProviderUserID != acct.ID || acct.Suspended {
		t.Fatalf("account %+v does not match mailbox %s", acct, id)
	}
	if len(acct.Password) < 30 {
		t.Fatal("the initial password is not a generated one")
	}
	got, err := w.core.SetPassword(w.ctx(), user, id, "correct horse battery")
	w.must(err)
	if got.PasswordSetAt == nil || !w.fake.SignIn(m.Email, "correct horse battery") {
		t.Fatal("the new password does not sign in")
	}
	o := w.get(id).Edges.Order
	if o.PriceMinor != 1200 || o.Currency != "CNY" || o.Kind != order.KindMailbox {
		t.Fatalf("order snapshot %+v", o)
	}
}

// Scenario 2: Google is down, the job repeats, survives a restart and creates one account.
func TestProvisioningSurvivesOutageAndRestart(t *testing.T) {
	w := newWorld(t, 5)
	w.fake.FailWith(func(fakegoogle.Request) int { return http.StatusServiceUnavailable })
	id := w.grant(uuid.NewString(), "bob", 90*day)
	w.tick()
	w.tick() // the backoff has not passed: no hammering
	if m := w.status(id, mailbox.StatusProvisioning); m.LastErrorCode != "provider_unavailable" {
		t.Fatalf("last_error_code = %q", m.LastErrorCode)
	}
	if n := w.fake.Count("GET", "/directory/users"); n != 1 {
		t.Fatalf("%d attempts before the backoff passed", n)
	}
	w.fake.FailWith(nil)
	// The account is created but the answer is lost, and then the process ends.
	w.fake.DropResponse(func(r fakegoogle.Request) bool { return r.Method == "POST" })
	w.clock.advance(time.Hour)
	w.tick()
	w.status(id, mailbox.StatusProvisioning)
	w.fake.DropResponse(nil)
	w.restart()
	w.clock.advance(time.Hour)
	w.tick()
	w.status(id, mailbox.StatusActive)
	if n := len(w.fake.Users()); n != 1 {
		t.Fatalf("%d accounts were created", n)
	}
	if n := w.fake.Count("POST", "/directory/users"); n != 1 {
		t.Fatalf("%d creation requests", n)
	}
	if left := w.db.ProviderJob.Query().CountX(w.ctx()); left != 0 {
		t.Fatalf("%d jobs left", left)
	}
}

// A runner that died in the middle loses the job after its lease, not before.
func TestLeasedJobIsTakenOverAfterItsLease(t *testing.T) {
	w := newWorld(t, 5)
	id := w.grant(uuid.NewString(), "carol", 90*day)
	w.must(w.db.ProviderJob.Update().SetLeaseUntil(w.clock.now().Add(2 * time.Minute)).Exec(w.ctx()))
	w.tick()
	w.status(id, mailbox.StatusProvisioning)
	w.clock.advance(3 * time.Minute)
	w.tick()
	w.status(id, mailbox.StatusActive)
}

func TestProvisioningGivesUpAndCanBeRetried(t *testing.T) {
	w := newWorld(t, 5)
	w.fake.FailWith(func(fakegoogle.Request) int { return http.StatusInternalServerError })
	id := w.grant(uuid.NewString(), "dave", 90*day)
	for range 12 {
		w.tick()
		w.clock.advance(20 * time.Minute)
	}
	m := w.status(id, mailbox.StatusFailed)
	w.fake.FailWith(nil)
	w.tick()
	w.status(id, mailbox.StatusFailed) // only an administrator restarts it
	w.refused(w.core.RetryProvision(w.ctx(), w.admin, id, m.Revision-1), "revision_conflict")
	w.must(w.core.RetryProvision(w.ctx(), w.admin, id, m.Revision))
	w.tick()
	w.status(id, mailbox.StatusActive)
}

// Scenario 3: the address exists already; provisioning fails and the account is untouched, also
// when the failed mailbox is cancelled and cleaned up afterwards.
func TestExistingAccountIsNeverTakenOver(t *testing.T) {
	w := newWorld(t, 5)
	before := w.fake.AddUser(fakegoogle.User{Email: "erin@" + mainDomain, GivenName: "Erin", FamilyName: "Example", Password: "her own password"})
	id := w.grant(uuid.NewString(), "erin", 90*day)
	w.tick()
	m := w.status(id, mailbox.StatusFailed)
	if m.LastErrorCode != "address_taken" || m.ProviderUserID != "" {
		t.Fatalf("mailbox %+v", m)
	}
	w.must(w.core.Cancel(w.ctx(), w.admin, id, m.Revision))
	w.tick()
	w.status(id, mailbox.StatusDeleted)
	if after := w.account(before.Email); after != before {
		t.Fatalf("the account changed: %+v, was %+v", after, before)
	}
	for _, r := range w.fake.Requests() {
		if r.Method != http.MethodGet {
			t.Fatalf("a changing request was sent: %s %s", r.Method, r.Path)
		}
	}
}

// Scenario 4 for the lifecycle: a domain that is no longer managed is not touched any more.
func TestUnmanagedDomainIsRefusedWithoutARequest(t *testing.T) {
	w := newWorld(t, 5)
	p := w.plan(plan.KindMailbox, otherDomain)
	user := uuid.NewString()
	id, err := w.grantOn(p, user, "frank", 90*day)
	w.must(err)
	w.tick()
	waiting, err := w.grantOn(p, user, "gina", 90*day)
	w.must(err)
	w.forget(otherDomain)
	before := w.fake.Total()
	_, err = w.core.SetPassword(w.ctx(), user, id, "correct horse battery")
	w.refused(err, "unmanaged_domain")
	m := w.get(id)
	w.must(w.core.Cancel(w.ctx(), w.admin, id, m.Revision))
	w.tick()
	if got := w.status(waiting, mailbox.StatusFailed); got.LastErrorCode != "unmanaged_domain" {
		t.Fatalf("last_error_code = %q", got.LastErrorCode)
	}
	w.clock.advance(31 * day)
	w.must(w.core.ConfirmDelete(w.ctx(), w.admin, id, w.get(id).Revision))
	w.tick()
	w.status(id, mailbox.StatusCancelled)
	_, err = w.grantOn(p, user, "henry", 90*day)
	w.refused(err, "domain_not_configured")
	_, err = w.core.CreatePlan(w.ctx(), w.admin, uuid.NewString(), core.PlanInput{Kind: plan.KindMailbox, Name: "x", Domain: "unknown.example.test", Currency: "CNY"})
	w.refused(err, "domain_not_configured")
	if n := w.fake.Total(); n != before {
		t.Fatalf("%d requests went out for an unmanaged domain", n-before)
	}
}

// Scenario 5: somebody else's mailbox and a missing one are the same answer.
func TestForeignMailboxIsNotFound(t *testing.T) {
	w := newWorld(t, 5)
	id := w.provisioned(uuid.NewString(), "ivy", 90*day)
	stranger := uuid.NewString()
	before := w.fake.Total()
	for _, target := range []string{id, uuid.NewString(), "ivy@" + mainDomain, ""} {
		_, err := w.core.Owned(w.ctx(), stranger, target)
		w.refused(err, "not_found")
		_, err = w.core.SetPassword(w.ctx(), stranger, target, "correct horse battery")
		w.refused(err, "not_found")
	}
	list, err := w.core.ListOwned(w.ctx(), stranger)
	if err != nil || len(list) != 0 {
		t.Fatalf("a stranger sees %d mailboxes, %v", len(list), err)
	}
	if w.fake.Total() != before {
		t.Fatal("a refused call reached Google")
	}
}

// Scenario 6: expiry stops at once, extending restores, an administrator's suspension stays.
func TestExpiryExtensionAndSuspension(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.provisioned(user, "judy", 10*day)
	held := w.provisioned(user, "karl", 10*day)
	w.must(w.core.Suspend(w.ctx(), w.admin, held, w.get(held).Revision))
	w.tick()
	if !w.account("karl@" + mainDomain).Suspended {
		t.Fatal("the suspension did not reach Workspace")
	}

	w.clock.advance(10 * day)
	// The end counts at that moment, before any background pass.
	_, err := w.core.SetPassword(w.ctx(), user, id, "correct horse battery")
	w.refused(err, "mailbox_not_active")
	w.tick()
	m := w.status(id, mailbox.StatusExpired)
	if !w.account(m.Email).Suspended || m.SuspendedAt == nil || !m.DeleteAfter.Equal(m.SuspendedAt.Add(30*day)) {
		t.Fatalf("expired mailbox %+v", m)
	}
	if m.Edges.Order.Status != order.StatusExpired {
		t.Fatalf("order is %s", m.Edges.Order.Status)
	}
	w.status(held, mailbox.StatusSuspended)
	w.refused(w.core.Resume(w.ctx(), w.admin, held, w.get(held).Revision), "order_expired")

	for _, box := range []string{id, held} {
		o := w.get(box).Edges.Order
		w.refused(w.core.ExtendOrder(w.ctx(), w.admin, o.ID, o.Revision, w.clock.now()), "invalid_expiry")
		w.refused(w.core.ExtendOrder(w.ctx(), w.admin, o.ID, o.Revision+1, w.clock.now().Add(30*day)), "revision_conflict")
		w.must(w.core.ExtendOrder(w.ctx(), w.admin, o.ID, o.Revision, w.clock.now().Add(30*day)))
	}
	w.tick()
	m = w.status(id, mailbox.StatusActive)
	if w.account(m.Email).Suspended || m.SuspendedAt != nil || m.DeleteAfter != nil {
		t.Fatalf("restored mailbox %+v", m)
	}
	w.status(held, mailbox.StatusSuspended)
	if !w.account("karl@" + mainDomain).Suspended {
		t.Fatal("extending restored a mailbox an administrator had suspended")
	}
	w.must(w.core.Resume(w.ctx(), w.admin, held, w.get(held).Revision))
	w.tick()
	w.status(held, mailbox.StatusActive)
	if w.account("karl@" + mainDomain).Suspended {
		t.Fatal("resuming did not reach Workspace")
	}
}

// Changes made while an earlier one is still queued end in the last state.
func TestSyncFollowsTheLastState(t *testing.T) {
	w := newWorld(t, 5)
	id := w.provisioned(uuid.NewString(), "lena", 90*day)
	w.must(w.core.Suspend(w.ctx(), w.admin, id, w.get(id).Revision))
	w.must(w.core.Resume(w.ctx(), w.admin, id, w.get(id).Revision))
	w.tick()
	if w.account("lena@" + mainDomain).Suspended {
		t.Fatal("the account is suspended although the mailbox is active")
	}
	// The state changes while the runner is talking to Google: the newer request is not lost.
	w.must(w.core.Suspend(w.ctx(), w.admin, id, w.get(id).Revision))
	var once sync.Once
	w.fake.FailWith(func(r fakegoogle.Request) int {
		if r.Method == http.MethodPut {
			once.Do(func() { w.must(w.core.Resume(w.ctx(), w.admin, id, w.get(id).Revision)) })
		}
		return 0
	})
	w.tick()
	w.fake.FailWith(nil)
	w.tick()
	w.status(id, mailbox.StatusActive)
	if w.account("lena@" + mainDomain).Suspended {
		t.Fatal("the newer change was lost")
	}
}

// Scenario 7: no deletion before 30 days, and none without the confirmation.
func TestDeletionNeedsRetentionAndConfirmation(t *testing.T) {
	w := newWorld(t, 5)
	id := w.provisioned(uuid.NewString(), "mona", 10*day)
	w.clock.advance(10 * day)
	w.tick()
	w.clock.advance(30*day - time.Second)
	m := w.status(id, mailbox.StatusExpired)
	w.refused(w.core.ConfirmDelete(w.ctx(), w.admin, id, m.Revision), "retention_not_over")
	list, _, err := w.core.ListMailboxes(w.ctx(), core.MailboxFilter{AwaitingDeletion: true})
	if err != nil || len(list) != 0 {
		t.Fatalf("%d mailboxes await deletion too early, %v", len(list), err)
	}

	w.clock.advance(200 * day)
	w.tick()
	w.status(id, mailbox.StatusExpired)
	w.account(m.Email)
	list, _, err = w.core.ListMailboxes(w.ctx(), core.MailboxFilter{AwaitingDeletion: true})
	if err != nil || len(list) != 1 || list[0].ID != id {
		t.Fatalf("awaiting deletion: %v, %v", list, err)
	}
	if n := w.fake.Count("DELETE", "/"); n != 0 {
		t.Fatalf("%d deletions without a confirmation", n)
	}

	w.must(w.core.ConfirmDelete(w.ctx(), w.admin, id, w.get(id).Revision))
	w.tick()
	m = w.status(id, mailbox.StatusDeleted)
	if m.ReleasedAt == nil {
		t.Fatal("released_at is not set")
	}
	if _, ok := w.fake.UserByEmail(m.Email); ok {
		t.Fatal("the account still exists")
	}
	w.refused(w.core.ConfirmDelete(w.ctx(), w.admin, id, m.Revision), "invalid_state")
}

// Right before deleting, the account must still be the one of the record.
func TestDeletionHaltsWhenTheAccountDoesNotMatch(t *testing.T) {
	for name, tamper := range map[string]func(w *world, a fakegoogle.User){
		"renamed": func(w *world, a fakegoogle.User) {
			w.fake.Edit(a.ID, func(u *fakegoogle.User) { u.Email = "renamed@unmanaged.example.test" })
		},
		"recreated by hand": func(w *world, a fakegoogle.User) {
			w.fake.Remove(a.ID)
			w.fake.AddUser(fakegoogle.User{Email: a.Email, Password: "somebody else"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, 5)
			id := w.provisioned(uuid.NewString(), "nina", 90*day)
			w.must(w.core.Cancel(w.ctx(), w.admin, id, w.get(id).Revision))
			w.tick()
			w.clock.advance(30 * day)
			tamper(w, w.account("nina@"+mainDomain))
			w.must(w.core.ConfirmDelete(w.ctx(), w.admin, id, w.get(id).Revision))
			w.tick()
			w.clock.advance(day)
			w.tick()
			m := w.status(id, mailbox.StatusCancelled)
			if m.LastErrorCode != "ownership_mismatch" || m.ReleasedAt != nil {
				t.Fatalf("mailbox %+v", m)
			}
			if n := w.fake.Count("DELETE", "/"); n != 0 || len(w.fake.Users()) != 1 {
				t.Fatalf("%d deletions, %d accounts left", n, len(w.fake.Users()))
			}
			logs, _, err := w.core.ListAudit(w.ctx(), core.AuditFilter{Target: "mailbox:" + id, Action: "mailbox.delete"})
			if err != nil || len(logs) != 1 || logs[0].Result != "ownership_mismatch" {
				t.Fatalf("audit %v, %v", logs, err)
			}
		})
	}
}

// The deletion's answer is lost: the repetition sees the account is gone and frees the address.
func TestDeletionWithALostAnswer(t *testing.T) {
	w := newWorld(t, 5)
	id := w.provisioned(uuid.NewString(), "olga", 90*day)
	w.must(w.core.Cancel(w.ctx(), w.admin, id, w.get(id).Revision))
	w.tick()
	w.clock.advance(30 * day)
	w.must(w.core.ConfirmDelete(w.ctx(), w.admin, id, w.get(id).Revision))
	w.fake.DropResponse(func(r fakegoogle.Request) bool { return r.Method == http.MethodDelete })
	w.tick()
	w.status(id, mailbox.StatusCancelled)
	w.fake.DropResponse(nil)
	w.clock.advance(time.Hour)
	w.tick()
	w.status(id, mailbox.StatusDeleted)
}

// Scenario 8: closing the account stops the mailbox, detaches it, and deletes it after 30 days.
func TestClosingTheAccount(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.provisioned(user, "pete", 90*day)
	_, err := w.core.SetPassword(w.ctx(), user, id, "correct horse battery")
	w.must(err)
	other := w.provisioned(uuid.NewString(), "quinn", 90*day)

	w.fake.FailWith(func(fakegoogle.Request) int { return http.StatusServiceUnavailable })
	w.must(w.core.CloseAccount(w.ctx(), user)) // Google being down does not hold it up
	w.must(w.core.CloseAccount(w.ctx(), user))
	m := w.status(id, mailbox.StatusCancelled)
	if m.UserID != nil || m.GivenName != "" || m.Edges.Order.UserID != nil || m.Edges.Order.Status != order.StatusCancelled {
		t.Fatalf("still attached to the user: %+v %+v", m, m.Edges.Order)
	}
	for _, table := range []string{"orders", "mailboxes", "audit_logs", "mutation_receipts", "provider_jobs", "plans"} {
		var n int
		w.must(w.sql.QueryRowContext(w.ctx(), "SELECT count(*) FROM "+table+" t WHERE t::text LIKE '%'||$1||'%'", user).Scan(&n))
		if n != 0 {
			t.Errorf("%s still names the user in %d rows", table, n)
		}
	}
	w.tick()
	w.fake.FailWith(nil)
	w.clock.advance(time.Hour)
	w.tick()
	if !w.account(m.Email).Suspended {
		t.Fatal("the account is not suspended")
	}

	_, err = w.grantOn(w.plan(plan.KindMailbox, mainDomain), uuid.NewString(), "pete", 90*day)
	w.refused(err, "address_in_use")
	w.clock.advance(30*day - 2*time.Hour)
	w.tick()
	w.status(id, mailbox.StatusCancelled)
	w.clock.advance(2 * time.Hour)
	w.tick()
	w.status(id, mailbox.StatusDeleted)
	w.status(other, mailbox.StatusActive)

	// The address can be granted again and gets an account of its own.
	next := w.provisioned(uuid.NewString(), "pete", 10*day)
	if w.account(m.Email).Marker != next {
		t.Fatal("the new mailbox has no account of its own")
	}
}

// An account closed while its mailbox is being provisioned must not leave a usable account behind.
func TestClosingDuringProvisioning(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.grant(user, "rosa", 90*day)
	w.fake.FailWith(func(r fakegoogle.Request) int {
		if r.Method == http.MethodPost {
			w.must(w.core.CloseAccount(w.ctx(), user))
		}
		return 0
	})
	w.tick()
	w.fake.FailWith(nil)
	w.tick()
	m := w.status(id, mailbox.StatusCancelled)
	if acct := w.account(m.Email); !acct.Suspended || m.ProviderUserID != acct.ID {
		t.Fatalf("account %+v, mailbox %+v", acct, m)
	}
	w.clock.advance(31 * day)
	w.tick()
	w.status(id, mailbox.StatusDeleted)
	if len(w.fake.Users()) != 0 {
		t.Fatal("the account was not deleted")
	}
}

// Scenario 9: the limit of a domain.
func TestDomainLimit(t *testing.T) {
	w := newWorld(t, 2)
	p, q := w.plan(plan.KindMailbox, mainDomain), w.plan(plan.KindMailbox, otherDomain)
	first := w.provisioned(uuid.NewString(), "one", 10*day)
	orders := w.db.Order.Query().CountX(w.ctx())

	var wg sync.WaitGroup
	results := make([]error, 8)
	for i := range results {
		wg.Go(func() { _, results[i] = w.grantOn(p, uuid.NewString(), "race"+string(rune('a'+i)), 10*day) })
	}
	wg.Wait()
	won := 0
	for _, err := range results {
		if err == nil {
			won++
		} else {
			w.refused(err, "domain_full")
		}
	}
	if won != 1 {
		t.Fatalf("%d concurrent grants took the last place", won)
	}
	if n := w.db.Order.Query().CountX(w.ctx()); n != orders+1 {
		t.Fatalf("%d orders were left by refused grants", n-orders-1)
	}
	if _, err := w.grantOn(q, uuid.NewString(), "elsewhere", 10*day); err != nil {
		t.Fatalf("the other domain is affected: %v", err)
	}

	// Expired and cancelled mailboxes still hold their place; only the deletion frees it.
	w.clock.advance(10 * day)
	w.tick()
	_, err := w.grantOn(p, uuid.NewString(), "late", 10*day)
	w.refused(err, "domain_full")
	w.must(w.core.Cancel(w.ctx(), w.admin, first, w.get(first).Revision))
	_, err = w.grantOn(p, uuid.NewString(), "late", 10*day)
	w.refused(err, "domain_full")
	w.clock.advance(30 * day)
	w.must(w.core.ConfirmDelete(w.ctx(), w.admin, first, w.get(first).Revision))
	w.tick()
	w.status(first, mailbox.StatusDeleted)
	last, err := w.grantOn(p, uuid.NewString(), "late", 10*day)
	w.must(err)

	// A lower limit changes nothing for existing mailboxes and stops new ones.
	w.must(w.configure(mainDomain, func(in *core.HostedDomainInput) { in.MaxAccounts = 1 }))
	w.tick()
	w.status(last, mailbox.StatusActive)
	_, err = w.grantOn(p, uuid.NewString(), "later", 10*day)
	w.refused(err, "domain_full")
	usage, err := w.core.DomainUsage(w.ctx())
	if err != nil || usage[0].Used != 2 || usage[0].MaxAccounts != 1 || usage[1].Used != 1 {
		t.Fatalf("usage %+v, %v", usage, err)
	}
}

func TestGrantIsRepeatableAndChecked(t *testing.T) {
	w := newWorld(t, 5)
	p := w.plan(plan.KindMailbox, mainDomain)
	in := core.GrantInput{UserID: uuid.NewString(), PlanID: p.ID, LocalPart: "sam", ExpiresAt: w.clock.now().Add(10 * day)}
	var wg sync.WaitGroup
	ids, errs := make([]string, 6), make([]error, 6)
	for i := range ids {
		wg.Go(func() { ids[i], errs[i] = w.core.GrantMailbox(w.ctx(), w.admin, "grant-1", in) })
	}
	wg.Wait()
	for i := range ids {
		if errs[i] != nil || ids[i] != ids[0] {
			t.Fatalf("repetition %d: %q %v, first %q", i, ids[i], errs[i], ids[0])
		}
	}
	if n := w.db.Order.Query().CountX(w.ctx()); n != 1 {
		t.Fatalf("%d orders", n)
	}
	changed := in
	changed.LocalPart = "sam2"
	_, err := w.core.GrantMailbox(w.ctx(), w.admin, "grant-1", changed)
	w.refused(err, "mutation_reused")

	refuse := func(reason string, f func(*core.GrantInput)) {
		t.Helper()
		c := in
		c.LocalPart = "tina"
		f(&c)
		_, err := w.core.GrantMailbox(w.ctx(), w.admin, uuid.NewString(), c)
		w.refused(err, reason)
	}
	custom := w.plan(plan.KindCustomDomain, mainDomain)
	refuse("plan_kind_mismatch", func(c *core.GrantInput) { c.PlanID = custom.ID })
	refuse("plan_not_found", func(c *core.GrantInput) { c.PlanID = uuid.NewString() })
	refuse("invalid_user_id", func(c *core.GrantInput) { c.UserID = "someone" })
	refuse("address_in_use", func(c *core.GrantInput) { c.LocalPart = "SAM" })
	refuse("invalid_local_part", func(c *core.GrantInput) { c.LocalPart = "a@b" })
	refuse("invalid_local_part", func(c *core.GrantInput) { c.LocalPart = "a..b" })
	refuse("reserved_local_part", func(c *core.GrantInput) { c.LocalPart = "postmaster" })
	refuse("invalid_expiry", func(c *core.GrantInput) { c.ExpiresAt = w.clock.now() })
	stopped, err := w.core.UpdatePlan(w.ctx(), w.admin, p.ID, p.Revision, core.PlanInput{Name: "停用", Currency: "CNY", PriceMinor: 5, Active: false})
	w.must(err)
	if stopped.Active || stopped.Revision != p.Revision+1 {
		t.Fatalf("plan %+v", stopped)
	}
	refuse("plan_inactive", func(*core.GrantInput) {})
	if got := w.get(ids[0]).Edges.Order.PriceMinor; got != 1200 {
		t.Fatalf("a later price change reached an order: %d", got)
	}
}

// Every administrator change is on record, refused ones included, and no record holds an address.
func TestAuditTrail(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.provisioned(user, "uma", 90*day)
	_, err := w.core.SetPassword(w.ctx(), user, id, "correct horse battery")
	w.must(err)
	w.refused(w.core.Resume(w.ctx(), w.admin, id, w.get(id).Revision), "invalid_state")
	w.must(w.core.Suspend(w.ctx(), w.admin, id, w.get(id).Revision))
	logs, _, err := w.core.ListAudit(w.ctx(), core.AuditFilter{Target: "mailbox:" + id})
	w.must(err)
	var got []string
	for _, l := range logs {
		got = append(got, string(l.ActorKind)+" "+l.Action+" "+l.Result)
	}
	want := map[string]bool{"admin mailbox.grant ok": true, "system mailbox.provision ok": true, "user mailbox.set_password ok": true,
		"admin mailbox.resume invalid_state": true, "admin mailbox.suspend ok": true}
	for _, g := range got {
		delete(want, g)
	}
	if len(want) != 0 || len(got) != 5 {
		t.Fatalf("audit %v, missing %v", got, want)
	}
	for _, l := range w.db.AuditLog.Query().AllX(w.ctx()) {
		if strings.Contains(l.Target+l.Action+l.Result, "@") {
			t.Fatalf("an address is on record: %+v", l)
		}
	}
	// Pages follow each other without gaps or repetitions.
	seen := map[string]bool{}
	token := ""
	for {
		page, next, err := w.core.ListAudit(w.ctx(), core.AuditFilter{PageSize: 2, PageToken: token})
		w.must(err)
		for _, l := range page {
			if seen[l.ID] {
				t.Fatal("a record is on two pages")
			}
			seen[l.ID] = true
		}
		if token = next; token == "" {
			break
		}
	}
	if len(seen) != w.db.AuditLog.Query().CountX(w.ctx()) {
		t.Fatal("the pages miss records")
	}
	_, _, err = w.core.ListAudit(w.ctx(), core.AuditFilter{PageToken: "nonsense"})
	w.refused(err, "invalid_page_token")
}

// Scenario 14 at the core: the password is in no table.
func TestPasswordIsStoredNowhere(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.provisioned(user, "vera", 90*day)
	initial := w.account("vera@" + mainDomain).Password
	const chosen = "Sup3r-secret-phrase"
	_, err := w.core.SetPassword(w.ctx(), user, id, chosen)
	w.must(err)
	_, err = w.core.SetPassword(w.ctx(), user, id, "password") // refused by Workspace
	w.refused(err, "password_rejected")
	rows, err := w.sql.QueryContext(w.ctx(), "SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema()")
	w.must(err)
	var tables []string
	for rows.Next() {
		var n string
		w.must(rows.Scan(&n))
		tables = append(tables, n)
	}
	w.must(rows.Err())
	if len(tables) < 7 {
		t.Fatalf("only %v were searched", tables)
	}
	for _, table := range tables {
		for _, secret := range []string{initial, chosen} {
			var n int
			w.must(w.sql.QueryRowContext(w.ctx(), `SELECT count(*) FROM "`+table+`" t WHERE strpos(t::text, $1) > 0`, secret).Scan(&n))
			if n != 0 {
				t.Errorf("%s holds a password", table)
			}
		}
	}
}
