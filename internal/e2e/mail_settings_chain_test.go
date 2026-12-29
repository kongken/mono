package e2e_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/kongken/mono/internal/bff/ent/session"
	mailfake "github.com/kongken/mono/internal/mail/fakegoogle"
	bffmailv1 "github.com/kongken/mono/pkg/proto/bff/mail/v1"
)

// The self-service settings through the real chain: what the owner changes reaches Workspace, and
// the changes that open or close the account need a recent password check at OzID.
func TestChainMailSettings(t *testing.T) {
	h := adminHarness(t, loopback, ChainMail{})
	ctx := t.Context()
	owner, box := mailOwner(t, h, mailAdmin(t, h), "settler")
	id, email := box.GetId(), box.GetEmail()
	h.Google.EditSettings(email, func(s *mailfake.Settings) {
		s.Apps = []mailfake.App{{ClientID: "client", Name: "日历同步"}}
		s.Forwarding["me@example.com"] = true
		s.ReportDaysAgo, s.UsedMB, s.TwoStep = 3, 10, true
	})
	for name, call := range ownerCalls(owner, id) {
		if name == "GetThread" || name == "GET raw" || name == "GET attachment" { // there is no mail in the box
			continue
		}
		if err := call(ctx); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	got := h.Google.Settings(email)
	if !got.AutoEnabled || got.AutoAddress != "me@example.com" || got.SignOuts != 1 || len(got.Apps) != 0 || got.Vacation["responseSubject"] != "away" {
		t.Fatalf("Workspace has %+v", got)
	}
	renamed, err := owner.Mailbox.GetMailbox(ctx, connect.NewRequest(&bffmailv1.GetMailboxRequest{MailboxId: id}))
	if err != nil || renamed.Msg.GetMailbox().GetGivenName() != "A" || renamed.Msg.GetMailbox().GetFamilyName() != "B" {
		t.Fatalf("name: %v %v", renamed, err)
	}

	me, err := owner.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.BFFDB.Session.Update().Where(session.UserID(me.GetId())).SetAuthenticatedAt(time.Now().Add(-time.Hour)).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	sensitive := map[string]bool{"SetPassword": true, "SignOut": true, "RevokeAppToken": true, "UpdateForwarding": true}
	for name, call := range ownerCalls(owner, id) {
		if err := call(ctx); (mailReason(err) == "reauth_required") != sensitive[name] {
			t.Errorf("%s after an old password check: %v", name, err)
		}
	}
	// Turning forwarding off never waits for a password.
	off, err := owner.Mailbox.UpdateForwarding(ctx, mailWrite(owner, &bffmailv1.UpdateForwardingRequest{MailboxId: id}))
	if err != nil || off.Msg.GetForwarding().GetEnabled() {
		t.Fatalf("forwarding off: %v %v", off, err)
	}
}
