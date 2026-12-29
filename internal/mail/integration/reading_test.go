package integration

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/mail/fakegoogle"
	"github.com/kongken/mono/internal/mail/provider"
)

// Every way to read, with one mailbox ID.
func (w *world) reads(user, id string) map[string]error {
	ctx := w.ctx()
	_, labels := w.core.Labels(ctx, user, id)
	_, _, threads := w.core.Threads(ctx, user, id, provider.ThreadQuery{})
	_, thread := w.core.Thread(ctx, user, id, "t1")
	_, a, attachment := w.core.OpenAttachment(ctx, user, id, "m1", "1")
	m, message := w.core.OpenMessage(ctx, user, id, "m1")
	if attachment == nil {
		_ = a.Close()
	}
	if message == nil {
		_ = m.Close()
	}
	return map[string]error{"labels": labels, "threads": threads, "thread": thread, "attachment": attachment, "message": message}
}

func TestReadingNeedsAnActiveMailboxOfOnesOwn(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.provisioned(user, "reader", 10*day)
	w.fake.Deliver("reader@"+mainDomain, fakegoogle.Mail{ID: "m1", Thread: "t1", Labels: []string{"INBOX"}, Subject: "hello", Text: "body", Files: []fakegoogle.File{{Name: "a.txt", Data: []byte("a")}}, Raw: []byte("raw")})
	for name, err := range w.reads(user, id) {
		if err != nil {
			t.Errorf("the owner reading %s: %v", name, err)
		}
	}
	before := w.fake.Total()
	for name, err := range w.reads(uuid.NewString(), id) {
		if err == nil {
			t.Errorf("a stranger can read %s", name)
			continue
		}
		w.refused(err, "not_found")
	}
	// Expired at this very moment, before the sweeper ran.
	w.clock.advance(10 * day)
	for _, err := range w.reads(user, id) {
		w.refused(err, "mailbox_not_active")
	}
	if w.fake.Total() != before {
		t.Fatal("a refused call reached Google")
	}
}

func TestReadingChecksItsArguments(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.provisioned(user, "reader", 10*day)
	before := w.fake.Total()
	list := func(q provider.ThreadQuery) error { _, _, err := w.core.Threads(w.ctx(), user, id, q); return err }
	w.refused(list(provider.ThreadQuery{LabelID: "a/b"}), "invalid_label")
	w.refused(list(provider.ThreadQuery{PageToken: "../x"}), "invalid_page_token")
	w.refused(list(provider.ThreadQuery{Query: strings.Repeat("字", 501)}), "invalid_query")
	_, err := w.core.Thread(w.ctx(), user, id, "../../me/settings")
	w.refused(err, "not_found")
	_, err = w.core.OpenMessage(w.ctx(), user, id, "a?b")
	w.refused(err, "not_found")
	_, _, err = w.core.OpenAttachment(w.ctx(), user, id, "m1", "ANG-1")
	w.refused(err, "not_found")
	if w.fake.Total() != before {
		t.Fatal("a refused call reached Google")
	}
	for asked, want := range map[int]string{0: "20", 7: "7", 50: "50", 500: "50"} {
		w.must(list(provider.ThreadQuery{PageSize: asked}))
		reqs := w.fake.Requests()
		if got := reqs[len(reqs)-1].Query.Get("maxResults"); got != want {
			t.Errorf("page size %d became %s, want %s", asked, got, want)
		}
	}
}

// Scenario 12: without the reading scope the rest of the mailbox keeps working.
func TestMissingReadScopeOnlyStopsReading(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.provisioned(user, "reader", 10*day)
	w.fake.DenyScope("https://www.googleapis.com/auth/gmail.readonly")
	for _, err := range w.reads(user, id) {
		w.refused(err, "provider_unauthorized")
	}
	_, err := w.core.SetPassword(w.ctx(), user, id, "correct horse battery")
	w.must(err)
	w.must(w.core.Suspend(w.ctx(), w.admin, id, w.get(id).Revision))
	w.tick()
	if !w.account("reader@" + mainDomain).Suspended {
		t.Fatal("the directory functions stopped as well")
	}
}
