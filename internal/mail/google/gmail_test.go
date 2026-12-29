package google_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kongken/mono/internal/mail/fakegoogle"
	"github.com/kongken/mono/internal/mail/google"
	"github.com/kongken/mono/internal/mail/provider"
)

const readScope = "https://www.googleapis.com/auth/gmail.readonly"

func reading(t *testing.T) (*fakegoogle.Server, *google.Client, provider.Account) {
	t.Helper()
	fake := fakegoogle.New(t)
	u := fake.AddUser(fakegoogle.User{Email: "reader@" + domain, Password: "irrelevant"})
	return fake, fake.Client(t, domains()), provider.Account{Email: u.Email, ProviderID: u.ID}
}

func TestReadingIsReadOnly(t *testing.T) {
	fake, c, a := reading(t)
	at := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	fake.SetLabels(a.Email, fakegoogle.Label{ID: "Label_1", Name: "旅行"}, fakegoogle.Label{ID: "Label_2", Name: "hidden", Hidden: true})
	fake.Deliver(a.Email,
		fakegoogle.Mail{ID: "m1", Thread: "t1", Labels: []string{"INBOX"}, From: `"Ann Example" <ann@example.com>`, To: "reader@" + domain, Subject: "=?GB2312?B?xOO6ww==?=", Date: at, Text: "a & b"},
		fakegoogle.Mail{ID: "m2", Thread: "t1", Labels: []string{"INBOX", "UNREAD"}, From: "bob@example.com", To: "Ann <ann@example.com>, reader@" + domain, Cc: "not an address", Subject: "Re: hi", Date: at.Add(time.Hour),
			Text: "\xc4\xe3\xba\xc3", HTML: "<p>\xc4\xe3\xba\xc3</p>", Charset: "gb2312", Files: []fakegoogle.File{{Name: "=?UTF-8?B?5oql6KGoLnBkZg==?=", Type: "application/pdf", Data: []byte("%PDF")}}},
		fakegoogle.Mail{ID: "m3", Thread: "t2", Labels: []string{"SPAM"}, From: "spam@example.net", Subject: "win", Date: at, Text: "spam"},
	)
	before := fmt.Sprint(fake.Mailbox(a.Email))

	labels, err := c.ListLabels(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(labels); got != "[{INBOX INBOX true} {STARRED STARRED true} {IMPORTANT IMPORTANT true} {SENT SENT true} {DRAFT DRAFT true} {SPAM SPAM true} {TRASH TRASH true} {Label_1 旅行 false}]" {
		t.Fatalf("labels %s", got)
	}
	threads, next, err := c.ListThreads(t.Context(), a, provider.ThreadQuery{PageSize: 20})
	if err != nil || next != "" || len(threads) != 1 {
		t.Fatalf("threads %+v %q %v", threads, next, err)
	}
	if s := threads[0]; s.Subject != "你好" || fmt.Sprint(s.Senders) != "[Ann Example bob@example.com]" || !s.Unread || s.Messages != 2 || !s.Date.Equal(at.Add(time.Hour)) {
		t.Fatalf("summary %+v", s)
	}
	spam, _, err := c.ListThreads(t.Context(), a, provider.ThreadQuery{PageSize: 20, LabelID: "SPAM"})
	if err != nil || len(spam) != 1 || spam[0].ID != "t2" {
		t.Fatalf("spam %+v %v", spam, err)
	}
	thread, err := c.GetThread(t.Context(), a, "t1")
	if err != nil || len(thread.Messages) != 2 || thread.Subject != "你好" {
		t.Fatalf("thread %+v %v", thread, err)
	}
	m := thread.Messages[1]
	if m.Text != "你好" || m.HTML != "<p>你好</p>" || !m.Unread || len(m.To) != 2 || m.To[0].Name != "Ann" || m.Cc[0].Name != "not an address" {
		t.Fatalf("message %+v", m)
	}
	if len(m.Attachments) != 1 || m.Attachments[0] != (provider.Attachment{ID: "1", Filename: "报表.pdf", ContentType: "application/pdf", Size: 4}) {
		t.Fatalf("attachments %+v", m.Attachments)
	}
	if after := fmt.Sprint(fake.Mailbox(a.Email)); after != before {
		t.Fatalf("reading changed the mailbox:\n%s\n%s", before, after)
	}
	for _, r := range fake.Requests() {
		if r.Method != http.MethodGet || r.Scope != readScope || r.Subject != a.Email {
			t.Fatalf("call %+v", r)
		}
	}
}

func TestLargeBodiesAreLeftOut(t *testing.T) {
	fake, c, a := reading(t)
	fake.Deliver(a.Email, fakegoogle.Mail{ID: "m1", Thread: "t1", Text: "short", HTML: strings.Repeat("x", 2<<20+1)})
	thread, err := c.GetThread(t.Context(), a, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if m := thread.Messages[0]; !m.Truncated || m.HTML != "" || m.Text != "short" {
		t.Fatalf("truncated %v, html %d bytes, text %q", m.Truncated, len(m.HTML), m.Text)
	}
	// Many bodies together stay within one internal message.
	for i := range 6 {
		fake.Deliver(a.Email, fakegoogle.Mail{ID: fmt.Sprintf("b%d", i), Thread: "t2", Text: strings.Repeat("y", 2<<20)})
	}
	thread, err = c.GetThread(t.Context(), a, "t2")
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, m := range thread.Messages {
		total += len(m.Text)
	}
	if total != 8<<20 || !thread.Messages[5].Truncated {
		t.Fatalf("%d bytes of bodies", total)
	}
}

func TestContentStreamsUpToTheLimit(t *testing.T) {
	fake, c, a := reading(t)
	full := bytes.Repeat([]byte("0123456789abcdef"), provider.MaxContent/16)
	fake.Deliver(a.Email,
		fakegoogle.Mail{ID: "m1", Thread: "t1", Text: "x", Files: []fakegoogle.File{{Name: "full.bin", Data: full}, {Name: "over.bin", Data: append(full, '!')}, {Name: "empty.bin"}}, Raw: full},
		fakegoogle.Mail{ID: "m2", Thread: "t2", Raw: append(full, '!')},
		// The estimate is only an estimate; the stream itself is limited too.
		fakegoogle.Mail{ID: "m3", Thread: "t3", Raw: append(full, '!'), SizeEstimate: 10},
	)
	open := func(id string) (string, []byte, error) {
		name, body, err := c.OpenAttachment(t.Context(), a, "m1", id)
		if err != nil {
			return "", nil, err
		}
		defer body.Close()
		b, err := io.ReadAll(body)
		return name, b, err
	}
	if name, b, err := open("1"); err != nil || name != "full.bin" || !bytes.Equal(b, full) {
		t.Fatalf("%s: %d bytes, %v", name, len(b), err)
	}
	if _, _, err := open("2"); !errors.Is(err, provider.ErrTooLarge) {
		t.Fatalf("over the limit: %v", err)
	}
	if _, b, err := open("3"); err != nil || len(b) != 0 {
		t.Fatalf("empty: %d bytes, %v", len(b), err)
	}
	for _, id := range []string{"0", "0.0", "9", ""} { // containers and bodies are not attachments
		if _, _, err := open(id); !errors.Is(err, provider.ErrNotFound) {
			t.Errorf("part %q: %v", id, err)
		}
	}
	raw := func(id string) ([]byte, error) {
		body, err := c.OpenMessage(t.Context(), a, id)
		if err != nil {
			return nil, err
		}
		defer body.Close()
		return io.ReadAll(body)
	}
	if b, err := raw("m1"); err != nil || !bytes.Equal(b, full) {
		t.Fatalf("raw: %d bytes, %v", len(b), err)
	}
	for _, id := range []string{"m2", "m3"} {
		if _, err := raw(id); !errors.Is(err, provider.ErrTooLarge) {
			t.Errorf("%s over the limit: %v", id, err)
		}
	}
	// A connection that ends early is an error, never a shorter file.
	fake.CutContent(true)
	if _, _, err := open("1"); !errors.Is(err, provider.ErrTemporary) {
		t.Errorf("cut attachment: %v", err)
	}
	if _, err := raw("m1"); !errors.Is(err, provider.ErrTemporary) {
		t.Errorf("cut message: %v", err)
	}
}
