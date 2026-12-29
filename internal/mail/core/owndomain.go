package core

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/domain"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/receipt"
	"github.com/kongken/mono/internal/mail/provider"
	"google.golang.org/grpc/codes"
)

const (
	// MaxGroups is the limit of groups on one custom domain.
	MaxGroups = 50
	// maxAliases is Workspace's own limit per account.
	maxAliases = 30
	// groupLock outlasts groupTimeout, so the lock is never lost while a group is being made.
	groupLock    = 30 * time.Second
	groupTimeout = 25 * time.Second
)

var (
	errDomainNotActive = refuse(codes.FailedPrecondition, "domain_not_active", "the domain is not active")
	providerIDPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// ListOwnedDomains returns the custom domains of a user, without the deleted ones.
func (s *Service) ListOwnedDomains(ctx context.Context, userID string) ([]DomainInfo, error) {
	list, err := withPlan(s.db.Domain.Query().Where(domain.UserID(userID), domain.StatusNEQ(domain.StatusDeleted))).
		Order(ent.Asc(domain.FieldCreatedAt), ent.Asc(domain.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]DomainInfo, len(list))
	for i, d := range list {
		if out[i], err = s.describe(ctx, d); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// OwnedDomain returns a domain of the user in any state; everything else is the same ErrNotFound.
func (s *Service) OwnedDomain(ctx context.Context, userID, id string) (DomainInfo, error) {
	if userID == "" || !validID(id) {
		return DomainInfo{}, ErrNotFound
	}
	d, err := withPlan(s.db.Domain.Query().Where(domain.ID(id), domain.UserID(userID), domain.StatusNEQ(domain.StatusDeleted))).Only(ctx)
	if ent.IsNotFound(err) {
		return DomainInfo{}, ErrNotFound
	}
	if err != nil {
		return DomainInfo{}, err
	}
	return s.describe(ctx, d)
}

// activeDomain returns a domain of the user that can be worked with right now.
func (s *Service) activeDomain(ctx context.Context, userID, id string) (*ent.Domain, error) {
	d, err := s.OwnedDomain(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if EffectiveDomainStatus(d.Domain, s.time()) != domain.StatusActive {
		return nil, errDomainNotActive
	}
	return d.Domain, nil
}

// VerifyDomain asks Google to look for the DNS record now and activates the domain once Workspace
// itself reports it as verified. Asking again about an active domain changes nothing.
func (s *Service) VerifyDomain(ctx context.Context, userID, id string) error {
	d, err := s.OwnedDomain(ctx, userID, id)
	if err != nil {
		return err
	}
	switch EffectiveDomainStatus(d.Domain, s.time()) {
	case domain.StatusActive:
		return nil
	case domain.StatusPendingDNS:
	default:
		return wrongDomainState(d.Status)
	}
	missing := refuse(codes.FailedPrecondition, "dns_not_found", "the DNS record was not found yet")
	if err = s.dir.VerifyDomain(ctx, d.Name); errors.Is(err, provider.ErrInvalid) || errors.Is(err, provider.ErrNotReady) {
		return missing
	} else if err != nil {
		return ProviderError(err)
	}
	found, err := s.dir.GetDomain(ctx, d.Name)
	switch {
	case err != nil:
		return ProviderError(err)
	case !ours(d.Domain, found):
		return refuse(codes.FailedPrecondition, codeMismatch, "the domain in Workspace is not the one of this record")
	case !found.Verified:
		return missing
	}
	return s.tx(ctx, func(tx *ent.Tx) error {
		n, err := tx.Domain.Update().Where(domain.ID(id), domain.StatusEQ(domain.StatusPendingDNS)).
			SetStatus(domain.StatusActive).SetVerifiedAt(s.time()).AddRevision(1).Save(ctx)
		if err != nil || n == 0 {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, s.time(), User(userID), "domain.verify", domainTarget(id), "ok")
	})
}

// ---- mailboxes ----

// DomainMailboxes lists the mailboxes on a domain of the user.
func (s *Service) DomainMailboxes(ctx context.Context, userID, id string) ([]*ent.Mailbox, error) {
	if _, err := s.OwnedDomain(ctx, userID, id); err != nil {
		return nil, err
	}
	return s.db.Mailbox.Query().Where(mailbox.DomainID(id), mailbox.StatusNEQ(mailbox.StatusDeleted)).WithOrder().WithOwnDomain().
		Order(ent.Asc(mailbox.FieldEmail)).All(ctx)
}

// NewMailbox describes a mailbox the owner of a domain adds.
type NewMailbox struct {
	DomainID  string
	LocalPart string
	Given     string
	Family    string
}

// CreateDomainMailbox adds a mailbox to a domain of the user, within the limit of the plan. The row
// lock of the domain makes counting and adding one step.
func (s *Service) CreateDomainMailbox(ctx context.Context, userID, mutationID string, in NewMailbox) (string, error) {
	if _, err := s.OwnedDomain(ctx, userID, in.DomainID); err != nil {
		return "", err
	}
	local, err := normalizeLocalPart(in.LocalPart)
	if err != nil {
		return "", err
	}
	given, err := cleanName(in.Given)
	if err != nil {
		return "", err
	}
	family, err := cleanName(in.Family)
	if err != nil {
		return "", err
	}
	a := User(userID)
	id, err := s.once(ctx, a, mutationID, "mailbox.create", requestHash(in.DomainID, local, given, family), func(tx *ent.Tx, id string) error {
		d, o, err := lockDomain(ctx, tx, in.DomainID)
		if err != nil {
			return err
		}
		if d.UserID == nil || *d.UserID != userID {
			return ErrNotFound
		}
		if d.Status != domain.StatusActive || s.running(o) != nil {
			return errDomainNotActive
		}
		p, err := o.QueryPlan().Only(ctx)
		if err != nil {
			return err
		}
		used, err := occupiedOwn(ctx, tx.Mailbox, d.ID)
		if err != nil {
			return err
		}
		if used >= p.MaxMailboxes {
			return errDomainFull
		}
		if err = s.addressFree(ctx, tx, local, d.Name, ""); err != nil {
			return err
		}
		m := tx.Mailbox.Create().SetOrderID(d.OrderID).SetDomainID(d.ID).SetUserID(userID).SetGivenName(given).SetFamilyName(family)
		if err = s.registerMailbox(ctx, tx, m, id, local, d.Name); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, s.time(), a, "mailbox.create", mailboxTarget(id), "ok")
	})
	return id, s.refused(ctx, a, "mailbox.create", domainTarget(in.DomainID), err)
}

// onDomain returns a mailbox of a domain of the user, in any state but deleted.
func (s *Service) onDomain(ctx context.Context, userID, domainID, mailboxID string) (*ent.Domain, *ent.Mailbox, error) {
	d, err := s.OwnedDomain(ctx, userID, domainID)
	if err != nil {
		return nil, nil, err
	}
	m, err := s.Owned(ctx, userID, mailboxID)
	if err != nil {
		return nil, nil, err
	}
	if m.DomainID == nil || *m.DomainID != d.ID {
		return nil, nil, ErrNotFound
	}
	return d.Domain, m, nil
}

// DeleteDomainMailbox cancels a mailbox for the owner of its domain. It stops at once; like every
// other mailbox it is kept for the retention and deleted when an administrator confirms.
func (s *Service) DeleteDomainMailbox(ctx context.Context, userID, domainID, mailboxID string) error {
	if _, _, err := s.onDomain(ctx, userID, domainID, mailboxID); err != nil {
		return err
	}
	a, target := User(userID), mailboxTarget(mailboxID)
	err := s.tx(ctx, func(tx *ent.Tx) error {
		m, _, err := lockMailbox(ctx, tx, mailboxID)
		if err != nil {
			return err
		}
		switch m.Status {
		case mailbox.StatusCancelled:
			return nil
		case mailbox.StatusFailed, mailbox.StatusActive, mailbox.StatusSuspended, mailbox.StatusExpired:
		default:
			return wrongState(m.Status)
		}
		if err = s.cancelMailbox(ctx, tx, m); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, s.time(), a, "mailbox.cancel", target, "ok")
	})
	return s.refused(ctx, a, "mailbox.cancel", target, err)
}

// ---- things that live in Workspace only ----

// external creates something in Workspace under a mutation ID. The receipt is stored before the
// call and gets the result afterwards. A repetition after a lost answer meets the thing it made
// itself: find then returns it instead of a conflict. Without such an earlier attempt a conflict
// is a conflict.
func (s *Service) external(ctx context.Context, a Actor, mutationID, operation, target, hash string, create, find func() (string, error)) (string, error) {
	if !mutationPattern.MatchString(mutationID) {
		return "", invalid("invalid_mutation_id", "mutation_id must be 1-64 characters of A-Z a-z 0-9 . _ -")
	}
	lookup := func() (*ent.Receipt, error) {
		r, err := s.db.Receipt.Query().Where(receipt.ActorID(a.ID), receipt.MutationID(mutationID)).Only(ctx)
		if ent.IsNotFound(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if r.Operation != operation || r.RequestHash != hash {
			return nil, refuse(codes.FailedPrecondition, "mutation_reused", "mutation_id was already used for another request")
		}
		return r, nil
	}
	r, err := lookup()
	if err != nil {
		return "", err
	}
	if r != nil && r.TargetID != "" {
		return r.TargetID, nil
	}
	repeated := r != nil
	if r == nil {
		err = s.db.Receipt.Create().SetActorID(a.ID).SetMutationID(mutationID).SetOperation(operation).SetRequestHash(hash).Exec(ctx)
		if ent.IsConstraintError(err) {
			return "", refuse(codes.Unavailable, "busy", "the same request is running; try again")
		}
		if err != nil {
			return "", err
		}
		if r, err = lookup(); err != nil || r == nil {
			return "", errors.Join(err, errors.New("receipt vanished"))
		}
	}
	made, err := create()
	if repeated && errors.Is(err, provider.ErrConflict) {
		if id, ferr := find(); ferr == nil {
			made, err = id, nil
		}
	}
	keep, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err != nil {
		if !errors.Is(err, provider.ErrTemporary) {
			// Nothing was made, so the mutation ID is free again.
			if derr := s.db.Receipt.DeleteOneID(r.ID).Exec(keep); derr != nil {
				return "", derr
			}
		}
		return "", s.refused(ctx, a, operation, target, ProviderError(err))
	}
	if err = s.db.Receipt.UpdateOneID(r.ID).SetTargetID(made).Exec(keep); err != nil {
		return "", err
	}
	s.Audit(ctx, a, operation, target, "ok")
	return made, nil
}

// ---- aliases ----

func (s *Service) MailboxAliases(ctx context.Context, userID, domainID, mailboxID string) ([]string, error) {
	if _, _, err := s.onDomain(ctx, userID, domainID, mailboxID); err != nil {
		return nil, err
	}
	return s.Aliases(ctx, userID, mailboxID)
}

// CreateAlias adds an address on the same domain to a mailbox.
func (s *Service) CreateAlias(ctx context.Context, userID, mutationID, domainID, mailboxID, localPart string) (string, error) {
	d, m, err := s.onDomain(ctx, userID, domainID, mailboxID)
	if err != nil {
		return "", err
	}
	if s.Status(m) != mailbox.StatusActive || m.ProviderUserID == "" {
		return "", ErrNotActive
	}
	local, err := normalizeLocalPart(localPart)
	if err != nil {
		return "", err
	}
	alias := local + "@" + d.Name
	taken, err := s.db.Mailbox.Query().Where(mailbox.Email(alias), mailbox.ReleasedAtIsNil()).Exist(ctx)
	if err != nil {
		return "", err
	}
	if taken {
		return "", errAddressInUse
	}
	if err = s.verify(ctx, m, 0); err != nil {
		return "", s.refused(ctx, User(userID), "alias.create", mailboxTarget(mailboxID), err)
	}
	return s.external(ctx, User(userID), mutationID, "alias.create", mailboxTarget(mailboxID), requestHash(mailboxID, alias), func() (string, error) {
		have, err := s.dir.ListAliases(ctx, account(m))
		if err != nil {
			return "", err
		}
		if len(have) >= maxAliases && !slices.Contains(have, alias) {
			return "", refuse(codes.ResourceExhausted, "too_many_aliases", "a mailbox can have 30 aliases")
		}
		return alias, s.dir.CreateAlias(ctx, account(m), alias)
	}, func() (string, error) {
		have, err := s.dir.ListAliases(ctx, account(m))
		if err == nil && !slices.Contains(have, alias) {
			err = provider.ErrNotFound
		}
		return alias, err
	})
}

// DeleteAlias removes an alias the mailbox really has; any other address is not found.
func (s *Service) DeleteAlias(ctx context.Context, userID, domainID, mailboxID, alias string) error {
	d, m, err := s.onDomain(ctx, userID, domainID, mailboxID)
	if err != nil {
		return err
	}
	if s.Status(m) != mailbox.StatusActive || m.ProviderUserID == "" {
		return ErrNotActive
	}
	alias = strings.ToLower(strings.TrimSpace(alias))
	return s.sensitive(ctx, userID, mailboxID, "alias.delete", func(a provider.Account) error {
		have, err := s.dir.ListAliases(ctx, a)
		if err != nil {
			return err
		}
		if !slices.Contains(have, alias) || !strings.HasSuffix(alias, "@"+d.Name) {
			return provider.ErrNotFound
		}
		return s.dir.DeleteAlias(ctx, a, alias)
	})
}

// ---- groups ----

// groupsOf names the lock on the groups of a domain.
func groupsOf(domainID string) string { return "groups:" + domainID }

func (s *Service) Groups(ctx context.Context, userID, domainID string) ([]provider.Group, error) {
	d, err := s.activeDomain(ctx, userID, domainID)
	if err != nil {
		return nil, err
	}
	groups, err := s.dir.ListGroups(ctx, d.Name)
	return groups, ProviderError(err)
}

func cleanGroupName(v string) (string, error) {
	name, err := cleanName(v)
	if err != nil {
		return "", invalid("invalid_group_name", "the group name must be 1-60 characters without control characters or angle brackets")
	}
	return name, nil
}

// CreateGroup adds a group, at most MaxGroups per domain. Groups live in Workspace only, so a short
// lock keeps two requests from both taking the last place.
func (s *Service) CreateGroup(ctx context.Context, userID, mutationID, domainID, localPart, rawName string) (provider.Group, error) {
	d, err := s.activeDomain(ctx, userID, domainID)
	if err != nil {
		return provider.Group{}, err
	}
	local, err := normalizeLocalPart(localPart)
	if err != nil {
		return provider.Group{}, err
	}
	name, err := cleanGroupName(rawName)
	if err != nil {
		return provider.Group{}, err
	}
	email := local + "@" + d.Name
	taken, err := s.db.Mailbox.Query().Where(mailbox.Email(email), mailbox.ReleasedAtIsNil()).Exist(ctx)
	if err != nil {
		return provider.Group{}, err
	}
	if taken {
		return provider.Group{}, errAddressInUse
	}
	release, ok, err := s.locks.Lock(ctx, groupsOf(d.ID), groupLock)
	if err != nil || !ok {
		return provider.Group{}, refuse(codes.Unavailable, codeBusy, "another change of this domain is running; try again")
	}
	defer release()
	// Again, now that the lock is held: a domain that ended meanwhile has lost its groups already.
	if _, err = s.activeDomain(ctx, userID, domainID); err != nil {
		return provider.Group{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, groupTimeout)
	defer cancel()
	_, err = s.external(ctx, User(userID), mutationID, "group.create", domainTarget(d.ID), requestHash(d.ID, email, name), func() (string, error) {
		have, err := s.dir.ListGroups(ctx, d.Name)
		if err != nil {
			return "", err
		}
		if len(have) >= MaxGroups && !slices.ContainsFunc(have, func(g provider.Group) bool { return g.Email == email }) {
			return "", refuse(codes.ResourceExhausted, "too_many_groups", "a domain can have 50 groups")
		}
		g, err := s.dir.CreateGroup(ctx, email, name)
		return g.ID, err
	}, func() (string, error) {
		g, err := s.dir.FindGroup(ctx, email)
		return g.ID, err
	})
	if err != nil {
		return provider.Group{}, err
	}
	g, err := s.dir.FindGroup(ctx, email)
	return g, ProviderError(err)
}

// groupChange runs a change of one group of a domain of the user and records it.
func (s *Service) groupChange(ctx context.Context, userID, domainID, groupID, action string, do func(d *ent.Domain) error) error {
	d, err := s.activeDomain(ctx, userID, domainID)
	if err != nil {
		return err
	}
	if !providerIDPattern.MatchString(groupID) {
		return ErrNotFound
	}
	if err = ProviderError(do(d)); err != nil {
		return s.refused(ctx, User(userID), action, domainTarget(d.ID), err)
	}
	s.Audit(ctx, User(userID), action, domainTarget(d.ID), "ok")
	return nil
}

func (s *Service) DeleteGroup(ctx context.Context, userID, domainID, groupID string) error {
	return s.groupChange(ctx, userID, domainID, groupID, "group.delete", func(d *ent.Domain) error { return s.dir.DeleteGroup(ctx, d.Name, groupID) })
}

func (s *Service) GroupMembers(ctx context.Context, userID, domainID, groupID string) ([]provider.Member, error) {
	d, err := s.activeDomain(ctx, userID, domainID)
	if err != nil {
		return nil, err
	}
	if !providerIDPattern.MatchString(groupID) {
		return nil, ErrNotFound
	}
	members, err := s.dir.ListMembers(ctx, d.Name, groupID)
	return members, ProviderError(err)
}

// AddGroupMember adds any mail address to a group. Adding a member again returns the member.
func (s *Service) AddGroupMember(ctx context.Context, userID, mutationID, domainID, groupID, address string) (provider.Member, error) {
	d, err := s.activeDomain(ctx, userID, domainID)
	if err != nil {
		return provider.Member{}, err
	}
	if !providerIDPattern.MatchString(groupID) {
		return provider.Member{}, ErrNotFound
	}
	email, ok := normalizeAddress(address)
	if !ok {
		return provider.Member{}, invalid("invalid_member", "the member must be a valid mail address")
	}
	find := func() (string, error) {
		members, err := s.dir.ListMembers(ctx, d.Name, groupID)
		if err != nil {
			return "", err
		}
		for _, m := range members {
			if strings.EqualFold(m.Email, email) {
				return m.ID, nil
			}
		}
		return "", provider.ErrNotFound
	}
	id, err := s.external(ctx, User(userID), mutationID, "group.member_add", domainTarget(d.ID), requestHash(d.ID, groupID, email), func() (string, error) {
		m, err := s.dir.AddMember(ctx, d.Name, groupID, email)
		if errors.Is(err, provider.ErrConflict) {
			return find()
		}
		return m.ID, err
	}, find)
	return provider.Member{ID: id, Email: email}, err
}

func (s *Service) RemoveGroupMember(ctx context.Context, userID, domainID, groupID, memberID string) error {
	if !providerIDPattern.MatchString(memberID) {
		if _, err := s.activeDomain(ctx, userID, domainID); err != nil {
			return err
		}
		return ErrNotFound
	}
	return s.groupChange(ctx, userID, domainID, groupID, "group.member_remove", func(d *ent.Domain) error { return s.dir.RemoveMember(ctx, d.Name, groupID, memberID) })
}
