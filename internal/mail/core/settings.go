package core

import (
	"context"
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/provider"
	"google.golang.org/grpc/codes"
)

const (
	maxNameLength    = 60
	maxReplySubject  = 250
	maxReplyBody     = 10000
	maxAddressLength = 320
)

var clientIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,200}$`)

// sensitive runs a change of the account that belongs on record, whatever its result.
func (s *Service) sensitive(ctx context.Context, userID, id, action string, do func(provider.Account) error) error {
	m, err := s.Active(ctx, userID, id)
	if err != nil {
		return err
	}
	if err = s.verify(ctx, m, 0); err == nil {
		err = ProviderError(do(account(m)))
	}
	if err != nil {
		return s.refused(ctx, User(userID), action, mailboxTarget(id), err)
	}
	s.Audit(ctx, User(userID), action, mailboxTarget(id), "ok")
	return nil
}

func cleanName(v string) (string, error) {
	v = strings.TrimSpace(v)
	if n := utf8.RuneCountInString(v); n < 1 || n > maxNameLength || !utf8.ValidString(v) || strings.ContainsFunc(v, func(r rune) bool { return unicode.IsControl(r) || r == '<' || r == '>' }) {
		return "", invalid("invalid_name", "both names must be 1-60 characters without control characters or angle brackets")
	}
	return v, nil
}

// UpdateName changes the name mails are sent under.
func (s *Service) UpdateName(ctx context.Context, userID, id, given, family string) (*ent.Mailbox, error) {
	if _, err := s.Active(ctx, userID, id); err != nil {
		return nil, err
	}
	given, err := cleanName(given)
	if err != nil {
		return nil, err
	}
	if family, err = cleanName(family); err != nil {
		return nil, err
	}
	if err = s.sensitive(ctx, userID, id, "mailbox.update_name", func(a provider.Account) error { return s.dir.UpdateName(ctx, a, given, family) }); err != nil {
		return nil, err
	}
	if err = s.db.Mailbox.UpdateOneID(id).SetGivenName(given).SetFamilyName(family).Exec(ctx); err != nil {
		return nil, err
	}
	return s.Owned(ctx, userID, id)
}

func (s *Service) Aliases(ctx context.Context, userID, id string) ([]string, error) {
	a, err := s.reading(ctx, userID, id, nil)
	if err != nil {
		return nil, err
	}
	aliases, err := s.dir.ListAliases(ctx, a)
	return aliases, ProviderError(err)
}

func (s *Service) Profile(ctx context.Context, userID, id string) (provider.Profile, error) {
	a, err := s.reading(ctx, userID, id, nil)
	if err != nil {
		return provider.Profile{}, err
	}
	p, err := s.dir.GetProfile(ctx, a)
	return p, ProviderError(err)
}

func (s *Service) Forwarding(ctx context.Context, userID, id string) (provider.Forwarding, error) {
	a, err := s.reading(ctx, userID, id, nil)
	if err != nil {
		return provider.Forwarding{}, err
	}
	f, err := s.dir.GetForwarding(ctx, a)
	return f, ProviderError(err)
}

// normalizeAddress accepts a plain mail address, without a display name.
func normalizeAddress(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	a, err := mail.ParseAddress(raw)
	if err != nil || a.Name != "" || a.Address != raw || len(raw) > maxAddressLength || strings.ContainsAny(raw, " <>\"") {
		return "", false
	}
	local, domain, _ := strings.Cut(raw, "@")
	if !strings.Contains(domain, ".") {
		return "", false
	}
	return local + "@" + strings.ToLower(domain), true
}

// SetForwarding turns forwarding on or off. A target nobody confirmed yet is registered, which
// makes Google ask its owner, and forwarding stays as it was; the result then shows the target as
// not verified.
func (s *Service) SetForwarding(ctx context.Context, userID, id string, f provider.Forwarding) (provider.Forwarding, error) {
	m, err := s.Active(ctx, userID, id)
	if err != nil {
		return provider.Forwarding{}, err
	}
	a := account(m)
	if !f.Enabled {
		err = s.sensitive(ctx, userID, id, "mailbox.forwarding_off", func(a provider.Account) error { return s.dir.SetForwarding(ctx, a, provider.Forwarding{}) })
		if err != nil {
			return provider.Forwarding{}, err
		}
		return s.Forwarding(ctx, userID, id)
	}
	target, ok := normalizeAddress(f.Address)
	if !ok || strings.EqualFold(target, m.Email) {
		return provider.Forwarding{}, invalid("invalid_forwarding_address", "forwarding needs another valid mail address")
	}
	switch f.Disposition {
	case provider.DispositionKeep, provider.DispositionMarkRead, provider.DispositionArchive, provider.DispositionTrash:
	default:
		return provider.Forwarding{}, invalid("invalid_disposition", "choose what happens to the copy in the mailbox")
	}
	confirmed := false
	err = s.sensitive(ctx, userID, id, "mailbox.forwarding_request", func(provider.Account) error {
		cur, err := s.dir.GetForwarding(ctx, a)
		if err != nil {
			return err
		}
		for _, x := range cur.Addresses {
			if strings.EqualFold(x.Email, target) {
				confirmed = x.Verified
				return nil
			}
		}
		added, err := s.dir.AddForwardingAddress(ctx, a, target)
		confirmed = added.Verified
		return err
	})
	if err != nil {
		return provider.Forwarding{}, err
	}
	if confirmed {
		err = s.sensitive(ctx, userID, id, "mailbox.forwarding_on", func(provider.Account) error {
			return s.dir.SetForwarding(ctx, a, provider.Forwarding{Enabled: true, Address: target, Disposition: f.Disposition})
		})
		if err != nil {
			return provider.Forwarding{}, err
		}
	}
	return s.Forwarding(ctx, userID, id)
}

func (s *Service) Vacation(ctx context.Context, userID, id string) (provider.Vacation, error) {
	a, err := s.reading(ctx, userID, id, nil)
	if err != nil {
		return provider.Vacation{}, err
	}
	v, err := s.dir.GetVacation(ctx, a)
	return v, ProviderError(err)
}

func (s *Service) SetVacation(ctx context.Context, userID, id string, v provider.Vacation) (provider.Vacation, error) {
	if _, err := s.Active(ctx, userID, id); err != nil {
		return provider.Vacation{}, err
	}
	v.Subject = strings.TrimSpace(v.Subject)
	switch {
	case !utf8.ValidString(v.Subject) || !utf8.ValidString(v.Body) || utf8.RuneCountInString(v.Subject) > maxReplySubject ||
		utf8.RuneCountInString(v.Body) > maxReplyBody || strings.ContainsAny(v.Subject, "\r\n"):
		return provider.Vacation{}, invalid("invalid_vacation", "the subject is limited to 250 characters on one line, the text to 10000")
	case v.Enabled && v.Subject == "" && strings.TrimSpace(v.Body) == "":
		return provider.Vacation{}, invalid("empty_vacation", "an automatic reply needs a subject or a text")
	case !v.Start.IsZero() && !v.End.IsZero() && !v.End.After(v.Start):
		return provider.Vacation{}, invalid("invalid_period", "the end must be later than the start")
	}
	var out provider.Vacation
	err := s.sensitive(ctx, userID, id, "mailbox.vacation", func(a provider.Account) error {
		var err error
		out, err = s.dir.SetVacation(ctx, a, v)
		return err
	})
	return out, err
}

// SignOut ends the sessions of the Workspace account.
func (s *Service) SignOut(ctx context.Context, userID, id string) error {
	return s.sensitive(ctx, userID, id, "mailbox.sign_out", func(a provider.Account) error { return s.dir.SignOut(ctx, a) })
}

func (s *Service) AppTokens(ctx context.Context, userID, id string) ([]provider.AppToken, error) {
	a, err := s.reading(ctx, userID, id, nil)
	if err != nil {
		return nil, err
	}
	tokens, err := s.dir.ListAppTokens(ctx, a)
	return tokens, ProviderError(err)
}

func (s *Service) RevokeAppToken(ctx context.Context, userID, id, clientID string) error {
	if _, err := s.Active(ctx, userID, id); err != nil {
		return err
	}
	if !clientIDPattern.MatchString(clientID) || strings.Trim(clientID, ".") == "" {
		return refuse(codes.NotFound, "app_not_found", "no such application")
	}
	return s.sensitive(ctx, userID, id, "mailbox.revoke_app", func(a provider.Account) error {
		if err := s.dir.RevokeAppToken(ctx, a, clientID); !errors.Is(err, provider.ErrNotFound) {
			return err
		}
		return nil // revoked already
	})
}

func (s *Service) Storage(ctx context.Context, userID, id string) (provider.Storage, error) {
	a, err := s.reading(ctx, userID, id, nil)
	if err != nil {
		return provider.Storage{}, err
	}
	u, err := s.dir.GetStorage(ctx, a)
	return u, ProviderError(err)
}
