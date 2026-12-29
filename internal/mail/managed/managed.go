// Package managed knows the domains this service may touch in Workspace: the configured mail
// domains and nothing else. It never asks Google which domains exist.
package managed

import (
	"context"

	"github.com/kongken/mono/internal/mail/config"
	"github.com/kongken/mono/internal/mail/provider"
)

// Domains answers whether a domain is managed.
type Domains struct {
	configured map[string]config.Domain
	order      []config.Domain
}

func New(domains []config.Domain) *Domains {
	m := &Domains{configured: map[string]config.Domain{}, order: domains}
	for _, d := range domains {
		m.configured[d.Domain] = d
	}
	return m
}

// Configured returns the settings of a configured mail domain.
func (m *Domains) Configured(domain string) (config.Domain, bool) {
	d, ok := m.configured[domain]
	return d, ok
}

// All lists the configured mail domains in configuration order.
func (m *Domains) All() []config.Domain { return m.order }

// Authorize implements google.Authorizer. The match is exact: a subdomain of a managed domain is
// a different domain.
func (m *Domains) Authorize(_ context.Context, domain string) (string, error) {
	if d, ok := m.configured[domain]; ok {
		return d.AdminSubject, nil
	}
	return "", provider.ErrUnmanaged
}
