package google

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/kongken/mono/internal/mail/provider"
)

const (
	scopeDirectoryDomain  = "https://www.googleapis.com/auth/admin.directory.domain"
	scopeDirectoryGroup   = "https://www.googleapis.com/auth/admin.directory.group"
	scopeSiteVerification = "https://www.googleapis.com/auth/siteverification"
	// maxPages bounds the lists of groups and members (200 per page).
	maxPages = 10
)

var _ provider.Domains = (*Client)(nil)

// authorizeDomain grants operations on a custom domain itself.
func (c *Client) authorizeDomain(ctx context.Context, name string) (grant, error) {
	if name == "" || strings.Contains(name, "@") {
		return grant{}, provider.ErrUnmanaged
	}
	admin, err := c.auth.AuthorizeDomain(ctx, name)
	if err != nil {
		return grant{}, err
	}
	if admin == "" {
		return grant{}, provider.ErrUnmanaged
	}
	return grant{domain: name, admin: admin}, nil
}

func (c *Client) domainCall(ctx context.Context, name string, r call) error {
	g, err := c.authorizeDomain(ctx, name)
	if err != nil {
		return err
	}
	return c.send(ctx, g, r)
}

func (c *Client) domainsURL() string { return c.endpoints.Directory + "/customer/my_customer/domains" }

func (c *Client) GetDomain(ctx context.Context, name string) (provider.Domain, error) {
	g, err := c.authorizeDomain(ctx, name)
	if err != nil {
		return provider.Domain{}, err
	}
	return c.getDomain(ctx, g)
}

// CheckHosting is the only operation on a domain that is not managed yet, so it makes its grant from
// what the administrator entered. It reads two things and changes nothing: the domain, which the
// Workspace of adminSubject has to have, and an address on it, which shows that accounts may be
// managed. Whether the address has an account does not matter.
func (c *Client) CheckHosting(ctx context.Context, name, adminSubject string) (provider.Domain, error) {
	if name == "" || strings.Contains(name, "@") || domainOf(adminSubject) == adminSubject || domainOf(adminSubject) == "" {
		return provider.Domain{}, provider.ErrUnmanaged
	}
	g := grant{domain: name, admin: adminSubject}
	d, err := c.getDomain(ctx, g)
	if err != nil {
		return provider.Domain{}, err
	}
	var u directoryUser
	err = c.send(ctx, g, call{op: "users.get", method: http.MethodGet, scope: scopeDirectoryUser, url: c.userURL(provider.Account{Email: "postmaster@" + name}) + "?fields=id", out: &u})
	if err != nil && !errors.Is(err, provider.ErrNotFound) {
		return provider.Domain{}, err
	}
	return d, nil
}

func (c *Client) getDomain(ctx context.Context, g grant) (provider.Domain, error) {
	var d struct {
		Name     string `json:"domainName"`
		Verified bool   `json:"verified"`
		Primary  bool   `json:"isPrimary"`
		Created  string `json:"creationTime"`
	}
	if err := c.send(ctx, g, call{op: "domains.get", method: http.MethodGet, scope: scopeDirectoryDomain, url: c.domainsURL() + "/" + seg(g.domain), out: &d}); err != nil {
		return provider.Domain{}, err
	}
	return provider.Domain{Name: strings.ToLower(d.Name), Verified: d.Verified, Primary: d.Primary, CreatedAt: millis(d.Created)}, nil
}

func (c *Client) AddDomain(ctx context.Context, name string) error {
	return c.domainCall(ctx, name, call{op: "domains.insert", method: http.MethodPost, scope: scopeDirectoryDomain, url: c.domainsURL(), in: map[string]string{"domainName": name}})
}

func (c *Client) DeleteDomain(ctx context.Context, name string) error {
	return c.domainCall(ctx, name, call{op: "domains.delete", method: http.MethodDelete, scope: scopeDirectoryDomain, url: c.domainsURL() + "/" + seg(name)})
}

func site(name string) map[string]string {
	return map[string]string{"type": "INET_DOMAIN", "identifier": name}
}

func (c *Client) VerificationToken(ctx context.Context, name string) (string, error) {
	var out struct {
		Token string `json:"token"`
	}
	err := c.domainCall(ctx, name, call{op: "siteVerification.getToken", method: http.MethodPost, scope: scopeSiteVerification, url: c.endpoints.SiteVerification + "/token",
		in: map[string]any{"site": site(name), "verificationMethod": "DNS_TXT"}, out: &out})
	if err == nil && (out.Token == "" || len(out.Token) > 255) {
		err = &Error{Op: "siteVerification.getToken", Reason: "unreadable_response", kind: provider.ErrTemporary}
	}
	return out.Token, err
}

func (c *Client) VerifyDomain(ctx context.Context, name string) error {
	return c.domainCall(ctx, name, call{op: "siteVerification.insert", method: http.MethodPost, scope: scopeSiteVerification,
		url: c.endpoints.SiteVerification + "/webResource?verificationMethod=DNS_TXT", in: map[string]any{"site": site(name)}})
}

func (c *Client) CreateAlias(ctx context.Context, a provider.Account, alias string) error {
	// The alias has to lie on the domain of the account.
	g, err := c.authorize(ctx, a.Email, alias)
	if err != nil {
		return err
	}
	if err = known("users.aliases.insert", a); err != nil {
		return err
	}
	return c.send(ctx, g, call{op: "users.aliases.insert", method: http.MethodPost, scope: scopeDirectoryUser, url: c.userURL(a) + "/aliases", in: map[string]string{"alias": alias}})
}

func (c *Client) DeleteAlias(ctx context.Context, a provider.Account, alias string) error {
	g, err := c.authorize(ctx, a.Email, alias)
	if err != nil {
		return err
	}
	if err = known("users.aliases.delete", a); err != nil {
		return err
	}
	return c.send(ctx, g, call{op: "users.aliases.delete", method: http.MethodDelete, scope: scopeDirectoryUser, url: c.userURL(a) + "/aliases/" + seg(alias)})
}

type directoryGroup struct {
	ID      string `json:"id"`
	Email   string `json:"email"`
	Name    string `json:"name"`
	Members string `json:"directMembersCount"`
}

func (g directoryGroup) provider() provider.Group {
	n, _ := strconv.Atoi(g.Members)
	return provider.Group{ID: g.ID, Email: strings.ToLower(g.Email), Name: g.Name, Members: n}
}

func (c *Client) groupURL(key string) string { return c.endpoints.Directory + "/groups/" + seg(key) }

func (c *Client) ListGroups(ctx context.Context, domain string) ([]provider.Group, error) {
	g, err := c.authorize(ctx, domain)
	if err != nil {
		return nil, err
	}
	var out []provider.Group
	query := url.Values{"domain": {domain}, "maxResults": {"200"}}
	for range maxPages {
		var page struct {
			Groups []directoryGroup `json:"groups"`
			Next   string           `json:"nextPageToken"`
		}
		if err = c.send(ctx, g, call{op: "groups.list", method: http.MethodGet, scope: scopeDirectoryGroup, url: c.endpoints.Directory + "/groups?" + query.Encode(), out: &page}); err != nil {
			return nil, err
		}
		for _, x := range page.Groups {
			if p := x.provider(); domainOf(p.Email) == domain {
				out = append(out, p)
			}
		}
		if page.Next == "" {
			break
		}
		query.Set("pageToken", page.Next)
	}
	return out, nil
}

func (c *Client) CreateGroup(ctx context.Context, email, name string) (provider.Group, error) {
	g, err := c.authorize(ctx, email)
	if err != nil {
		return provider.Group{}, err
	}
	var out directoryGroup
	err = c.send(ctx, g, call{op: "groups.insert", method: http.MethodPost, scope: scopeDirectoryGroup, url: c.endpoints.Directory + "/groups", in: map[string]string{"email": email, "name": name}, out: &out})
	return out.provider(), err
}

func (c *Client) FindGroup(ctx context.Context, email string) (provider.Group, error) {
	g, err := c.authorize(ctx, email)
	if err != nil {
		return provider.Group{}, err
	}
	var out directoryGroup
	if err = c.send(ctx, g, call{op: "groups.get", method: http.MethodGet, scope: scopeDirectoryGroup, url: c.groupURL(email), out: &out}); err != nil {
		return provider.Group{}, err
	}
	p := out.provider()
	if p.Email != email { // found through one of the group's aliases
		return provider.Group{}, &Error{Op: "groups.get", Status: http.StatusNotFound, Reason: "other_address", kind: provider.ErrNotFound}
	}
	return p, nil
}

// group makes sure a group lies on domain before anything is done with it.
func (c *Client) group(ctx context.Context, domain, id string) (grant, error) {
	g, err := c.authorize(ctx, domain)
	if err != nil {
		return grant{}, err
	}
	var x directoryGroup
	if err = c.send(ctx, g, call{op: "groups.get", method: http.MethodGet, scope: scopeDirectoryGroup, url: c.groupURL(id), out: &x}); err != nil {
		return grant{}, err
	}
	if x.ID != id || domainOf(x.provider().Email) != domain {
		return grant{}, &Error{Op: "groups.get", Status: http.StatusNotFound, Reason: "other_domain", kind: provider.ErrNotFound}
	}
	return g, nil
}

func (c *Client) DeleteGroup(ctx context.Context, domain, groupID string) error {
	g, err := c.group(ctx, domain, groupID)
	if err != nil {
		return err
	}
	return c.send(ctx, g, call{op: "groups.delete", method: http.MethodDelete, scope: scopeDirectoryGroup, url: c.groupURL(groupID)})
}

type directoryMember struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

func (c *Client) ListMembers(ctx context.Context, domain, groupID string) ([]provider.Member, error) {
	g, err := c.group(ctx, domain, groupID)
	if err != nil {
		return nil, err
	}
	var out []provider.Member
	query := url.Values{"maxResults": {"200"}}
	for range maxPages {
		var page struct {
			Members []directoryMember `json:"members"`
			Next    string            `json:"nextPageToken"`
		}
		if err = c.send(ctx, g, call{op: "members.list", method: http.MethodGet, scope: scopeDirectoryGroup, url: c.groupURL(groupID) + "/members?" + query.Encode(), out: &page}); err != nil {
			return nil, err
		}
		for _, m := range page.Members {
			out = append(out, provider.Member{ID: m.ID, Email: m.Email})
		}
		if page.Next == "" {
			break
		}
		query.Set("pageToken", page.Next)
	}
	return out, nil
}

func (c *Client) AddMember(ctx context.Context, domain, groupID, email string) (provider.Member, error) {
	g, err := c.group(ctx, domain, groupID)
	if err != nil {
		return provider.Member{}, err
	}
	var out directoryMember
	err = c.send(ctx, g, call{op: "members.insert", method: http.MethodPost, scope: scopeDirectoryGroup, url: c.groupURL(groupID) + "/members", in: map[string]string{"email": email, "role": "MEMBER"}, out: &out})
	return provider.Member{ID: out.ID, Email: out.Email}, err
}

func (c *Client) RemoveMember(ctx context.Context, domain, groupID, memberID string) error {
	g, err := c.group(ctx, domain, groupID)
	if err != nil {
		return err
	}
	return c.send(ctx, g, call{op: "members.delete", method: http.MethodDelete, scope: scopeDirectoryGroup, url: c.groupURL(groupID) + "/members/" + seg(memberID)})
}
