package google

import (
	"context"
	"net/http"
	"strings"

	"github.com/kongken/mono/internal/mail/provider"
)

// Scopes are requested one by one, per kind of call.
const scopeDirectoryUser = "https://www.googleapis.com/auth/admin.directory.user"

// markerType is the custom external ID that carries the mailbox ID on accounts this service made.
const markerType = "ozmail"

var _ provider.Directory = (*Client)(nil)

type externalID struct {
	Value      string `json:"value"`
	Type       string `json:"type"`
	CustomType string `json:"customType,omitempty"`
}

type userName struct {
	GivenName  string `json:"givenName"`
	FamilyName string `json:"familyName"`
}

type directoryUser struct {
	ID           string       `json:"id"`
	PrimaryEmail string       `json:"primaryEmail"`
	Suspended    bool         `json:"suspended"`
	ExternalIDs  []externalID `json:"externalIds"`
}

func (u directoryUser) provider() provider.User {
	out := provider.User{ProviderID: u.ID, Email: strings.ToLower(u.PrimaryEmail), Suspended: u.Suspended}
	for _, x := range u.ExternalIDs {
		if x.Type == "custom" && x.CustomType == markerType {
			out.Marker = x.Value
		}
	}
	return out
}

// userURL addresses the account by its immutable ID when it is known.
func (c *Client) userURL(a provider.Account) string {
	key := a.ProviderID
	if key == "" {
		key = a.Email
	}
	return c.endpoints.Directory + "/users/" + seg(key)
}

// known refuses a change to an account whose provider ID is not known: changing by address could
// hit an account this service did not create.
func known(op string, a provider.Account) error {
	if a.ProviderID == "" {
		return &Error{Op: op, Reason: "no_provider_id", kind: provider.ErrInvalid}
	}
	return nil
}

func (c *Client) GetUser(ctx context.Context, a provider.Account) (provider.User, error) {
	g, err := c.authorize(ctx, a.Email)
	if err != nil {
		return provider.User{}, err
	}
	var u directoryUser
	err = c.send(ctx, g, call{op: "users.get", method: http.MethodGet, scope: scopeDirectoryUser,
		url: c.userURL(a) + "?projection=full&fields=id,primaryEmail,suspended,externalIds", out: &u})
	if err != nil {
		return provider.User{}, err
	}
	return u.provider(), nil
}

func (c *Client) CreateUser(ctx context.Context, n provider.NewUser) (provider.User, error) {
	g, err := c.authorize(ctx, n.Email)
	if err != nil {
		return provider.User{}, err
	}
	in := struct {
		PrimaryEmail string       `json:"primaryEmail"`
		Name         userName     `json:"name"`
		Password     string       `json:"password"`
		ExternalIDs  []externalID `json:"externalIds"`
	}{n.Email, userName{n.GivenName, n.FamilyName}, n.Password, []externalID{{Value: n.Marker, Type: "custom", CustomType: markerType}}}
	var u directoryUser
	err = c.send(ctx, g, call{op: "users.insert", method: http.MethodPost, scope: scopeDirectoryUser,
		url: c.endpoints.Directory + "/users", in: in, out: &u})
	if err != nil {
		return provider.User{}, err
	}
	return u.provider(), nil
}

func (c *Client) patchUser(ctx context.Context, op string, a provider.Account, in any) error {
	g, err := c.authorize(ctx, a.Email)
	if err != nil {
		return err
	}
	if err = known(op, a); err != nil {
		return err
	}
	return c.send(ctx, g, call{op: op, method: http.MethodPut, scope: scopeDirectoryUser, url: c.userURL(a), in: in})
}

func (c *Client) SetSuspended(ctx context.Context, a provider.Account, suspended bool) error {
	return c.patchUser(ctx, "users.suspend", a, map[string]any{"suspended": suspended})
}

func (c *Client) SetPassword(ctx context.Context, a provider.Account, password string) error {
	return c.patchUser(ctx, "users.password", a, map[string]any{"password": password, "changePasswordAtNextLogin": false})
}

func (c *Client) DeleteUser(ctx context.Context, a provider.Account) error {
	g, err := c.authorize(ctx, a.Email)
	if err != nil {
		return err
	}
	if err = known("users.delete", a); err != nil {
		return err
	}
	return c.send(ctx, g, call{op: "users.delete", method: http.MethodDelete, scope: scopeDirectoryUser, url: c.userURL(a)})
}
