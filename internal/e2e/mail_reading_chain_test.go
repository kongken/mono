package e2e_test

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	mailfake "github.com/kongken/mono/internal/mail/fakegoogle"
	bffmailv1 "github.com/kongken/mono/pkg/proto/bff/mail/v1"
)

// mailOwner registers a user and gives them an active mailbox.
func mailOwner(t *testing.T, h *ChainHarness, admin *Browser, name string) (*Browser, *bffmailv1.AdminMailbox) {
	t.Helper()
	b := h.FreshBrowser()
	id, err := b.Register(t.Context(), name, "", name)
	if err != nil {
		t.Fatal(err)
	}
	return b, grantMailbox(t, h, admin, id, name)
}

// Scenario 10: browse, search, read, download; nothing is marked as read, and there is nothing
// that could change a mailbox.
func TestChainMailReading(t *testing.T) {
	sink := captureLogs(t)
	h := adminHarness(t, loopback, ChainMail{})
	ctx := t.Context()
	owner, box := mailOwner(t, h, mailAdmin(t, h), "reader")
	at := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	big := bytes.Repeat([]byte("0123456789abcdef"), 25<<20/16) // over the 20 MiB of an internal gRPC message
	raw := []byte("Subject: zebra-subject\r\n\r\nzebra-body\r\n")
	h.Google.Deliver(box.GetEmail(), mailfake.Mail{ID: "m1", Thread: "t1", Labels: []string{"INBOX", "UNREAD"}, From: "Ann <ann@example.com>", To: box.GetEmail(), Subject: "zebra-subject", Date: at,
		Text: "zebra-body", HTML: "<p>zebra-body</p>", Raw: raw,
		Files: []mailfake.File{{Name: "../zebra-报表\".pdf", Type: "text/html", Data: big}, {Name: "small.txt", Type: "text/plain", Data: []byte("small")}}})
	for i := range 25 {
		h.Google.Deliver(box.GetEmail(), mailfake.Mail{ID: fmt.Sprintf("x%d", i), Thread: fmt.Sprintf("x%d", i), Labels: []string{"INBOX"}, From: "bob@example.com", Subject: "filler", Date: at.Add(time.Minute), Text: "filler"})
	}
	before := fmt.Sprint(h.Google.Mailbox(box.GetEmail()))
	id := box.GetId()

	labels, err := owner.Messages.ListLabels(ctx, connect.NewRequest(&bffmailv1.ListLabelsRequest{MailboxId: id}))
	if err != nil || len(labels.Msg.GetLabels()) == 0 || labels.Msg.GetLabels()[0].GetId() != "INBOX" {
		t.Fatalf("labels: %v %v", labels, err)
	}
	seen := 0
	token := ""
	for page := 0; ; page++ {
		res, err := owner.Messages.ListThreads(ctx, connect.NewRequest(&bffmailv1.ListThreadsRequest{MailboxId: id, LabelId: "INBOX", PageToken: token}))
		if err != nil {
			t.Fatal(err)
		}
		if page == 0 && len(res.Msg.GetThreads()) != 20 {
			t.Fatalf("the first page has %d conversations", len(res.Msg.GetThreads()))
		}
		seen += len(res.Msg.GetThreads())
		if token = res.Msg.GetNextPageToken(); token == "" {
			break
		}
	}
	if seen != 26 {
		t.Fatalf("%d conversations", seen)
	}
	found, err := owner.Messages.ListThreads(ctx, connect.NewRequest(&bffmailv1.ListThreadsRequest{MailboxId: id, Query: "zebra-body"}))
	if err != nil || len(found.Msg.GetThreads()) != 1 || !found.Msg.GetThreads()[0].GetUnread() {
		t.Fatalf("search: %v %v", found, err)
	}
	thread, err := owner.Messages.GetThread(ctx, connect.NewRequest(&bffmailv1.GetThreadRequest{MailboxId: id, ThreadId: "t1"}))
	if err != nil {
		t.Fatal(err)
	}
	m := thread.Msg.GetMessages()[0]
	if m.GetHtmlBody() != "<p>zebra-body</p>" || m.GetTextBody() != "zebra-body" || !m.GetUnread() || len(m.GetAttachments()) != 2 {
		t.Fatalf("message: %v", m)
	}

	file := owner.download(id, "m1/attachments/"+m.GetAttachments()[0].GetId())
	if file.err != nil || file.status != http.StatusOK || !bytes.Equal(file.body, big) {
		t.Fatalf("attachment: %d, %d bytes, %v", file.status, len(file.body), file.err)
	}
	// Whatever the sender called it, the browser gets a file to save and nothing to render.
	disposition := file.header.Get("Content-Disposition")
	if file.header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(disposition, "attachment;") || strings.ContainsAny(disposition, "/\\\r\n") ||
		file.header.Get("X-Content-Type-Options") != "nosniff" || file.header.Get("Cache-Control") != "no-store" || !strings.HasPrefix(file.header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("headers: %v", file.header)
	}
	if eml := owner.download(id, "m1/raw"); eml.status != http.StatusOK || !bytes.Equal(eml.body, raw) || !strings.Contains(eml.header.Get("Content-Disposition"), "message-m1.eml") {
		t.Fatalf("eml: %d %v", eml.status, eml.header)
	}

	if after := fmt.Sprint(h.Google.Mailbox(box.GetEmail())); after != before {
		t.Fatal("reading changed the mailbox")
	}
	for _, r := range h.Google.Requests() {
		if strings.HasPrefix(r.Path, "/gmail/") && (r.Method != http.MethodGet || r.Scope != "https://www.googleapis.com/auth/gmail.readonly") {
			t.Fatalf("not a read: %+v", r)
		}
	}
	methods := bffmailv1.File_bff_mail_v1_message_proto.Services().ByName("MessageService").Methods()
	for i := range methods.Len() {
		if name := string(methods.Get(i).Name()); !strings.HasPrefix(name, "List") && !strings.HasPrefix(name, "Get") {
			t.Errorf("MessageService.%s is not a read", name)
		}
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		req, _ := http.NewRequest(method, owner.APIURL+"/mail/mailboxes/"+id+"/messages/m1/raw", nil)
		res, err := owner.HTTP.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusNotFound && res.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s answered %d", method, res.StatusCode)
		}
	}
	if logged := sink.String(); logged == "" || strings.Contains(logged, "zebra") || strings.Contains(logged, box.GetEmail()) {
		t.Fatal("the logs name an address, a subject, a body, a file name or a search")
	}
}

func TestChainMailDownloadRefusals(t *testing.T) {
	h := adminHarness(t, loopback, ChainMail{})
	owner, box := mailOwner(t, h, mailAdmin(t, h), "saver")
	data := bytes.Repeat([]byte("x"), 1<<20)
	h.Google.Deliver(box.GetEmail(),
		mailfake.Mail{ID: "m1", Thread: "t1", Text: "x", Files: []mailfake.File{{Name: "a.bin", Data: data}, {Name: "over.bin", Data: make([]byte, 25<<20+1)}}, Raw: data},
		mailfake.Mail{ID: "m2", Thread: "t2", Raw: make([]byte, 25<<20+1)})
	id := box.GetId()
	expect := func(what string, d downloaded, status int, reason string) {
		t.Helper()
		if d.err != nil || d.status != status || !strings.Contains(string(d.body), reason) || len(d.body) > 200 {
			t.Errorf("%s: %d %.80s %v, want %d %s", what, d.status, d.body, d.err, status, reason)
		}
	}
	expect("too large", owner.download(id, "m1/attachments/2"), http.StatusConflict, "too_large")
	expect("too large .eml", owner.download(id, "m2/raw"), http.StatusConflict, "too_large")
	expect("no such message", owner.download(id, "m9/raw"), http.StatusNotFound, "not_found")
	expect("no such part", owner.download(id, "m1/attachments/7"), http.StatusNotFound, "not_found")
	expect("anonymous", h.FreshBrowser().download(id, "m1/raw"), http.StatusUnauthorized, "")
	expect("another page", owner.download(id, "m1/raw", "Origin", "https://evil.example"), http.StatusForbidden, "")
	expect("another site without an origin", owner.download(id, "m1/raw", "Origin", "", "Sec-Fetch-Site", "cross-site"), http.StatusForbidden, "")
	expect("another account's page", owner.download(id, "m1/raw", "X-Kongken-User", "00000000-0000-4000-8000-000000000001"), http.StatusUnauthorized, "")
	// The page's own origin gets a CORS grant, a preflight included; others get none.
	if d := owner.download(id, "m1/raw", "Origin", tripOrigin); d.status != http.StatusOK || d.header.Get("Access-Control-Allow-Origin") != tripOrigin {
		t.Errorf("registered origin: %d %v", d.status, d.header)
	}
	for origin, want := range map[string]int{tripOrigin: http.StatusNoContent, "https://evil.example": http.StatusForbidden} {
		req, _ := http.NewRequest(http.MethodOptions, owner.APIURL+"/mail/mailboxes/"+id+"/messages/m1/raw", nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", "GET")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != want || (res.Header.Get("Access-Control-Allow-Origin") != "") != (want == http.StatusNoContent) {
			t.Errorf("preflight from %s: %d %v", origin, res.StatusCode, res.Header)
		}
	}
	// Google's connection ends in the middle: the browser must see a failed download, not a short file.
	h.Google.CutContent(true)
	if d := owner.download(id, "m1/raw"); d.err == nil {
		t.Errorf("a cut download looks complete: %d, %d bytes", d.status, len(d.body))
	}
}

// Scenario 12: without the reading scope, reading says so and the settings still work.
func TestChainMailWithoutReadScope(t *testing.T) {
	h := adminHarness(t, loopback, ChainMail{})
	owner, box := mailOwner(t, h, mailAdmin(t, h), "scoped")
	h.Google.DenyScope("https://www.googleapis.com/auth/gmail.readonly")
	ctx := t.Context()
	_, err := owner.Messages.ListThreads(ctx, connect.NewRequest(&bffmailv1.ListThreadsRequest{MailboxId: box.GetId()}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || mailReason(err) != "provider_unauthorized" {
		t.Fatalf("reading: %v", err)
	}
	if d := owner.download(box.GetId(), "m1/raw"); d.status != http.StatusConflict || !strings.Contains(string(d.body), "provider_unauthorized") {
		t.Fatalf("download: %d %s", d.status, d.body)
	}
	if _, err = owner.Mailbox.SetPassword(ctx, mailWrite(owner, &bffmailv1.SetPasswordRequest{MailboxId: box.GetId(), Password: "chosen-By-0wner"})); err != nil {
		t.Fatalf("settings: %v", err)
	}
}
