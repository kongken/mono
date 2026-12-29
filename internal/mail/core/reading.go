package core

import (
	"context"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/kongken/mono/internal/mail/provider"
)

const (
	defaultThreads = 20
	maxThreads     = 50
	maxQuery       = 500
)

// Gmail's own identifiers. They go into URLs, so anything else is refused here.
var (
	gmailID   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	gmailPart = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,4}){0,15}$`)
)

// reading resolves the caller's mailbox to the account mail is read from.
func (s *Service) reading(ctx context.Context, userID, mailboxID string) (provider.Account, error) {
	m, err := s.Active(ctx, userID, mailboxID)
	if err != nil {
		return provider.Account{}, err
	}
	return account(m), nil
}

func (s *Service) Labels(ctx context.Context, userID, mailboxID string) ([]provider.Label, error) {
	a, err := s.reading(ctx, userID, mailboxID)
	if err != nil {
		return nil, err
	}
	labels, err := s.dir.ListLabels(ctx, a)
	return labels, ProviderError(err)
}

func (s *Service) Threads(ctx context.Context, userID, mailboxID string, q provider.ThreadQuery) ([]provider.ThreadSummary, string, error) {
	a, err := s.reading(ctx, userID, mailboxID)
	if err != nil {
		return nil, "", err
	}
	q.Query = strings.TrimSpace(q.Query)
	switch {
	case q.LabelID != "" && !gmailID.MatchString(q.LabelID):
		return nil, "", invalid("invalid_label", "the label is not valid")
	case q.PageToken != "" && !gmailID.MatchString(q.PageToken):
		return nil, "", invalid("invalid_page_token", "page_token is not valid")
	case !utf8.ValidString(q.Query) || utf8.RuneCountInString(q.Query) > maxQuery:
		return nil, "", invalid("invalid_query", "the search is limited to 500 characters")
	}
	if q.PageSize <= 0 {
		q.PageSize = defaultThreads
	}
	q.PageSize = min(q.PageSize, maxThreads)
	threads, next, err := s.dir.ListThreads(ctx, a, q)
	return threads, next, ProviderError(err)
}

func (s *Service) Thread(ctx context.Context, userID, mailboxID, threadID string) (provider.Thread, error) {
	a, err := s.reading(ctx, userID, mailboxID)
	if err != nil {
		return provider.Thread{}, err
	}
	if !gmailID.MatchString(threadID) {
		return provider.Thread{}, ErrNotFound
	}
	t, err := s.dir.GetThread(ctx, a, threadID)
	return t, ProviderError(err)
}

func (s *Service) OpenAttachment(ctx context.Context, userID, mailboxID, messageID, attachmentID string) (string, io.ReadCloser, error) {
	a, err := s.reading(ctx, userID, mailboxID)
	if err != nil {
		return "", nil, err
	}
	if !gmailID.MatchString(messageID) || !gmailPart.MatchString(attachmentID) {
		return "", nil, ErrNotFound
	}
	name, body, err := s.dir.OpenAttachment(ctx, a, messageID, attachmentID)
	return name, body, ProviderError(err)
}

func (s *Service) OpenMessage(ctx context.Context, userID, mailboxID, messageID string) (io.ReadCloser, error) {
	a, err := s.reading(ctx, userID, mailboxID)
	if err != nil {
		return nil, err
	}
	if !gmailID.MatchString(messageID) {
		return nil, ErrNotFound
	}
	body, err := s.dir.OpenMessage(ctx, a, messageID)
	return body, ProviderError(err)
}
