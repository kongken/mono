// Package managed knows the domains this service may touch in Workspace: the hosted mail domains and
// the custom domains, both in its own database. It never asks Google which domains exist.
//
// Nothing is cached: every operation looks the domain up, so a change an administrator makes counts
// for the next operation of every instance.
package managed

import (
	"context"
	"errors"

	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/domain"
	"github.com/kongken/mono/internal/mail/ent/hosteddomain"
	"github.com/kongken/mono/internal/mail/provider"
)

// Registry looks the domains up. Both methods return provider.ErrUnmanaged for a name that is not
// registered (any more).
type Registry interface {
	// HostedDomain returns the administrator to act as on a hosted mail domain, enabled or not.
	HostedDomain(ctx context.Context, name string) (adminSubject string, err error)
	// CustomDomain returns the hosted domain whose Workspace has name, and whether name was ever
	// verified.
	CustomDomain(ctx context.Context, name string) (host string, verified bool, err error)
}

// Domains answers whether a domain is managed. It implements google.Authorizer. Every match is
// exact: a subdomain of a managed domain is a different domain.
type Domains struct{ registry Registry }

func New(registry Registry) *Domains { return &Domains{registry: registry} }

// custom returns the administrator of a registered custom domain. When the domain that hosts it is
// removed, it is not managed any more either.
func (m *Domains) custom(ctx context.Context, name string) (admin string, verified bool, err error) {
	host, verified, err := m.registry.CustomDomain(ctx, name)
	if err != nil {
		return "", false, err
	}
	admin, err = m.registry.HostedDomain(ctx, host)
	return admin, verified, err
}

// Authorize allows work on the accounts and groups of a domain: a hosted one, or a custom one
// whose owner has proved control of it.
func (m *Domains) Authorize(ctx context.Context, name string) (string, error) {
	admin, err := m.registry.HostedDomain(ctx, name)
	if !errors.Is(err, provider.ErrUnmanaged) {
		return admin, err
	}
	admin, verified, err := m.custom(ctx, name)
	if err != nil {
		return "", err
	}
	if !verified {
		return "", provider.ErrUnmanaged
	}
	return admin, nil
}

// AuthorizeDomain allows adding, verifying and deleting a custom domain itself. A hosted mail
// domain is never a target of these.
func (m *Domains) AuthorizeDomain(ctx context.Context, name string) (string, error) {
	switch _, err := m.registry.HostedDomain(ctx, name); {
	case err == nil:
		return "", provider.ErrUnmanaged
	case !errors.Is(err, provider.ErrUnmanaged):
		return "", err
	}
	admin, _, err := m.custom(ctx, name)
	return admin, err
}

// DB is the Registry on the mail database.
type DB struct{ Client *ent.Client }

func (r DB) HostedDomain(ctx context.Context, name string) (string, error) {
	d, err := r.Client.HostedDomain.Query().Where(hosteddomain.ID(name), hosteddomain.StatusNEQ(hosteddomain.StatusUnmanaged)).Only(ctx)
	if err != nil {
		return "", lookup(err)
	}
	return d.AdminSubject, nil
}

func (r DB) CustomDomain(ctx context.Context, name string) (string, bool, error) {
	d, err := r.Client.Domain.Query().Where(domain.Name(name), domain.ReleasedAtIsNil()).Only(ctx)
	if err != nil {
		return "", false, lookup(err)
	}
	return d.HostDomain, d.VerifiedAt != nil, nil
}

// lookup turns a failed query into the answer of a Registry. A database that does not answer is no
// proof that a domain is unmanaged: work on it waits instead of ending.
func lookup(err error) error {
	if ent.IsNotFound(err) {
		return provider.ErrUnmanaged
	}
	return provider.ErrTemporary
}
