package core

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/auditlog"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/order"
	"github.com/kongken/mono/internal/mail/ent/predicate"
	"github.com/kongken/mono/internal/mail/ent/providerjob"
)

const (
	defaultPageSize = 50
	maxPageSize     = 100
)

func pageSize(n int32) int {
	if n <= 0 {
		return defaultPageSize
	}
	return min(int(n), maxPageSize)
}

// cursor is a position in a newest-first list.
func cursor(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil, "%d|%s", at.UnixMicro(), id))
}

func parseCursor(token string) (time.Time, string, error) {
	bad := invalid("invalid_page_token", "page_token is not valid")
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return time.Time{}, "", bad
	}
	at, id, ok := strings.Cut(string(raw), "|")
	micros, err := strconv.ParseInt(at, 10, 64)
	if !ok || err != nil || !validID(id) {
		return time.Time{}, "", bad
	}
	return time.UnixMicro(micros).UTC(), id, nil
}

// older selects what comes after a cursor in a list ordered by (created_at, id) descending.
func older(at time.Time, id string) func(*sql.Selector) {
	return func(s *sql.Selector) {
		s.Where(sql.CompositeLT([]string{s.C("created_at"), s.C("id")}, at, id))
	}
}

// MailboxFilter narrows ListMailboxes.
type MailboxFilter struct {
	Status           mailbox.Status
	Query            string
	Domain           string
	AwaitingDeletion bool
	PageSize         int32
	PageToken        string
}

// ListMailboxes lists mailboxes for administrators, newest first, with order and plan.
func (s *Service) ListMailboxes(ctx context.Context, f MailboxFilter) ([]*ent.Mailbox, string, error) {
	var where []predicate.Mailbox
	if f.Status != "" {
		where = append(where, mailbox.StatusEQ(f.Status))
	} else {
		where = append(where, mailbox.StatusNEQ(mailbox.StatusDeleted))
	}
	if q := strings.ToLower(strings.TrimSpace(f.Query)); q != "" {
		if validID(q) {
			where = append(where, mailbox.Or(mailbox.UserID(q), mailbox.ID(q)))
		} else {
			where = append(where, mailbox.EmailHasPrefix(q))
		}
	}
	if f.Domain != "" {
		where = append(where, mailbox.Domain(f.Domain))
	}
	if f.AwaitingDeletion {
		where = append(where, mailbox.StatusIn(mailbox.StatusSuspended, mailbox.StatusExpired, mailbox.StatusCancelled),
			mailbox.DeleteAfterLTE(s.time()), mailbox.Or(mailbox.AutoDelete(false), mailbox.LastErrorCodeIn(codeMismatch, codeUnmanaged)))
	}
	if f.PageToken != "" {
		at, id, err := parseCursor(f.PageToken)
		if err != nil {
			return nil, "", err
		}
		where = append(where, older(at, id))
	}
	size := pageSize(f.PageSize)
	list, err := s.db.Mailbox.Query().Where(where...).WithOrder(func(q *ent.OrderQuery) { q.WithPlan() }).WithOwnDomain().
		Order(ent.Desc(mailbox.FieldCreatedAt), ent.Desc(mailbox.FieldID)).Limit(size + 1).All(ctx)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(list) > size {
		list = list[:size]
		next = cursor(list[size-1].CreatedAt, list[size-1].ID)
	}
	return list, next, nil
}

// Mailbox returns one mailbox with order and plan, for administrators.
func (s *Service) Mailbox(ctx context.Context, id string) (*ent.Mailbox, error) {
	if !validID(id) {
		return nil, ErrNotFound
	}
	m, err := s.db.Mailbox.Query().Where(mailbox.ID(id)).WithOrder(func(q *ent.OrderQuery) { q.WithPlan() }).WithOwnDomain().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}
	return m, err
}

// Order returns one order with its plan.
func (s *Service) Order(ctx context.Context, id string) (*ent.Order, error) {
	if !validID(id) {
		return nil, ErrNotFound
	}
	o, err := s.db.Order.Query().Where(order.ID(id)).WithPlan().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}
	return o, err
}

// Pending tells which of the targets still have a change waiting for Workspace.
func (s *Service) Pending(ctx context.Context, ids ...string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	waiting, err := s.db.ProviderJob.Query().Where(providerjob.TargetIDIn(ids...)).Select(providerjob.FieldTargetID).Strings(ctx)
	for _, id := range waiting {
		out[id] = true
	}
	return out, err
}

// Usage is how full a configured mail domain is. Reserved is the part of Used that unpaid purchases hold.
type Usage struct {
	Domain      string
	Used        int
	Reserved    int
	MaxAccounts int
}

func (s *Service) DomainUsage(ctx context.Context) ([]Usage, error) {
	var out []Usage
	for _, d := range s.domains.All() {
		n, err := occupied(ctx, s.db.Mailbox, d.Domain)
		if err != nil {
			return nil, err
		}
		held, err := s.reserved(ctx, s.db.Purchase, d.Domain, "")
		if err != nil {
			return nil, err
		}
		out = append(out, Usage{Domain: d.Domain, Used: n + held, Reserved: held, MaxAccounts: d.MaxAccounts})
	}
	return out, nil
}

// ConfiguredDomains lists the names a plan can use.
func (s *Service) ConfiguredDomains() []string {
	var out []string
	for _, d := range s.domains.All() {
		out = append(out, d.Domain)
	}
	return out
}

// AuditFilter narrows ListAudit.
type AuditFilter struct {
	Target    string
	Action    string
	PageSize  int32
	PageToken string
}

func (s *Service) ListAudit(ctx context.Context, f AuditFilter) ([]*ent.AuditLog, string, error) {
	var where []predicate.AuditLog
	if f.Target != "" {
		where = append(where, auditlog.Target(f.Target))
	}
	if f.Action != "" {
		where = append(where, auditlog.Action(f.Action))
	}
	if f.PageToken != "" {
		at, id, err := parseCursor(f.PageToken)
		if err != nil {
			return nil, "", err
		}
		where = append(where, older(at, id))
	}
	size := pageSize(f.PageSize)
	list, err := s.db.AuditLog.Query().Where(where...).Order(ent.Desc(auditlog.FieldCreatedAt), ent.Desc(auditlog.FieldID)).Limit(size + 1).All(ctx)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(list) > size {
		list = list[:size]
		next = cursor(list[size-1].CreatedAt, list[size-1].ID)
	}
	return list, next, nil
}
