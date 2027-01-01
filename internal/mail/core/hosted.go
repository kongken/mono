package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/kongken/mono/internal/mail/config"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/domain"
	"github.com/kongken/mono/internal/mail/ent/hosteddomain"
	"github.com/kongken/mono/internal/mail/ent/order"
	"github.com/kongken/mono/internal/mail/ent/plan"
	"github.com/kongken/mono/internal/mail/ent/schema"
	"github.com/kongken/mono/internal/mail/provider"
	"google.golang.org/grpc/codes"
)

var (
	errHostExists  = refuse(codes.AlreadyExists, "hosted_domain_exists", "the mail domain is hosted already")
	errHostGone    = refuse(codes.FailedPrecondition, "hosted_domain_removed", "this request added the domain, which was removed since")
	errHostOverlap = refuse(codes.FailedPrecondition, "hosted_domain_overlap", "the domain is, contains or lies under a custom domain of a user")

	errNotInWorkspace   = refuse(codes.FailedPrecondition, "domain_not_in_workspace", "the Workspace of this administrator does not have the domain")
	errNotVerified      = refuse(codes.FailedPrecondition, "domain_not_verified", "the domain is not verified in its Workspace")
	errNoAdminSubject   = refuse(codes.FailedPrecondition, "admin_subject_not_found", "there is no active account with the administrator's address")
	errWorkspaceDown    = refuse(codes.Unavailable, "workspace_unavailable", "Google did not answer; nothing was changed")
	errWorkspaceRefuses = refuse(codes.FailedPrecondition, "workspace_unauthorized", "the Workspace has not authorized the service account, or the account is no administrator")
)

// hostTarget names a hosted domain in the audit trail. What is no domain name is left out: it is
// whatever somebody typed, perhaps an address.
func hostTarget(name string) string {
	if !config.ValidDomain(name) {
		return ""
	}
	return "hosted_domain:" + name
}

// Usage is how full a hosted mail domain is. Reserved is the part of Used that unpaid purchases hold.
type Usage struct {
	Domain      string
	Enabled     bool
	Used        int
	Reserved    int
	MaxAccounts int
}

// HostedDomain is a mail domain with its settings and everything that depends on it.
type HostedDomain struct {
	Usage
	AdminSubject string
	Revision     int64
	// ActivePlans, ActiveOrders and CustomDomains keep the domain from being removed, like Used does.
	ActivePlans   int
	ActiveOrders  int
	CustomDomains int
}

// HostedDomainInput are the settings an administrator chooses.
type HostedDomainInput struct {
	AdminSubject string
	MaxAccounts  int
	Enabled      bool
}

func (in *HostedDomainInput) check() error {
	var ok bool
	if in.AdminSubject, ok = config.AdminSubject(in.AdminSubject); !ok {
		return invalid("invalid_admin_subject", "admin_subject must be the address of a Workspace administrator")
	}
	if in.MaxAccounts < 1 || in.MaxAccounts > config.MaxAccountsLimit {
		return invalid("invalid_max_accounts", "max_accounts must be between 1 and 1000000")
	}
	return nil
}

func (in *HostedDomainInput) status() hosteddomain.Status {
	if in.Enabled {
		return hosteddomain.StatusEnabled
	}
	return hosteddomain.StatusDisabled
}

// hosts lists the hosted domains by name.
func (s *Service) hosts(ctx context.Context) ([]*ent.HostedDomain, error) {
	return s.db.HostedDomain.Query().Where(hosteddomain.StatusNEQ(hosteddomain.StatusUnmanaged)).Order(ent.Asc(hosteddomain.FieldID)).All(ctx)
}

func (s *Service) usage(ctx context.Context, c *ent.Client, d *ent.HostedDomain) (Usage, error) {
	u := Usage{Domain: d.ID, Enabled: d.Status == hosteddomain.StatusEnabled, MaxAccounts: d.MaxAccounts}
	n, err := occupied(ctx, c.Mailbox, d.ID)
	if err != nil {
		return u, err
	}
	u.Reserved, err = s.reserved(ctx, c.Purchase, d.ID, "")
	u.Used = n + u.Reserved
	return u, err
}

// DomainUsage tells how full every hosted domain is.
func (s *Service) DomainUsage(ctx context.Context) ([]Usage, error) {
	list, err := s.hosts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Usage, len(list))
	for i, d := range list {
		if out[i], err = s.usage(ctx, s.db, d); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// PlanDomains lists the names a new plan can use.
func (s *Service) PlanDomains(ctx context.Context) ([]string, error) {
	return s.db.HostedDomain.Query().Where(hosteddomain.StatusEQ(hosteddomain.StatusEnabled)).Order(ent.Asc(hosteddomain.FieldID)).IDs(ctx)
}

func (s *Service) describeHost(ctx context.Context, c *ent.Client, d *ent.HostedDomain) (HostedDomain, error) {
	out := HostedDomain{AdminSubject: d.AdminSubject, Revision: d.Revision}
	var err error
	if out.Usage, err = s.usage(ctx, c, d); err != nil {
		return out, err
	}
	if out.ActivePlans, err = c.Plan.Query().Where(plan.Domain(d.ID), plan.Active(true)).Count(ctx); err != nil {
		return out, err
	}
	if out.ActiveOrders, err = c.Order.Query().Where(order.StatusEQ(order.StatusActive), order.HasPlanWith(plan.Domain(d.ID))).Count(ctx); err != nil {
		return out, err
	}
	out.CustomDomains, err = c.Domain.Query().Where(domain.HostDomain(d.ID), domain.ReleasedAtIsNil()).Count(ctx)
	return out, err
}

// HostedDomains lists the hosted domains with their settings.
func (s *Service) HostedDomains(ctx context.Context) ([]HostedDomain, error) {
	list, err := s.hosts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]HostedDomain, len(list))
	for i, d := range list {
		if out[i], err = s.describeHost(ctx, s.db, d); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) host(ctx context.Context, name string) (*ent.HostedDomain, error) {
	d, err := s.db.HostedDomain.Query().Where(hosteddomain.ID(name), hosteddomain.StatusNEQ(hosteddomain.StatusUnmanaged)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}
	return d, err
}

// HostedDomain returns one hosted domain.
func (s *Service) HostedDomain(ctx context.Context, name string) (HostedDomain, error) {
	d, err := s.host(ctx, name)
	if err != nil {
		return HostedDomain{}, err
	}
	return s.describeHost(ctx, s.db, d)
}

// checkHosting asks Google whether the Workspace of the administrator has the domain and lets this
// service manage accounts on it. Another domain of the same Workspace says nothing about this one.
func (s *Service) checkHosting(ctx context.Context, name, subject string) error {
	d, err := s.dir.CheckHosting(ctx, name, subject)
	switch {
	case err == nil && d.Name != name, errors.Is(err, provider.ErrNotFound), errors.Is(err, provider.ErrInvalid):
		return errNotInWorkspace
	case err == nil && !d.Verified:
		return errNotVerified
	case errors.Is(err, provider.ErrNotReady):
		return errNoAdminSubject
	case errors.Is(err, provider.ErrUnauthorized):
		return errWorkspaceRefuses
	case errors.Is(err, provider.ErrTemporary):
		return errWorkspaceDown
	}
	return ProviderError(err)
}

// hostable refuses a name that is hosted already or overlaps the custom domain of a user.
func hostable(ctx context.Context, c *ent.Client, name string) error {
	taken, err := c.HostedDomain.Query().Where(hosteddomain.ID(name), hosteddomain.StatusNEQ(hosteddomain.StatusUnmanaged)).Exist(ctx)
	if err != nil {
		return err
	}
	if taken {
		return errHostExists
	}
	same := []string{name}
	for _, parent, ok := strings.Cut(name, "."); ok; _, parent, ok = strings.Cut(parent, ".") {
		same = append(same, parent)
	}
	overlap, err := c.Domain.Query().Where(domain.ReleasedAtIsNil(), domain.Or(domain.NameIn(same...), domain.NameHasSuffix("."+name))).Exist(ctx)
	if err == nil && overlap {
		return errHostOverlap
	}
	return err
}

// lockHosts locks every hosted domain. Granting a custom domain holds the lock of one while it
// compares names, so the two cannot miss each other.
func lockHosts(ctx context.Context, tx *ent.Tx) ([]*ent.HostedDomain, error) {
	return tx.HostedDomain.Query().Order(ent.Asc(hosteddomain.FieldID)).ForUpdate().All(ctx)
}

// addHost writes the settings of a domain that is not hosted yet.
func (s *Service) addHost(ctx context.Context, tx *ent.Tx, a Actor, action, name string, in HostedDomainInput) error {
	if err := tx.HostedDomain.Create().SetID(name).OnConflictColumns(hosteddomain.FieldID).Ignore().Exec(ctx); err != nil {
		return err
	}
	d, err := tx.HostedDomain.Query().Where(hosteddomain.ID(name)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if d.Status != hosteddomain.StatusUnmanaged {
		return errHostExists
	}
	return s.saveHost(ctx, tx, a, action, d, in.AdminSubject, in.MaxAccounts, in.status())
}

// shorten keeps an address out of the audit trail and still tells most of them apart.
func shorten(address string) string {
	local, host, ok := strings.Cut(address, "@")
	if !ok {
		return ""
	}
	return local[:1] + "***@" + host
}

// saveHost writes settings and what changed in them, and nothing when they are what they were. The
// caller holds the lock of the row.
func (s *Service) saveHost(ctx context.Context, tx *ent.Tx, a Actor, action string, d *ent.HostedDomain, subject string, limit int, status hosteddomain.Status) error {
	var changes []schema.AuditChange
	note := func(field, before, after string) {
		changes = append(changes, schema.AuditChange{Field: field, Before: before, After: after})
	}
	if d.Status != status {
		note("status", string(d.Status), string(status))
	}
	if d.AdminSubject != subject {
		note("admin_subject", shorten(d.AdminSubject), shorten(subject))
	}
	if d.MaxAccounts != limit {
		note("max_accounts", strconv.Itoa(d.MaxAccounts), strconv.Itoa(limit))
	}
	if len(changes) == 0 {
		return nil
	}
	now := s.time()
	if err := tx.HostedDomain.UpdateOneID(d.ID).SetStatus(status).SetAdminSubject(subject).SetMaxAccounts(limit).SetUpdatedAt(now).AddRevision(1).Exec(ctx); err != nil {
		return err
	}
	return writeAudit(ctx, tx.AuditLog, now, a, action, hostTarget(d.ID), "ok", changes...)
}

// savedHost reads a domain in the transaction that changed it, so the answer is what was committed.
func (s *Service) savedHost(ctx context.Context, tx *ent.Tx, name string) (HostedDomain, error) {
	d, err := tx.HostedDomain.Get(ctx, name)
	if err != nil {
		return HostedDomain{}, err
	}
	return s.describeHost(ctx, tx.Client(), d)
}

// CreateHostedDomain starts hosting mail on a domain, once Google has confirmed that the Workspace of
// the administrator has it. Mailboxes that are still on record from an earlier time count at once.
func (s *Service) CreateHostedDomain(ctx context.Context, a Actor, mutationID, raw string, in HostedDomainInput) (HostedDomain, error) {
	name, err := normalizeDomain(raw)
	var out HostedDomain
	if err == nil {
		out, err = s.createHostedDomain(ctx, a, mutationID, name, in)
	}
	return out, s.refused(ctx, a, "hosted_domain.create", hostTarget(name), err)
}

func (s *Service) createHostedDomain(ctx context.Context, a Actor, mutationID, name string, in HostedDomainInput) (HostedDomain, error) {
	const operation = "hosted_domain.create"
	in.Enabled = true
	if err := in.check(); err != nil {
		return HostedDomain{}, err
	}
	// again answers a repetition with the domain as it is now.
	again := func() (HostedDomain, error) {
		d, err := s.HostedDomain(ctx, name)
		if errors.Is(err, ErrNotFound) {
			err = errHostGone
		}
		return d, err
	}
	hash := requestHash(name, in.AdminSubject, in.MaxAccounts)
	// Look at the name before the receipt: both are committed together, so a repetition that sees the
	// domain of the first request also sees its receipt.
	refusal := hostable(ctx, s.db, name)
	if _, found, err := s.replayed(ctx, a, mutationID, operation, hash); err != nil {
		return HostedDomain{}, err
	} else if found {
		return again()
	}
	if refusal != nil {
		return HostedDomain{}, refusal
	}
	if err := s.checkHosting(ctx, name, in.AdminSubject); err != nil {
		return HostedDomain{}, err
	}
	var made HostedDomain
	_, err := s.once(ctx, a, mutationID, operation, hash, func(tx *ent.Tx, _ string) error {
		if _, err := lockHosts(ctx, tx); err != nil {
			return err
		}
		if err := hostable(ctx, tx.Client(), name); err != nil {
			return err
		}
		err := s.addHost(ctx, tx, a, operation, name, in)
		if err == nil {
			made, err = s.savedHost(ctx, tx, name)
		}
		return err
	})
	if err != nil {
		return HostedDomain{}, err
	}
	if made.Domain == "" { // the first request was faster
		return again()
	}
	return made, nil
}

// UpdateHostedDomain replaces the settings of a hosted domain. Disabling it and lowering its limit
// only stop what is new: mailboxes, renewals and purchases that hold a place go on. Google is asked
// before another administrator is used and before the domain is enabled again, and only then, so a
// domain can be disabled while Google is down.
func (s *Service) UpdateHostedDomain(ctx context.Context, a Actor, name string, expected int64, in HostedDomainInput) (HostedDomain, error) {
	out, err := s.updateHostedDomain(ctx, a, name, expected, in)
	return out, s.refused(ctx, a, "hosted_domain.update", hostTarget(name), err)
}

func (s *Service) updateHostedDomain(ctx context.Context, a Actor, name string, expected int64, in HostedDomainInput) (out HostedDomain, err error) {
	if err = in.check(); err != nil {
		return out, err
	}
	seen, err := s.host(ctx, name)
	if err != nil {
		return out, err
	}
	if seen.Revision != expected {
		return out, conflictAt(seen.Revision)
	}
	if in.AdminSubject != seen.AdminSubject || in.Enabled && seen.Status != hosteddomain.StatusEnabled {
		if err = s.checkHosting(ctx, name, in.AdminSubject); err != nil {
			return out, err
		}
	}
	err = s.changeHost(ctx, name, expected, func(tx *ent.Tx, d *ent.HostedDomain) error {
		err := s.saveHost(ctx, tx, a, "hosted_domain.update", d, in.AdminSubject, in.MaxAccounts, in.status())
		if err == nil {
			out, err = s.savedHost(ctx, tx, name)
		}
		return err
	})
	return out, err
}

// changeHost runs a change under the lock of a hosted domain that is still at the revision the
// administrator saw.
func (s *Service) changeHost(ctx context.Context, name string, expected int64, change func(tx *ent.Tx, d *ent.HostedDomain) error) error {
	return s.tx(ctx, func(tx *ent.Tx) error {
		d, err := lockHost(ctx, tx, name)
		if errors.Is(err, errNotConfigured) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if d.Revision != expected {
			return conflictAt(d.Revision)
		}
		return change(tx, d)
	})
}

// RemoveHostedDomain stops hosting mail on a domain that nothing depends on any more. It only forgets
// the settings: Google is not called, and neither the domain nor any account there is touched.
func (s *Service) RemoveHostedDomain(ctx context.Context, a Actor, name string, expected int64) error {
	const action = "hosted_domain.remove"
	err := s.changeHost(ctx, name, expected, func(tx *ent.Tx, d *ent.HostedDomain) error {
		in, err := s.describeHost(ctx, tx.Client(), d)
		if err != nil {
			return err
		}
		if in.ActivePlans+in.ActiveOrders+in.CustomDomains+in.Used > 0 {
			return refuse(codes.FailedPrecondition, "hosted_domain_in_use", fmt.Sprintf("the mail domain still has %d active plans, %d mailboxes, %d reservations, %d active orders and %d custom domains",
				in.ActivePlans, in.Used-in.Reserved, in.Reserved, in.ActiveOrders, in.CustomDomains))
		}
		return s.saveHost(ctx, tx, a, action, d, "", 0, hosteddomain.StatusUnmanaged)
	})
	return s.refused(ctx, a, action, hostTarget(name), err)
}

// importer owns the receipt that says the old configuration was taken over.
var importer = Actor{ID: "config-import"}

// ImportDomains takes over the mail domains of a configuration from the time before they were in the
// database. It happens once, whatever the configuration says later: a domain an administrator changed
// or removed must not come back with a restart. A database that has hosted domains already takes
// nothing. Several instances can start at the same time. Google is not asked; the domains were in use.
// The list is only checked when it is taken over: what is ignored cannot keep the service from starting.
func (s *Service) ImportDomains(ctx context.Context, list []config.Domain) error {
	if len(list) == 0 {
		return nil
	}
	imported, lowered := 0, 0
	_, err := s.once(ctx, importer, "domains", "hosted_domain.import", requestHash("domains"), func(tx *ent.Tx, _ string) error {
		rows, err := lockHosts(ctx, tx)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.Status != hosteddomain.StatusUnmanaged {
				return nil
			}
		}
		if err = config.ValidateDomains(list); err != nil {
			return err
		}
		for _, d := range list {
			in := HostedDomainInput{AdminSubject: d.AdminSubject, MaxAccounts: d.MaxAccounts, Enabled: true}
			if in.MaxAccounts > config.MaxAccountsLimit { // there was no upper bound in the configuration
				in.MaxAccounts = config.MaxAccountsLimit
				lowered++
			}
			if err = in.check(); err != nil {
				return err
			}
			if err = s.addHost(ctx, tx, system, "hosted_domain.import", d.Domain, in); err != nil {
				return err
			}
			imported++
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("import the configured mail domains: %w", err)
	}
	if lowered > 0 {
		slog.Warn("mail: configured account limits above the highest possible one were lowered to it", "count", lowered, "limit", config.MaxAccountsLimit)
	}
	if imported > 0 {
		slog.Info("mail: the configured mail domains are in the database now; change them in the admin console", "count", imported)
	} else {
		slog.Info("mail: the domains in the configuration are ignored; the admin console manages them")
	}
	return nil
}
