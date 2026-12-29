package google

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/kongken/mono/internal/mail/provider"
)

// One scope per kind of setting, so a missing one only stops its own function.
const (
	scopeUserSecurity    = "https://www.googleapis.com/auth/admin.directory.user.security"
	scopeSettingsBasic   = "https://www.googleapis.com/auth/gmail.settings.basic"
	scopeSettingsSharing = "https://www.googleapis.com/auth/gmail.settings.sharing"
	scopeUsageReports    = "https://www.googleapis.com/auth/admin.reports.usage.readonly"
)

var _ provider.Settings = (*Client)(nil)

// reportDays is how many days back a storage report is looked for; the newest is two or three days old.
const reportDays = 7

// security sends a call about the sessions and tokens of an account.
func (c *Client) security(ctx context.Context, a provider.Account, op, method, path string, out any) error {
	g, err := c.authorize(ctx, a.Email)
	if err != nil {
		return err
	}
	if err = known(op, a); err != nil {
		return err
	}
	return c.send(ctx, g, call{op: op, method: method, scope: scopeUserSecurity, url: c.userURL(a) + path, out: out})
}

// settings sends a call about the Gmail settings, acting as the owner.
func (c *Client) settings(ctx context.Context, a provider.Account, op, method, scope, path string, in, out any) error {
	g, err := c.authorize(ctx, a.Email)
	if err != nil {
		return err
	}
	return c.send(ctx, g, call{op: op, method: method, scope: scope, subject: a.Email, url: c.endpoints.Gmail + "/users/me/settings/" + path, in: in, out: out})
}

func (c *Client) GetProfile(ctx context.Context, a provider.Account) (provider.Profile, error) {
	g, err := c.authorize(ctx, a.Email)
	if err != nil {
		return provider.Profile{}, err
	}
	var u struct {
		Enrolled bool `json:"isEnrolledIn2Sv"`
		Enforced bool `json:"isEnforcedIn2Sv"`
	}
	err = c.send(ctx, g, call{op: "users.get", method: http.MethodGet, scope: scopeDirectoryUser, url: c.userURL(a) + "?fields=isEnrolledIn2Sv,isEnforcedIn2Sv", out: &u})
	return provider.Profile{TwoStepEnrolled: u.Enrolled, TwoStepEnforced: u.Enforced}, err
}

func (c *Client) UpdateName(ctx context.Context, a provider.Account, given, family string) error {
	return c.patchUser(ctx, "users.name", a, map[string]any{"name": userName{given, family}})
}

func (c *Client) ListAliases(ctx context.Context, a provider.Account) ([]string, error) {
	g, err := c.authorize(ctx, a.Email)
	if err != nil {
		return nil, err
	}
	var res struct {
		Aliases []struct {
			Alias string `json:"alias"`
		} `json:"aliases"`
	}
	if err = c.send(ctx, g, call{op: "users.aliases.list", method: http.MethodGet, scope: scopeDirectoryUser, url: c.userURL(a) + "/aliases", out: &res}); err != nil {
		return nil, err
	}
	var out []string
	for _, x := range res.Aliases {
		out = append(out, strings.ToLower(x.Alias))
	}
	return out, nil
}

func (c *Client) GetForwarding(ctx context.Context, a provider.Account) (provider.Forwarding, error) {
	var auto struct {
		Enabled     bool   `json:"enabled"`
		Email       string `json:"emailAddress"`
		Disposition string `json:"disposition"`
	}
	if err := c.settings(ctx, a, "settings.getAutoForwarding", http.MethodGet, scopeSettingsBasic, "autoForwarding", nil, &auto); err != nil {
		return provider.Forwarding{}, err
	}
	var list struct {
		Addresses []forwardingAddress `json:"forwardingAddresses"`
	}
	if err := c.settings(ctx, a, "settings.forwardingAddresses.list", http.MethodGet, scopeSettingsBasic, "forwardingAddresses", nil, &list); err != nil {
		return provider.Forwarding{}, err
	}
	f := provider.Forwarding{Enabled: auto.Enabled, Address: auto.Email, Disposition: provider.Disposition(auto.Disposition)}
	for _, x := range list.Addresses {
		f.Addresses = append(f.Addresses, x.provider())
	}
	return f, nil
}

type forwardingAddress struct {
	Email  string `json:"forwardingEmail"`
	Status string `json:"verificationStatus,omitempty"`
}

func (f forwardingAddress) provider() provider.ForwardingAddress {
	return provider.ForwardingAddress{Email: f.Email, Verified: f.Status == "accepted"}
}

func (c *Client) AddForwardingAddress(ctx context.Context, a provider.Account, address string) (provider.ForwardingAddress, error) {
	var out forwardingAddress
	err := c.settings(ctx, a, "settings.forwardingAddresses.create", http.MethodPost, scopeSettingsSharing, "forwardingAddresses", forwardingAddress{Email: address}, &out)
	return out.provider(), err
}

func (c *Client) SetForwarding(ctx context.Context, a provider.Account, f provider.Forwarding) error {
	in := map[string]any{"enabled": f.Enabled}
	if f.Enabled {
		in["emailAddress"], in["disposition"] = f.Address, string(f.Disposition)
	}
	return c.settings(ctx, a, "settings.updateAutoForwarding", http.MethodPut, scopeSettingsSharing, "autoForwarding", in, nil)
}

type vacation struct {
	Enabled      bool   `json:"enableAutoReply"`
	Subject      string `json:"responseSubject"`
	Text         string `json:"responseBodyPlainText"`
	HTML         string `json:"responseBodyHtml,omitempty"`
	ContactsOnly bool   `json:"restrictToContacts"`
	DomainOnly   bool   `json:"restrictToDomain"`
	Start        string `json:"startTime,omitempty"`
	End          string `json:"endTime,omitempty"`
}

func millis(s string) time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n == 0 {
		return time.Time{}
	}
	return time.UnixMilli(n).UTC()
}

func toMillis(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return strconv.FormatInt(t.UnixMilli(), 10)
}

func (v vacation) provider() provider.Vacation {
	return provider.Vacation{Enabled: v.Enabled, Subject: v.Subject, Body: v.Text, Formatted: v.HTML != "", Start: millis(v.Start), End: millis(v.End), ContactsOnly: v.ContactsOnly, DomainOnly: v.DomainOnly}
}

func (c *Client) GetVacation(ctx context.Context, a provider.Account) (provider.Vacation, error) {
	var v vacation
	err := c.settings(ctx, a, "settings.getVacation", http.MethodGet, scopeSettingsBasic, "vacation", nil, &v)
	return v.provider(), err
}

func (c *Client) SetVacation(ctx context.Context, a provider.Account, v provider.Vacation) (provider.Vacation, error) {
	in := vacation{Enabled: v.Enabled, Subject: v.Subject, Text: v.Body, ContactsOnly: v.ContactsOnly, DomainOnly: v.DomainOnly, Start: toMillis(v.Start), End: toMillis(v.End)}
	var out vacation
	err := c.settings(ctx, a, "settings.updateVacation", http.MethodPut, scopeSettingsBasic, "vacation", in, &out)
	return out.provider(), err
}

func (c *Client) SignOut(ctx context.Context, a provider.Account) error {
	return c.security(ctx, a, "users.signOut", http.MethodPost, "/signOut", nil)
}

func (c *Client) ListAppTokens(ctx context.Context, a provider.Account) ([]provider.AppToken, error) {
	var res struct {
		Items []struct {
			ClientID string   `json:"clientId"`
			Name     string   `json:"displayText"`
			Scopes   []string `json:"scopes"`
		} `json:"items"`
	}
	if err := c.security(ctx, a, "tokens.list", http.MethodGet, "/tokens", &res); err != nil {
		return nil, err
	}
	var out []provider.AppToken
	for _, t := range res.Items {
		out = append(out, provider.AppToken{ClientID: t.ClientID, Name: t.Name, Scopes: t.Scopes})
	}
	return out, nil
}

func (c *Client) RevokeAppToken(ctx context.Context, a provider.Account, clientID string) error {
	return c.security(ctx, a, "tokens.delete", http.MethodDelete, "/tokens/"+seg(clientID), nil)
}

func (c *Client) GetStorage(ctx context.Context, a provider.Account) (provider.Storage, error) {
	g, err := c.authorize(ctx, a.Email)
	if err != nil {
		return provider.Storage{}, err
	}
	if err = known("usageReports.get", a); err != nil {
		return provider.Storage{}, err
	}
	query := url.Values{"parameters": {"accounts:used_quota_in_mb,accounts:gmail_used_quota_in_mb,accounts:total_quota_in_mb"}}.Encode()
	today := time.Now().UTC()
	for back := 1; back <= reportDays; back++ {
		day := today.AddDate(0, 0, -back)
		var res struct {
			Reports []struct {
				Parameters []struct {
					Name string `json:"name"`
					Int  string `json:"intValue"`
				} `json:"parameters"`
			} `json:"usageReports"`
		}
		err = c.send(ctx, g, call{op: "usageReports.get", method: http.MethodGet, scope: scopeUsageReports, out: &res,
			url: c.endpoints.Reports + "/usage/users/" + seg(a.ProviderID) + "/dates/" + day.Format(time.DateOnly) + "?" + query})
		if errors.Is(err, provider.ErrInvalid) { // no report for this day yet
			continue
		}
		if err != nil {
			return provider.Storage{}, err
		}
		if len(res.Reports) == 0 || len(res.Reports[0].Parameters) == 0 {
			continue
		}
		s := provider.Storage{AsOf: day}
		for _, p := range res.Reports[0].Parameters {
			mb, perr := strconv.ParseInt(p.Int, 10, 64)
			if perr != nil || mb < 0 {
				continue
			}
			switch p.Name {
			case "accounts:used_quota_in_mb":
				s.Used = mb << 20
			case "accounts:gmail_used_quota_in_mb":
				s.Mail = mb << 20
			case "accounts:total_quota_in_mb":
				s.Total = mb << 20
			}
		}
		return s, nil
	}
	return provider.Storage{}, &Error{Op: "usageReports.get", Reason: "no_report", kind: provider.ErrNotReady}
}
