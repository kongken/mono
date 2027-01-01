package integration

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/mail/config"
	"github.com/kongken/mono/internal/mail/core"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/auditlog"
	"github.com/kongken/mono/internal/mail/ent/domain"
	"github.com/kongken/mono/internal/mail/ent/hosteddomain"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/plan"
	"github.com/kongken/mono/internal/mail/ent/purchase"
	"github.com/kongken/mono/internal/mail/ent/schema"
	"github.com/kongken/mono/internal/mail/fakegoogle"
	"github.com/kongken/mono/internal/mail/managed"
	"github.com/kongken/mono/internal/mail/provider"
)

const newDomain = "new.example.test"

// workspaceHas puts a verified domain into the fake Workspace.
func (w *world) workspaceHas(name string) {
	w.fake.AddDomain(name, fakegoogle.WorkspaceDomain{Verified: true})
}

func (w *world) host(name string, max int) error {
	_, err := w.core.CreateHostedDomain(w.ctx(), w.admin, uuid.NewString(), name, core.HostedDomainInput{AdminSubject: fakegoogle.AdminSubject, MaxAccounts: max})
	return err
}

func (w *world) hostNames() []string {
	w.t.Helper()
	list, err := w.core.HostedDomains(w.ctx())
	w.must(err)
	var out []string
	for _, d := range list {
		out = append(out, d.Domain)
	}
	return out
}

func disable(in *core.HostedDomainInput) { in.Enabled = false }
func enable(in *core.HostedDomainInput)  { in.Enabled = true }

// The configuration of the version before is taken over once. What an administrator does afterwards
// stays, whatever the configuration says at the next start.
func TestConfiguredDomainsAreImportedOnce(t *testing.T) {
	w := newWorld(t, 5)
	if got := w.hosted(mainDomain); !got.Enabled || got.MaxAccounts != 5 || got.AdminSubject != fakegoogle.AdminSubject {
		t.Fatalf("imported %+v", got)
	}
	w.must(w.configure(mainDomain, func(in *core.HostedDomainInput) { in.MaxAccounts = 7 }))
	w.must(w.core.RemoveHostedDomain(w.ctx(), w.admin, otherDomain, w.hosted(otherDomain).Revision))
	// Another domain, and an entry that would not be taken over, are both ignored now.
	w.cfg = append(w.cfg, config.Domain{Domain: newDomain, AdminSubject: fakegoogle.AdminSubject, MaxAccounts: 9}, config.Domain{Domain: "left over"})
	w.restart()
	if got := w.hostNames(); !slices.Equal(got, []string{mainDomain}) || w.hosted(mainDomain).MaxAccounts != 7 {
		t.Fatalf("after the restart %v, limit %d", got, w.hosted(mainDomain).MaxAccounts)
	}
	// Even when nothing is left that could tell.
	w.must(w.core.RemoveHostedDomain(w.ctx(), w.admin, mainDomain, w.hosted(mainDomain).Revision))
	w.restart()
	if got := w.hostNames(); got != nil {
		t.Fatalf("removed domains are back: %v", got)
	}
	if n := w.fake.Total(); n != 0 {
		t.Fatalf("the import asked Google %d times", n)
	}
	logs, err := w.db.AuditLog.Query().Where(auditlog.Action("hosted_domain.import")).All(w.ctx())
	if err != nil || len(logs) != 2 || logs[0].ActorKind != auditlog.ActorKindSystem || len(logs[0].Changes) != 3 {
		t.Fatalf("audit %v, %v", logs, err)
	}
}

// Several instances start at the same time on the database of the version before: rows that are only
// names, next to mailboxes and reservations, which count as before.
func TestImportKeepsUseAndRunsOnceForAllInstances(t *testing.T) {
	w := newWorld(t, 5)
	w.provisioned(uuid.NewString(), "kept", 90*day)
	w.buy(uuid.NewString(), newBox(w.forSale(mainDomain), "held", 1))
	w.db.Receipt.Delete().ExecX(w.ctx())
	w.db.AuditLog.Delete().ExecX(w.ctx())
	w.db.HostedDomain.Delete().ExecX(w.ctx())
	for _, name := range []string{mainDomain, "gone.example.test"} {
		if _, err := w.sql.ExecContext(w.ctx(), `INSERT INTO hosted_domains (name, created_at) VALUES ($1, now()) ON CONFLICT DO NOTHING`, name); err != nil {
			t.Fatalf("the version before cannot lock a domain any more: %v", err)
		}
	}
	if got := w.hostNames(); got != nil {
		t.Fatalf("a name alone is hosted: %v", got)
	}
	errs := make([]error, 6)
	var wg sync.WaitGroup
	for i := range errs {
		s := w.instance()
		wg.Go(func() { errs[i] = s.ImportDomains(w.ctx(), w.cfg) })
	}
	wg.Wait()
	w.must(errors.Join(errs...))
	if got := w.hostNames(); !slices.Equal(got, []string{mainDomain, otherDomain}) {
		t.Fatalf("imported %v", got)
	}
	if got := w.hosted(mainDomain); got.Used != 2 || got.Reserved != 1 || got.Revision != 2 {
		t.Fatalf("use after the import %+v", got)
	}
	if n := w.db.AuditLog.Query().Where(auditlog.Action("hosted_domain.import")).CountX(w.ctx()); n != 2 {
		t.Fatalf("%d domains were imported, want 2", n)
	}
}

// A list that cannot be taken over as a whole is not taken over in part, and the service says so. What the
// version before accepted as "no limit" is no reason.
func TestImportIsAllOrNothing(t *testing.T) {
	w := newWorld(t, 5)
	w.db.HostedDomain.Delete().ExecX(w.ctx())
	w.db.Receipt.Delete().ExecX(w.ctx())
	good := config.Domain{Domain: mainDomain, AdminSubject: fakegoogle.AdminSubject, MaxAccounts: 2_000_000_000}
	if err := w.core.ImportDomains(w.ctx(), []config.Domain{good, {Domain: otherDomain, AdminSubject: fakegoogle.AdminSubject}}); err == nil {
		t.Fatal("a domain without a limit was taken over")
	}
	if got := w.hostNames(); got != nil {
		t.Fatalf("hosted %v", got)
	}
	w.must(w.core.ImportDomains(w.ctx(), []config.Domain{good}))
	if got := w.hosted(mainDomain); got.MaxAccounts != config.MaxAccountsLimit {
		t.Fatalf("limit %d", got.MaxAccounts)
	}
}

// A database without any domain works, and the first one is added by an administrator. A configuration
// that turns up later does not add to it.
func TestTheFirstDomainCanBeAddedInTheConsole(t *testing.T) {
	w := newWorld(t, 5)
	w.db.HostedDomain.Delete().ExecX(w.ctx())
	w.db.Receipt.Delete().ExecX(w.ctx())
	w.cfg = nil
	w.restart()
	w.tick()
	if got, err := w.core.PlanDomains(w.ctx()); err != nil || len(got) != 0 {
		t.Fatalf("domains %v, %v", got, err)
	}
	w.must(w.host(mainDomain, 1))
	w.provisioned(uuid.NewString(), "first", 90*day)
	w.cfg = []config.Domain{{Domain: otherDomain, AdminSubject: fakegoogle.AdminSubject, MaxAccounts: 5}}
	w.restart()
	if got := w.hostNames(); !slices.Equal(got, []string{mainDomain}) {
		t.Fatalf("hosted %v", got)
	}
}

// Every domain is checked on its own: another one in the same Workspace proves nothing. A refusal
// leaves nothing behind, and the check changes nothing at Google.
func TestHostingIsCheckedWithGoogle(t *testing.T) {
	w := newWorld(t, 5)
	w.fake.AddDomain("unverified.example.test", fakegoogle.WorkspaceDomain{})
	w.workspaceHas(newDomain)
	ordinary := w.fake.AddUser(fakegoogle.User{Email: "ordinary@" + mainDomain})
	create := func(name, subject string) error {
		// Tokens are kept for an hour; a new process has none.
		_, err := w.instance().CreateHostedDomain(w.ctx(), w.admin, uuid.NewString(), name, core.HostedDomainInput{AdminSubject: subject, MaxAccounts: 3})
		return err
	}
	w.refused(create("absent.example.test", fakegoogle.AdminSubject), "domain_not_in_workspace")
	w.refused(create("sub."+newDomain, fakegoogle.AdminSubject), "domain_not_in_workspace")
	w.refused(create("unverified.example.test", fakegoogle.AdminSubject), "domain_not_verified")
	w.refused(create(newDomain, "nobody@"+newDomain), "admin_subject_not_found")
	w.refused(create(newDomain, ordinary.Email), "workspace_unauthorized")
	for _, scope := range []string{"admin.directory.domain", "admin.directory.user"} {
		w.fake.DenyScope("https://www.googleapis.com/auth/" + scope)
		w.refused(create(newDomain, fakegoogle.AdminSubject), "workspace_unauthorized")
		w.fake.AllowScope("https://www.googleapis.com/auth/" + scope)
	}
	w.fake.FailWith(func(fakegoogle.Request) int { return http.StatusServiceUnavailable })
	w.refused(create(newDomain, fakegoogle.AdminSubject), "workspace_unavailable")
	w.fake.FailWith(nil)
	if got := w.hostNames(); !slices.Equal(got, []string{mainDomain, otherDomain}) {
		t.Fatalf("hosted after refusals: %v", got)
	}
	w.must(create(newDomain, fakegoogle.AdminSubject))
	for _, r := range w.fake.Requests() {
		if r.Method != http.MethodGet {
			t.Fatalf("a check sent %s %s", r.Method, r.Path)
		}
	}
	if got := w.hosted(newDomain); !got.Enabled || got.MaxAccounts != 3 || got.Used != 0 {
		t.Fatalf("created %+v", got)
	}
	if _, err := w.grantOn(w.plan(plan.KindMailbox, newDomain), uuid.NewString(), "first", 90*day); err != nil {
		t.Fatal(err)
	}
	w.tick()
	w.account("first@" + newDomain)
}

func TestCreateHostedDomainIsRepeatableAndChecked(t *testing.T) {
	w := newWorld(t, 5)
	w.workspaceHas(newDomain)
	in := core.HostedDomainInput{AdminSubject: " Workspace-Admin@mail.example.test ", MaxAccounts: 3}
	errs := make([]error, 5)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = w.core.CreateHostedDomain(w.ctx(), w.admin, "host-1", " New.Example.Test. ", in)
		})
	}
	wg.Wait()
	w.must(errors.Join(errs...))
	if got := w.hosted(newDomain); got.AdminSubject != fakegoogle.AdminSubject || got.Revision != 2 {
		t.Fatalf("created %+v", got)
	}
	w.refused(w.host(newDomain, 3), "hosted_domain_exists")
	_, err := w.core.CreateHostedDomain(w.ctx(), w.admin, "host-1", newDomain, core.HostedDomainInput{AdminSubject: fakegoogle.AdminSubject, MaxAccounts: 4})
	w.refused(err, "mutation_reused")

	// A repetition answers with the domain as it is now, and says so when it is gone again.
	repeat := func() (core.HostedDomain, error) {
		return w.core.CreateHostedDomain(w.ctx(), w.admin, "host-1", newDomain, in)
	}
	w.must(w.configure(newDomain, func(in *core.HostedDomainInput) { in.MaxAccounts = 8 }))
	if got, err := repeat(); err != nil || got.MaxAccounts != 8 {
		t.Fatalf("repetition %+v, %v", got, err)
	}
	w.must(w.core.RemoveHostedDomain(w.ctx(), w.admin, newDomain, w.hosted(newDomain).Revision))
	_, err = repeat()
	w.refused(err, "hosted_domain_removed")

	before := w.fake.Total()
	for _, c := range []struct {
		reason, name, subject string
		max                   int
	}{
		{"invalid_domain", "localhost", fakegoogle.AdminSubject, 1}, {"invalid_domain", "*.example.test", fakegoogle.AdminSubject, 1}, {"invalid_domain", "someone@mail.example.test", fakegoogle.AdminSubject, 1},
		{"invalid_admin_subject", "x.example.test", "admin", 1}, {"invalid_admin_subject", "x.example.test", "a b@mail.example.test", 1}, {"invalid_admin_subject", "x.example.test", "", 1},
		{"invalid_max_accounts", "x.example.test", fakegoogle.AdminSubject, 0}, {"invalid_max_accounts", "x.example.test", fakegoogle.AdminSubject, -1}, {"invalid_max_accounts", "x.example.test", fakegoogle.AdminSubject, config.MaxAccountsLimit + 1},
	} {
		_, err := w.core.CreateHostedDomain(w.ctx(), w.admin, uuid.NewString(), c.name, core.HostedDomainInput{AdminSubject: c.subject, MaxAccounts: c.max})
		w.refused(err, c.reason)
	}
	// What a user has is not for the operator to host, nor what contains it or lies under it.
	w.activeDomain(uuid.NewString(), "a."+own, 90*day)
	spent := w.fake.Total()
	for _, name := range []string{"a." + own, own, "b.a." + own} {
		w.refused(w.host(name, 1), "hosted_domain_overlap")
	}
	if n := w.fake.Total() - spent; n != 0 || spent == before {
		t.Fatalf("%d requests for refused names", n)
	}
	for _, l := range w.db.AuditLog.Query().AllX(w.ctx()) {
		if strings.Contains(l.Target, "@") {
			t.Fatalf("the audit names an address: %s", l.Target)
		}
	}
}

// Granting a custom domain and hosting the same name at the same moment: only one of the two happens.
func TestHostingAndGrantingTheSameName(t *testing.T) {
	w := newWorld(t, 5)
	p := w.plan(plan.KindCustomDomain, mainDomain)
	for i := range 8 {
		name := string(rune('a'+i)) + "." + newDomain
		w.workspaceHas(name)
		var hosted, granted error
		var wg sync.WaitGroup
		wg.Go(func() { hosted = w.host(name, 1) })
		wg.Go(func() {
			_, granted = w.core.GrantDomain(w.ctx(), w.admin, uuid.NewString(), core.GrantDomainInput{UserID: uuid.NewString(), PlanID: p.ID, Name: name, ExpiresAt: w.clock.now().Add(90 * day)})
		})
		wg.Wait()
		if (hosted == nil) == (granted == nil) {
			t.Fatalf("%s: hosting %v, granting %v", name, hosted, granted)
		}
	}
}

// A disabled domain takes nothing new, and nothing that exists notices.
func TestDisabledDomainOnlyStopsWhatIsNew(t *testing.T) {
	w := newWorld(t, 6)
	pl := w.forSale(mainDomain)
	user := uuid.NewString()
	_, box := w.bought(user, "renews", 1)
	customOwner := uuid.NewString()
	custom := w.activeDomain(customOwner, own, 90*day)
	reserved, late := w.buy(uuid.NewString(), newBox(pl, "reserved", 1)), w.buy(uuid.NewString(), newBox(pl, "late", 1))
	customPlan := w.plan(plan.KindCustomDomain, mainDomain)
	w.must(w.configure(mainDomain, disable))

	_, err := w.grantOn(pl, uuid.NewString(), "granted", 90*day)
	w.refused(err, "hosted_domain_disabled")
	_, err = w.core.CreatePurchase(w.ctx(), uuid.NewString(), uuid.NewString(), newBox(pl, "bought", 1))
	w.refused(err, "plan_not_for_sale")
	_, err = w.core.GrantDomain(w.ctx(), w.admin, uuid.NewString(), core.GrantDomainInput{UserID: user, PlanID: customPlan.ID, Name: "second.example.test", ExpiresAt: w.clock.now().Add(90 * day)})
	w.refused(err, "hosted_domain_disabled")
	_, err = w.core.CreatePlan(w.ctx(), w.admin, uuid.NewString(), core.PlanInput{Kind: plan.KindMailbox, Name: "x", Domain: mainDomain, Currency: "CNY"})
	w.refused(err, "hosted_domain_disabled")
	// The same answer for an address somebody has, and while Google is down: it is not asked at all.
	w.fake.AddUser(fakegoogle.User{Email: "taken@" + mainDomain})
	w.fake.FailWith(func(fakegoogle.Request) int { return http.StatusServiceUnavailable })
	_, err = w.core.CreatePurchase(w.ctx(), uuid.NewString(), uuid.NewString(), newBox(pl, "taken", 1))
	w.refused(err, "plan_not_for_sale")
	w.fake.FailWith(nil)
	if offers, err := w.core.Offers(w.ctx()); err != nil || len(offers) != 0 {
		t.Fatalf("offers on a disabled domain: %v, %v", offers, err)
	}
	if got, err := w.core.PlanDomains(w.ctx()); err != nil || !slices.Equal(got, []string{otherDomain}) {
		t.Fatalf("plans may use %v, %v", got, err)
	}

	// What was sold goes on: a place that is held, more years, the owner's password, a mailbox on the
	// custom domain, and the work of administrators.
	w.settle(reserved, core.PaymentPaid, core.Deferred, "")
	w.tick()
	w.settle(reserved, core.PaymentPaid, core.Delivered, "")
	w.settle(w.buy(user, renewal(box, 1)), core.PaymentPaid, core.Delivered, "")
	_, err = w.core.SetPassword(w.ctx(), user, box, "correct horse battery")
	w.must(err)
	w.box(customOwner, custom, "more")
	w.must(w.core.Suspend(w.ctx(), w.admin, box, w.get(box).Revision))
	w.tick()
	w.must(w.core.Resume(w.ctx(), w.admin, box, w.get(box).Revision))
	w.tick()
	if w.account("renews@" + mainDomain).Suspended {
		t.Fatal("the mailbox was not resumed at Google")
	}

	// A payment after the reservation ended asks for a new place, and gets its money back.
	w.clock.advance(core.ReservationTime)
	w.settle(late, core.PaymentPaid, core.Rejected, "hosted_domain_disabled")
	w.want(late, purchase.StatusRejected, "hosted_domain_disabled")

	w.must(w.configure(mainDomain, enable))
	_, err = w.grantOn(pl, uuid.NewString(), "granted", 90*day)
	w.must(err)
}

// Google is asked when another administrator is to be used and when a domain is enabled again, and not
// otherwise: a domain can be stopped while Google is down.
func TestUpdatingAHostedDomain(t *testing.T) {
	w := newWorld(t, 5)
	old := w.hosted(mainDomain)
	w.fake.FailWith(func(fakegoogle.Request) int { return http.StatusServiceUnavailable })
	w.must(w.configure(mainDomain, func(in *core.HostedDomainInput) { in.Enabled, in.MaxAccounts = false, 2 }))
	if n := w.fake.Total(); n != 0 {
		t.Fatalf("disabling asked Google %d times", n)
	}
	w.refused(w.configure(mainDomain, enable), "workspace_unavailable")
	const second = "second-admin@" + mainDomain
	w.fake.FailWith(nil)
	w.refused(w.configure(mainDomain, func(in *core.HostedDomainInput) { in.AdminSubject = second }), "admin_subject_not_found")
	if got := w.hosted(mainDomain); got.Enabled || got.AdminSubject != fakegoogle.AdminSubject || got.MaxAccounts != 2 || got.Revision != old.Revision+1 {
		t.Fatalf("after refusals %+v", got)
	}
	w.fake.AddAdmin(second)
	w.must(w.configure(mainDomain, func(in *core.HostedDomainInput) { in.AdminSubject, in.Enabled = second, true }))
	w.provisioned(uuid.NewString(), "by-second", 90*day)
	if r := w.fake.Requests(); r[len(r)-1].Subject != second {
		t.Fatalf("Google was called as %s", r[len(r)-1].Subject)
	}

	// Nobody overwrites what somebody else changed, and saving nothing new is no change.
	_, err := w.core.UpdateHostedDomain(w.ctx(), w.admin, mainDomain, old.Revision, core.HostedDomainInput{AdminSubject: second, MaxAccounts: 9, Enabled: true})
	w.refused(err, "revision_conflict")
	w.refused(w.core.RemoveHostedDomain(w.ctx(), w.admin, otherDomain, 99), "revision_conflict")
	now := w.hosted(mainDomain).Revision
	w.must(w.configure(mainDomain, func(*core.HostedDomainInput) {}))
	if got := w.hosted(mainDomain).Revision; got != now {
		t.Fatalf("revision %d after saving nothing, was %d", got, now)
	}
	for _, name := range []string{"unknown.example.test", "", "MAIL.example.test"} {
		_, err = w.core.UpdateHostedDomain(w.ctx(), w.admin, name, 1, core.HostedDomainInput{AdminSubject: second, MaxAccounts: 9})
		w.refused(err, "not_found")
		w.refused(w.core.RemoveHostedDomain(w.ctx(), w.admin, name, 1), "not_found")
	}
}

// Two instances grant and sell at the same time while an administrator lowers the limit: the limit
// that counts is the one at the moment of each grant, on every instance at once.
func TestLimitHoldsAcrossInstances(t *testing.T) {
	const max = 6
	w := newWorld(t, max)
	pl := w.forSale(mainDomain)
	instances := []*core.Service{w.core, w.instance(), w.instance()}
	var mu sync.Mutex
	taken := 0
	var wg sync.WaitGroup
	for i := range 18 {
		s, local := instances[i%3], "box"+string(rune('a'+i))
		wg.Go(func() {
			var err error
			if i%2 == 0 {
				_, err = s.GrantMailbox(w.ctx(), w.admin, uuid.NewString(), core.GrantInput{UserID: uuid.NewString(), PlanID: pl.ID, LocalPart: local, ExpiresAt: w.clock.now().Add(90 * day)})
			} else {
				_, err = s.CreatePurchase(w.ctx(), uuid.NewString(), uuid.NewString(), newBox(pl, local, 1))
			}
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				taken++
			} else if core.ReasonOf(err) != "domain_full" {
				t.Errorf("%s: %v", local, err)
			}
		})
	}
	wg.Wait()
	if got := w.hosted(mainDomain); taken != max || got.Used != max {
		t.Fatalf("%d of %d places were given away, %d are used", taken, max, got.Used)
	}
	grant := func(s *core.Service) error {
		_, err := s.GrantMailbox(w.ctx(), w.admin, uuid.NewString(), core.GrantInput{UserID: uuid.NewString(), PlanID: pl.ID, LocalPart: "x" + uuid.NewString()[:8], ExpiresAt: w.clock.now().Add(90 * day)})
		return err
	}
	for i, limit := range []int{max + 1, max - 2, max + 2} {
		w.must(w.configure(mainDomain, func(in *core.HostedDomainInput) { in.MaxAccounts = limit }))
		err := grant(instances[1+i%2])
		if limit > max {
			w.must(err)
		} else {
			w.refused(err, "domain_full")
		}
	}
	w.must(w.configure(mainDomain, disable))
	w.refused(grant(instances[2]), "hosted_domain_disabled")
}

// locking holds the row of the main domain, starts work that has to wait for it, and runs meanwhile in
// the transaction that holds it, which is then committed. It returns what became of the work.
func (w *world) locking(work func() error, meanwhile func(tx *sql.Tx)) error {
	w.t.Helper()
	tx, err := w.sql.BeginTx(w.ctx(), nil)
	w.must(err)
	defer tx.Rollback()
	_, err = tx.ExecContext(w.ctx(), `SELECT 1 FROM hosted_domains WHERE name = $1 FOR UPDATE`, mainDomain)
	w.must(err)
	done := make(chan error, 1)
	go func() { done <- work() }()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		var waiting int
		w.must(tx.QueryRowContext(w.ctx(), `SELECT count(*) FROM pg_locks WHERE NOT granted AND pg_backend_pid() = ANY(pg_blocking_pids(pid))`).Scan(&waiting))
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			w.t.Fatal("the work does not wait for the lock of the domain")
		}
	}
	meanwhile(tx)
	w.must(tx.Commit())
	return <-done
}

// A grant and a purchase that began before an administrator changed the domain are held against what it
// is when their turn comes.
func TestSettingsAreReadUnderTheLock(t *testing.T) {
	w := newWorld(t, 5)
	pl := w.forSale(mainDomain)
	w.provisioned(uuid.NewString(), "there", 90*day)
	grant := func() error { _, err := w.grantOn(pl, uuid.NewString(), "granted", 90*day); return err }
	buy := func() error {
		_, err := w.core.CreatePurchase(w.ctx(), uuid.NewString(), uuid.NewString(), newBox(pl, "bought", 1))
		return err
	}
	set := func(change string) func(*sql.Tx) {
		return func(tx *sql.Tx) {
			_, err := tx.ExecContext(w.ctx(), `UPDATE hosted_domains SET `+change+` WHERE name = $1`, mainDomain)
			w.must(err)
		}
	}
	w.refused(w.locking(grant, set(`max_accounts = 1`)), "domain_full")
	w.must(w.configure(mainDomain, func(in *core.HostedDomainInput) { in.MaxAccounts = 5 }))
	w.refused(w.locking(buy, set(`max_accounts = 1`)), "domain_full")
	w.refused(w.locking(grant, set(`max_accounts = 5, status = 'disabled'`)), "hosted_domain_disabled")
	w.must(w.configure(mainDomain, enable))
	w.refused(w.locking(buy, set(`status = 'disabled'`)), "plan_not_for_sale")
	if got := w.hosted(mainDomain); got.Used != 1 {
		t.Fatalf("%d places are used", got.Used)
	}
}

// A settlement holds the domain and then checks the plan as a foreign key of the order. Bringing the
// plan back takes them the other way round, and must not wait for it while it stands in its way.
func TestReactivatingAPlanLetsASettlementThrough(t *testing.T) {
	w := newWorld(t, 5)
	p := w.plan(plan.KindMailbox, mainDomain)
	p = w.edit(p, func(in *core.PlanInput) { in.Active = false })
	w.must(w.locking(func() error {
		_, err := w.core.UpdatePlan(w.ctx(), w.admin, p.ID, p.Revision, core.PlanInput{Name: p.Name, Currency: p.Currency, Active: true})
		return err
	}, func(tx *sql.Tx) {
		if _, err := tx.ExecContext(w.ctx(), `SELECT 1 FROM plans WHERE id = $1 FOR KEY SHARE NOWAIT`, p.ID); err != nil {
			t.Fatalf("an order on the plan would have to wait: %v", err)
		}
	}))
}

// Whatever still depends on a domain keeps it. Removing it then touches nothing at Google, and the
// domain can be added again.
func TestRemovalWaitsForEverythingThatDepends(t *testing.T) {
	w := newWorld(t, 5)
	remove := func() error {
		return w.core.RemoveHostedDomain(w.ctx(), w.admin, mainDomain, w.hosted(mainDomain).Revision)
	}
	blocked := func(what string, check func(core.HostedDomain) bool) {
		t.Helper()
		w.refused(remove(), "hosted_domain_in_use")
		if got := w.hosted(mainDomain); !check(got) {
			t.Fatalf("%s should keep the domain: %+v", what, got)
		}
	}
	retire := func(p *ent.Plan) { w.edit(p, func(in *core.PlanInput) { in.Active = false }) }

	sale := w.forSale(mainDomain)
	blocked("a plan", func(d core.HostedDomain) bool { return d.ActivePlans == 1 && d.Used == 0 })
	unpaid := w.buy(uuid.NewString(), newBox(sale, "unpaid", 1))
	retire(w.db.Plan.GetX(w.ctx(), sale.ID))
	blocked("a reservation", func(d core.HostedDomain) bool { return d.ActivePlans == 0 && d.Reserved == 1 && d.Used == 1 })
	w.clock.advance(core.ReservationTime)
	w.tick()

	boxPlan := w.plan(plan.KindMailbox, mainDomain)
	box, err := w.grantOn(boxPlan, uuid.NewString(), "box", 90*day)
	w.must(err)
	w.tick()
	retire(boxPlan)
	blocked("a mailbox", func(d core.HostedDomain) bool { return d.Used == 1 && d.Reserved == 0 && d.ActiveOrders == 1 })
	w.must(w.core.Cancel(w.ctx(), w.admin, box, w.get(box).Revision))
	w.tick()
	blocked("a cancelled mailbox", func(d core.HostedDomain) bool { return d.Used == 1 && d.ActiveOrders == 0 })
	w.clock.advance(31 * day)
	w.must(w.core.ConfirmDelete(w.ctx(), w.admin, box, w.get(box).Revision))
	w.tick()
	w.status(box, mailbox.StatusDeleted)

	custom := w.activeDomain(uuid.NewString(), own, 90*day)
	for _, p := range w.db.Plan.Query().Where(plan.Active(true)).AllX(w.ctx()) {
		retire(p)
	}
	blocked("a custom domain", func(d core.HostedDomain) bool { return d.CustomDomains == 1 && d.Used == 0 })
	w.must(w.core.CancelDomain(w.ctx(), w.admin, custom, w.domain(custom, domain.StatusActive).Revision))
	w.tick()
	blocked("a cancelled custom domain", func(d core.HostedDomain) bool { return d.CustomDomains == 1 && d.ActiveOrders == 0 })
	w.clock.advance(31 * day)
	w.must(w.core.ConfirmDeleteDomain(w.ctx(), w.admin, custom, w.domain(custom, domain.StatusCancelled).Revision))
	w.tick()
	w.domain(custom, domain.StatusDeleted)

	stranger := w.fake.AddUser(fakegoogle.User{Email: "stranger@" + mainDomain})
	before, accounts := w.fake.Total(), len(w.fake.Users())
	revision := w.hosted(mainDomain).Revision
	w.must(remove())
	if n := w.fake.Total(); n != before || len(w.fake.Users()) != accounts {
		t.Fatalf("removing the domain sent %d requests, %d accounts are left of %d", n-before, len(w.fake.Users()), accounts)
	}
	if _, ok := w.fake.Domain(mainDomain); !ok {
		t.Fatal("the domain is gone from the Workspace")
	}
	row := w.db.HostedDomain.GetX(w.ctx(), mainDomain)
	if row.Status != hosteddomain.StatusUnmanaged || row.AdminSubject != "" || row.MaxAccounts != 0 {
		t.Fatalf("the settings are still there: %+v", row)
	}
	// Nothing brings it back by the side door, and a payment that arrives now goes back.
	w.settle(unpaid, core.PaymentPaid, core.Rejected, "domain_not_configured")
	p := w.db.Plan.GetX(w.ctx(), boxPlan.ID)
	_, err = w.core.UpdatePlan(w.ctx(), w.admin, p.ID, p.Revision, core.PlanInput{Name: p.Name, Currency: p.Currency, Active: true})
	w.refused(err, "domain_not_configured")
	_, err = w.core.UpdatePlan(w.ctx(), w.admin, p.ID, p.Revision, core.PlanInput{Name: "改名", Currency: p.Currency})
	w.must(err)
	_, err = w.grantOn(p, uuid.NewString(), "again", 90*day)
	w.refused(err, "plan_inactive")

	w.must(w.host(mainDomain, 2))
	if got := w.hosted(mainDomain); got.Revision <= revision || got.Used != 0 || got.MaxAccounts != 2 {
		t.Fatalf("added again %+v, was at revision %d", got, revision)
	}
	if _, ok := w.fake.UserByEmail(stranger.Email); !ok {
		t.Fatal("an account that is not ours disappeared")
	}
}

// Removing a domain while something new is made on it: the two never both succeed.
func TestRemovalAndNewWorkExcludeEachOther(t *testing.T) {
	w := newWorld(t, 5)
	boxes, customs := w.plan(plan.KindMailbox, mainDomain), w.plan(plan.KindCustomDomain, mainDomain)
	for i, work := range []func(name string) error{
		func(string) error {
			_, err := w.core.CreatePlan(w.ctx(), w.admin, uuid.NewString(), core.PlanInput{Kind: plan.KindMailbox, Name: "x", Domain: mainDomain, Currency: "CNY"})
			return err
		},
		func(string) error {
			p := w.db.Plan.GetX(w.ctx(), boxes.ID)
			_, err := w.core.UpdatePlan(w.ctx(), w.admin, p.ID, p.Revision, core.PlanInput{Name: "x", Currency: "CNY", Active: true})
			return err
		},
		func(name string) error { _, err := w.grantOn(boxes, uuid.NewString(), name, 90*day); return err },
		func(name string) error {
			_, err := w.core.GrantDomain(w.ctx(), w.admin, uuid.NewString(), core.GrantDomainInput{UserID: uuid.NewString(), PlanID: customs.ID, Name: name + ".example.org", ExpiresAt: w.clock.now().Add(90 * day)})
			return err
		},
	} {
		for round := range 6 {
			w.db.ProviderJob.Delete().ExecX(w.ctx())
			w.db.Mailbox.Delete().ExecX(w.ctx())
			w.db.Domain.Delete().ExecX(w.ctx())
			w.db.Order.Delete().ExecX(w.ctx())
			w.db.Plan.Delete().Where(plan.IDNotIn(boxes.ID, customs.ID)).ExecX(w.ctx())
			w.db.Plan.Update().SetActive(false).ExecX(w.ctx())
			if !slices.Contains(w.hostNames(), mainDomain) {
				w.must(w.host(mainDomain, 5))
			}
			if i >= 2 {
				// Granting needs an active plan, which alone keeps the domain. Somebody stops it in between.
				w.db.Plan.Update().Where(plan.ID([]string{boxes.ID, customs.ID}[i-2])).SetActive(true).ExecX(w.ctx())
			}
			revision := w.hosted(mainDomain).Revision
			var worked, removed error
			var wg sync.WaitGroup
			wg.Go(func() { worked = work("n" + string(rune('a'+round))) })
			wg.Go(func() {
				if i >= 2 {
					w.db.Plan.Update().SetActive(false).ExecX(w.ctx())
				}
				removed = w.core.RemoveHostedDomain(w.ctx(), w.admin, mainDomain, revision)
			})
			wg.Wait()
			if worked == nil && removed == nil || worked != nil && removed != nil {
				t.Fatalf("case %d: the work says %v, the removal %v", i, worked, removed)
			}
		}
	}
}

// The same for what users pay for. A payment that arrives after its reservation ended needs the domain
// like something new; one that arrives in time keeps its place, whatever the administrator tries.
func TestRemovalAndPurchasesExcludeEachOther(t *testing.T) {
	w := newWorld(t, 5)
	p := w.forSale(mainDomain)
	stop := func() { w.db.Plan.Update().SetActive(false).ExecX(w.ctx()) }
	pay := func(bought *ent.Purchase) bool {
		outcome, reason, err := w.core.SettlePurchase(w.ctx(), result(bought, core.PaymentPaid))
		if err != nil || outcome == core.Rejected && reason != "domain_not_configured" {
			t.Errorf("settling: %s (%s), %v", outcome, reason, err)
		}
		return outcome != core.Rejected
	}
	for _, kind := range []string{"purchase", "late payment", "payment in time"} {
		for round := range 10 {
			w.db.ProviderJob.Delete().ExecX(w.ctx())
			w.db.Mailbox.Delete().ExecX(w.ctx())
			w.db.Purchase.Delete().ExecX(w.ctx())
			w.db.Order.Delete().ExecX(w.ctx())
			if !slices.Contains(w.hostNames(), mainDomain) {
				w.must(w.host(mainDomain, 5))
			}
			w.db.Plan.Update().SetActive(true).ExecX(w.ctx())
			in := newBox(p, "n"+string(rune('a'+round)), 1)
			// Buying needs an active plan, which alone keeps the domain. Somebody stops it in between.
			work, before := func() bool {
				_, err := w.core.CreatePurchase(w.ctx(), uuid.NewString(), uuid.NewString(), in)
				return err == nil
			}, stop
			if kind != "purchase" {
				bought := w.buy(uuid.NewString(), in)
				stop()
				if kind == "late payment" {
					w.clock.advance(2 * day)
				}
				work, before = func() bool { return pay(bought) }, func() {}
			}
			revision := w.hosted(mainDomain).Revision
			var worked bool
			var removed error
			var wg sync.WaitGroup
			wg.Go(func() { worked = work() })
			wg.Go(func() {
				time.Sleep(time.Duration(round) * time.Millisecond / 2) // either one comes first now and then
				before()
				removed = w.core.RemoveHostedDomain(w.ctx(), w.admin, mainDomain, revision)
			})
			wg.Wait()
			if worked == (removed == nil) || kind == "payment in time" && !worked {
				t.Fatalf("%s: it worked: %v, the removal says %v", kind, worked, removed)
			}
		}
	}
}

// Who, when, what it was and what it is now; an administrator's address is shortened.
func TestHostedDomainChangesAreAudited(t *testing.T) {
	w := newWorld(t, 5)
	w.workspaceHas(newDomain)
	w.fake.AddAdmin("second@" + newDomain)
	start := w.clock.now()
	w.must(w.host(newDomain, 3))
	w.clock.advance(time.Hour)
	w.must(w.configure(newDomain, func(in *core.HostedDomainInput) { in.MaxAccounts, in.AdminSubject = 4, "second@"+newDomain }))
	w.clock.advance(time.Hour)
	w.must(w.configure(newDomain, disable))
	w.clock.advance(time.Hour)
	w.refused(w.core.RemoveHostedDomain(w.ctx(), w.admin, newDomain, 1), "revision_conflict")
	w.clock.advance(time.Hour)
	w.must(w.core.RemoveHostedDomain(w.ctx(), w.admin, newDomain, w.hosted(newDomain).Revision))
	logs, _, err := w.core.ListAudit(w.ctx(), core.AuditFilter{Target: "hosted_domain:" + newDomain})
	w.must(err)
	slices.Reverse(logs)
	change := func(field, before, after string) schema.AuditChange {
		return schema.AuditChange{Field: field, Before: before, After: after}
	}
	const first, second = "w***@mail.example.test", "s***@new.example.test"
	want := []struct {
		action, result string
		changes        []schema.AuditChange
	}{
		{"hosted_domain.create", "ok", []schema.AuditChange{change("status", "unmanaged", "enabled"), change("admin_subject", "", first), change("max_accounts", "0", "3")}},
		{"hosted_domain.update", "ok", []schema.AuditChange{change("admin_subject", first, second), change("max_accounts", "3", "4")}},
		{"hosted_domain.update", "ok", []schema.AuditChange{change("status", "enabled", "disabled")}},
		{"hosted_domain.remove", "revision_conflict", nil},
		{"hosted_domain.remove", "ok", []schema.AuditChange{change("status", "disabled", "unmanaged"), change("admin_subject", second, ""), change("max_accounts", "4", "0")}},
	}
	if len(logs) != len(want) {
		t.Fatalf("%d records, want %d", len(logs), len(want))
	}
	for i, l := range logs {
		x := want[i]
		if l.Action != x.action || l.Result != x.result || !slices.Equal(l.Changes, x.changes) || l.ActorID != w.admin.ID || l.ActorKind != auditlog.ActorKindAdmin || !l.CreatedAt.Equal(start.Add(time.Duration(i)*time.Hour)) {
			t.Errorf("record %d is %+v, want %+v", i, l, x)
		}
	}
}

// A database that does not answer says nothing about a domain: the work is repeated, not given up.
func TestLookupFailureIsTemporary(t *testing.T) {
	w := newWorld(t, 5)
	d := managed.New(managed.DB{Client: w.db})
	canceled, cancel := context.WithCancel(w.ctx())
	cancel()
	_, err := d.Authorize(canceled, mainDomain)
	_, whole := d.AuthorizeDomain(canceled, own)
	if !errors.Is(err, provider.ErrTemporary) || !errors.Is(whole, provider.ErrTemporary) {
		t.Fatalf("Authorize = %v, AuthorizeDomain = %v", err, whole)
	}
	if admin, err := d.Authorize(w.ctx(), mainDomain); err != nil || admin != fakegoogle.AdminSubject {
		t.Fatalf("Authorize = %q, %v", admin, err)
	}
}
