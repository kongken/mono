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

// reading resolves the caller's mailbox to the account something is read from. bad is what is wrong
// with the other arguments: only the owner is told, and before Google is asked anything.
func (s *Service) reading(ctx context.Context, userID, mailboxID string, bad error) (provider.Account, error) {
	m, err := s.Active(ctx, userID, mailboxID)
	if err == nil {
		err = bad
	}
	if err != nil {
		return provider.Account{}, err
	}
	return account(m), s.verify(ctx, m, verifiedFor)
}

// known is ErrNotFound unless every part of an address inside Gmail is well-formed.
func known(ok bool) error {
	if !ok {
		return ErrNotFound
	}
	return nil
}

func (s *Service) Labels(ctx context.Context, userID, mailboxID string) ([]provider.Label, error) {
	a, err := s.reading(ctx, userID, mailboxID, nil)
	if err != nil {
		return nil, err
	}
	labels, err := s.dir.ListLabels(ctx, a)
	return labels, ProviderError(err)
}

func (s *Service) Threads(ctx context.Context, userID, mailboxID string, q provider.ThreadQuery) ([]provider.ThreadSummary, string, error) {
	q.Query = strings.TrimSpace(q.Query)
	var bad error
	switch {
	case q.LabelID != "" && !gmailID.MatchString(q.LabelID):
		bad = invalid("invalid_label", "the label is not valid")
	case q.PageToken != "" && !gmailID.MatchString(q.PageToken):
		bad = invalid("invalid_page_token", "page_token is not valid")
	case !utf8.ValidString(q.Query) || utf8.RuneCountInString(q.Query) > maxQuery:
		bad = invalid("invalid_query", "the search is limited to 500 characters")
	}
	a, err := s.reading(ctx, userID, mailboxID, bad)
	if err != nil {
		return nil, "", err
	}
	if q.PageSize <= 0 {
		q.PageSize = defaultThreads
	}
	q.PageSize = min(q.PageSize, maxThreads)
	threads, next, err := s.dir.ListThreads(ctx, a, q)
	return threads, next, ProviderError(err)
}

func (s *Service) Thread(ctx context.Context, userID, mailboxID, threadID string) (provider.Thread, error) {
	a, err := s.reading(ctx, userID, mailboxID, known(gmailID.MatchString(threadID)))
	if err != nil {
		return provider.Thread{}, err
	}
	t, err := s.dir.GetThread(ctx, a, threadID)
	return t, ProviderError(err)
}

func (s *Service) OpenAttachment(ctx context.Context, userID, mailboxID, messageID, attachmentID string) (string, io.ReadCloser, error) {
	a, err := s.reading(ctx, userID, mailboxID, known(gmailID.MatchString(messageID) && gmailPart.MatchString(attachmentID)))
	if err != nil {
		return "", nil, err
	}
	name, body, err := s.dir.OpenAttachment(ctx, a, messageID, attachmentID)
	return name, body, ProviderError(err)
}

func (s *Service) OpenMessage(ctx context.Context, userID, mailboxID, messageID string) (io.ReadCloser, error) {
	a, err := s.reading(ctx, userID, mailboxID, known(gmailID.MatchString(messageID)))
	if err != nil {
		return nil, err
	}
	body, err := s.dir.OpenMessage(ctx, a, messageID)
	return body, ProviderError(err)
}
