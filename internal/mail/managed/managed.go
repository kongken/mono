// Package managed knows the domains this service may touch in Workspace: the configured mail
// domains, and the custom domains in its own database. It never asks Google which domains exist.
package managed

import (
	"context"

	"github.com/kongken/mono/internal/mail/config"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/domain"
	"github.com/kongken/mono/internal/mail/provider"
)

// Registry looks up the custom domains this service registered.
type Registry interface {
	// CustomDomain returns the configured domain that hosts name and whether name was ever verified,
	// or provider.ErrUnmanaged when it is not registered (any more).
	CustomDomain(ctx context.Context, name string) (host string, verified bool, err error)
}

// Domains answers whether a domain is managed. It implements google.Authorizer. Every match is
// exact: a subdomain of a managed domain is a different domain.
type Domains struct {
	configured map[string]config.Domain
	order      []config.Domain
	registry   Registry
}

// New builds the set; registry may be nil when there are no custom domains.
func New(domains []config.Domain, registry Registry) *Domains {
	m := &Domains{configured: map[string]config.Domain{}, order: domains, registry: registry}
	for _, d := range domains {
		m.configured[d.Domain] = d
	}
	return m
}

// Configured returns the settings of a configured mail domain.
func (m *Domains) Configured(name string) (config.Domain, bool) {
	d, ok := m.configured[name]
	return d, ok
}

// All lists the configured mail domains in configuration order.
func (m *Domains) All() []config.Domain { return m.order }

// custom returns the administrator of a registered custom domain. When the domain that hosts it
// leaves the configuration, it is not managed any more either.
func (m *Domains) custom(ctx context.Context, name string) (admin string, verified bool, err error) {
	if m.registry == nil {
		return "", false, provider.ErrUnmanaged
	}
	host, verified, err := m.registry.CustomDomain(ctx, name)
	if err != nil {
		return "", false, err
	}
	d, ok := m.configured[host]
	if !ok {
		return "", false, provider.ErrUnmanaged
	}
	return d.AdminSubject, verified, nil
}

// Authorize allows work on the accounts and groups of a domain: a configured one, or a custom one
// whose owner has proved control of it.
func (m *Domains) Authorize(ctx context.Context, name string) (string, error) {
	if d, ok := m.configured[name]; ok {
		return d.AdminSubject, nil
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

// AuthorizeDomain allows adding, verifying and deleting a custom domain itself. A configured mail
// domain is never a target of these.
func (m *Domains) AuthorizeDomain(ctx context.Context, name string) (string, error) {
	if _, ok := m.configured[name]; ok {
		return "", provider.ErrUnmanaged
	}
	admin, _, err := m.custom(ctx, name)
	return admin, err
}

// DB is the Registry on the mail database.
type DB struct{ Client *ent.Client }

func (r DB) CustomDomain(ctx context.Context, name string) (string, bool, error) {
	d, err := r.Client.Domain.Query().Where(domain.Name(name), domain.ReleasedAtIsNil()).Only(ctx)
	if ent.IsNotFound(err) {
		return "", false, provider.ErrUnmanaged
	}
	if err != nil {
		return "", false, provider.ErrTemporary
	}
	return d.HostDomain, d.VerifiedAt != nil, nil
}
