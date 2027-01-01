package e2e_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/kongken/mono/internal/bff/adminguard"
	bffconfig "github.com/kongken/mono/internal/bff/config"
	"github.com/kongken/mono/internal/bff/ent/session"
	mailfake "github.com/kongken/mono/internal/mail/fakegoogle"
	"github.com/kongken/mono/internal/platform/rpcauth"
	bffmailv1 "github.com/kongken/mono/pkg/proto/bff/mail/v1"
	"github.com/kongken/mono/pkg/proto/bff/mail/v1/bffmailv1connect"
	bffv1 "github.com/kongken/mono/pkg/proto/bff/v1"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const mailDomain = "mail.example.test"

// mailWrite is a state-changing call with a fresh CSRF token.
func mailWrite[T any](b *Browser, msg *T) *connect.Request[T] {
	req := connect.NewRequest(msg)
	b.Write(context.Background(), req)
	return req
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting until %s", what)
}

// mailReason returns the machine-readable reason of a refusal.
func mailReason(err error) string {
	var ce *connect.Error
	if errors.As(err, &ce) {
		for _, d := range ce.Details() {
			if v, derr := d.Value(); derr == nil {
				if e, ok := v.(*bffmailv1.ErrorDetail); ok {
					return e.GetReason()
				}
			}
		}
	}
	return ""
}

func mailAdmin(t *testing.T, h *ChainHarness) *Browser {
	t.Helper()
	b := h.FreshBrowser()
	if err := b.LoginWithRoles(t.Context(), "mail-operator", "mail-admin"); err != nil {
		t.Fatal(err)
	}
	return b
}

func mailPlan(t *testing.T, admin *Browser, kind bffmailv1.PlanKind) *bffmailv1.Plan {
	t.Helper()
	res, err := admin.MailAdmin.CreatePlan(t.Context(), mailWrite(admin, &bffmailv1.CreatePlanRequest{MutationId: uuid.NewString(), Kind: kind,
		Name: "测试套餐", Domain: mailDomain, PriceMinor: 990, Currency: "CNY", MaxMailboxes: 3}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg.GetPlan()
}

func inDays(n int) *timestamppb.Timestamp {
	return timestamppb.New(time.Now().Add(time.Duration(n) * 24 * time.Hour))
}

// grantMailbox grants a mailbox to user and waits until it is active.
func grantMailbox(t *testing.T, h *ChainHarness, admin *Browser, user, local string) *bffmailv1.AdminMailbox {
	t.Helper()
	res, err := admin.MailAdmin.GrantMailbox(t.Context(), mailWrite(admin, &bffmailv1.GrantMailboxRequest{MutationId: uuid.NewString(), UserId: user,
		PlanId: mailPlan(t, admin, bffmailv1.PlanKind_PLAN_KIND_MAILBOX).GetId(), LocalPart: local, ExpiresAt: inDays(90)}))
	if err != nil {
		t.Fatal(err)
	}
	return waitMailbox(t, admin, res.Msg.GetMailbox().GetId(), bffmailv1.MailboxStatus_MAILBOX_STATUS_ACTIVE)
}

func waitMailbox(t *testing.T, admin *Browser, id string, want bffmailv1.MailboxStatus) *bffmailv1.AdminMailbox {
	t.Helper()
	var last *bffmailv1.AdminMailbox
	eventually(t, "mailbox is "+want.String(), func() bool {
		res, err := admin.MailAdmin.GetAdminMailbox(t.Context(), connect.NewRequest(&bffmailv1.GetAdminMailboxRequest{MailboxId: id}))
		if err != nil {
			t.Fatal(err)
		}
		last = res.Msg.GetMailbox()
		return last.GetStatus() == want && !last.GetPending()
	})
	return last
}

// Scenario 1 through the real BFF: granted, provisioning, active, password set, sign-in works.
func TestChainMailGrantToFirstSignIn(t *testing.T) {
	h := adminHarness(t, loopback, ChainMail{})
	ctx := t.Context()
	admin := mailAdmin(t, h)
	owner := h.FreshBrowser()
	userID, err := owner.Register(ctx, "mail-owner", "", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	h.Google.FailWith(func(mailfake.Request) int { return http.StatusServiceUnavailable })
	plan := mailPlan(t, admin, bffmailv1.PlanKind_PLAN_KIND_MAILBOX)
	granted, err := admin.MailAdmin.GrantMailbox(ctx, mailWrite(admin, &bffmailv1.GrantMailboxRequest{MutationId: "g-1", UserId: userID, PlanId: plan.GetId(), LocalPart: "owner", ExpiresAt: inDays(30)}))
	if err != nil {
		t.Fatal(err)
	}
	id := granted.Msg.GetMailbox().GetId()
	list, err := owner.Mailbox.ListMailboxes(ctx, connect.NewRequest(&bffmailv1.ListMailboxesRequest{}))
	if err != nil || len(list.Msg.GetMailboxes()) != 1 {
		t.Fatalf("owner's list: %v %v", list, err)
	}
	if m := list.Msg.GetMailboxes()[0]; m.GetId() != id || m.GetEmail() != "owner@"+mailDomain || m.GetStatus() != bffmailv1.MailboxStatus_MAILBOX_STATUS_PROVISIONING || m.GetPasswordSet() {
		t.Fatalf("before provisioning: %v", m)
	}
	h.Google.FailWith(nil)
	if _, err = h.MailDB.ProviderJob.Update().SetNextRunAt(time.Now()).Save(ctx); err != nil {
		t.Fatal(err)
	}
	waitMailbox(t, admin, id, bffmailv1.MailboxStatus_MAILBOX_STATUS_ACTIVE)

	const password = "chosen-By-0wner"
	// Without a CSRF token the write is refused.
	if _, err = owner.Mailbox.SetPassword(ctx, connect.NewRequest(&bffmailv1.SetPasswordRequest{MailboxId: id, Password: password})); err == nil {
		t.Fatal("a write without a CSRF token was accepted")
	}
	// Nor with a password check that is too long ago.
	stale := func(at time.Time) {
		if err := h.BFFDB.Session.Update().Where(session.UserID(userID)).SetAuthenticatedAt(at).Exec(ctx); err != nil {
			t.Fatal(err)
		}
	}
	stale(time.Now().Add(-time.Hour))
	if _, err = owner.Mailbox.SetPassword(ctx, mailWrite(owner, &bffmailv1.SetPasswordRequest{MailboxId: id, Password: password})); mailReason(err) != "reauth_required" {
		t.Fatalf("an old password check: %v", err)
	}
	stale(time.Now())
	set, err := owner.Mailbox.SetPassword(ctx, mailWrite(owner, &bffmailv1.SetPasswordRequest{MailboxId: id, Password: password}))
	if err != nil || !set.Msg.GetMailbox().GetPasswordSet() {
		t.Fatalf("set password: %v %v", set, err)
	}
	if !h.Google.SignIn("owner@"+mailDomain, password) {
		t.Fatal("the mailbox cannot be signed in to with the new password")
	}
	// The same grant again answers with the same mailbox.
	again, err := admin.MailAdmin.GrantMailbox(ctx, mailWrite(admin, &bffmailv1.GrantMailboxRequest{MutationId: "g-1", UserId: userID, PlanId: plan.GetId(), LocalPart: "owner", ExpiresAt: granted.Msg.GetMailbox().GetOrder().GetExpiresAt()}))
	if err != nil || again.Msg.GetMailbox().GetId() != id {
		t.Fatalf("repeated grant: %v %v", again, err)
	}
	// An account that does not exist gets nothing.
	_, err = admin.MailAdmin.GrantMailbox(ctx, mailWrite(admin, &bffmailv1.GrantMailboxRequest{MutationId: "g-2", UserId: uuid.NewString(), PlanId: plan.GetId(), LocalPart: "nobody", ExpiresAt: inDays(30)}))
	if connect.CodeOf(err) != connect.CodeNotFound || mailReason(err) != "user_not_found" {
		t.Fatalf("grant to a missing account: %v", err)
	}
	custom := mailPlan(t, admin, bffmailv1.PlanKind_PLAN_KIND_CUSTOM_DOMAIN)
	_, err = admin.MailAdmin.GrantMailbox(ctx, mailWrite(admin, &bffmailv1.GrantMailboxRequest{MutationId: "g-3", UserId: userID, PlanId: custom.GetId(), LocalPart: "wrongplan", ExpiresAt: inDays(30)}))
	if mailReason(err) != "plan_kind_mismatch" {
		t.Fatalf("grant with a custom_domain plan: %v", err)
	}
	usage, err := admin.MailAdmin.ListDomainUsage(ctx, connect.NewRequest(&bffmailv1.ListDomainUsageRequest{}))
	if err != nil || len(usage.Msg.GetDomains()) != 1 || usage.Msg.GetDomains()[0].GetUsed() != 1 || usage.Msg.GetDomains()[0].GetMaxAccounts() != 5 {
		t.Fatalf("usage: %v %v", usage, err)
	}
}

// ownerServices are the browser services an owner calls; every method of them takes a mailbox ID.
var ownerServices = []protoreflect.ServiceDescriptor{
	bffmailv1.File_bff_mail_v1_mailbox_proto.Services().ByName("MailboxService"),
	bffmailv1.File_bff_mail_v1_message_proto.Services().ByName("MessageService"),
}

// ownerCalls is every method of ownerServices, and the downloads.
func ownerCalls(b *Browser, id string) map[string]func(context.Context) error {
	return map[string]func(context.Context) error{
		"GetMailbox": func(ctx context.Context) error {
			_, err := b.Mailbox.GetMailbox(ctx, connect.NewRequest(&bffmailv1.GetMailboxRequest{MailboxId: id}))
			return err
		},
		"SetPassword": func(ctx context.Context) error {
			_, err := b.Mailbox.SetPassword(ctx, mailWrite(b, &bffmailv1.SetPasswordRequest{MailboxId: id, Password: "chosen-By-0wner"}))
			return err
		},
		"ListAliases": func(ctx context.Context) error {
			_, err := b.Mailbox.ListAliases(ctx, connect.NewRequest(&bffmailv1.ListAliasesRequest{MailboxId: id}))
			return err
		},
		"GetForwarding": func(ctx context.Context) error {
			_, err := b.Mailbox.GetForwarding(ctx, connect.NewRequest(&bffmailv1.GetForwardingRequest{MailboxId: id}))
			return err
		},
		"GetVacation": func(ctx context.Context) error {
			_, err := b.Mailbox.GetVacation(ctx, connect.NewRequest(&bffmailv1.GetVacationRequest{MailboxId: id}))
			return err
		},
		"GetTwoStepStatus": func(ctx context.Context) error {
			_, err := b.Mailbox.GetTwoStepStatus(ctx, connect.NewRequest(&bffmailv1.GetTwoStepStatusRequest{MailboxId: id}))
			return err
		},
		"ListAppTokens": func(ctx context.Context) error {
			_, err := b.Mailbox.ListAppTokens(ctx, connect.NewRequest(&bffmailv1.ListAppTokensRequest{MailboxId: id}))
			return err
		},
		"GetStorageUsage": func(ctx context.Context) error {
			_, err := b.Mailbox.GetStorageUsage(ctx, connect.NewRequest(&bffmailv1.GetStorageUsageRequest{MailboxId: id}))
			return err
		},
		"UpdateName": func(ctx context.Context) error {
			_, err := b.Mailbox.UpdateName(ctx, mailWrite(b, &bffmailv1.UpdateNameRequest{MailboxId: id, GivenName: "A", FamilyName: "B"}))
			return err
		},
		"UpdateForwarding": func(ctx context.Context) error {
			_, err := b.Mailbox.UpdateForwarding(ctx, mailWrite(b, &bffmailv1.UpdateForwardingRequest{MailboxId: id, Enabled: true, Address: "me@example.com", Disposition: bffmailv1.ForwardingDisposition_FORWARDING_DISPOSITION_KEEP}))
			return err
		},
		"UpdateVacation": func(ctx context.Context) error {
			_, err := b.Mailbox.UpdateVacation(ctx, mailWrite(b, &bffmailv1.UpdateVacationRequest{MailboxId: id, Vacation: &bffmailv1.Vacation{Subject: "away"}}))
			return err
		},
		"SignOut": func(ctx context.Context) error {
			_, err := b.Mailbox.SignOut(ctx, mailWrite(b, &bffmailv1.SignOutRequest{MailboxId: id}))
			return err
		},
		"RevokeAppToken": func(ctx context.Context) error {
			_, err := b.Mailbox.RevokeAppToken(ctx, mailWrite(b, &bffmailv1.RevokeAppTokenRequest{MailboxId: id, ClientId: "client"}))
			return err
		},
		"ListLabels": func(ctx context.Context) error {
			_, err := b.Messages.ListLabels(ctx, connect.NewRequest(&bffmailv1.ListLabelsRequest{MailboxId: id}))
			return err
		},
		"ListThreads": func(ctx context.Context) error {
			_, err := b.Messages.ListThreads(ctx, connect.NewRequest(&bffmailv1.ListThreadsRequest{MailboxId: id}))
			return err
		},
		"GetThread": func(ctx context.Context) error {
			_, err := b.Messages.GetThread(ctx, connect.NewRequest(&bffmailv1.GetThreadRequest{MailboxId: id, ThreadId: "t1"}))
			return err
		},
		"GET raw":        func(context.Context) error { return b.download(id, "m1/raw").asError() },
		"GET attachment": func(context.Context) error { return b.download(id, "m1/attachments/1").asError() },
	}
}

type downloaded struct {
	status int
	header http.Header
	body   []byte
	err    error
}

// asError makes a refused download comparable with a refused call.
func (d downloaded) asError() error {
	switch {
	case d.err != nil:
		return d.err
	case d.status == http.StatusOK:
		return nil
	case d.status == http.StatusNotFound:
		return connect.NewError(connect.CodeNotFound, errors.New(string(d.body)))
	}
	return fmt.Errorf("status %d: %s", d.status, d.body)
}

// download fetches a file of a mailbox the way the page does.
func (b *Browser) download(mailbox, file string, headers ...string) downloaded {
	req, err := http.NewRequest(http.MethodGet, b.APIURL+"/mail/mailboxes/"+mailbox+"/messages/"+file, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	req.Header.Set("Origin", b.Origin)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := b.HTTP.Do(req)
	if err != nil {
		return downloaded{err: err}
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	return downloaded{status: res.StatusCode, header: res.Header, body: body, err: err}
}

// Scenario 5: every call with somebody else's mailbox ID is NOT_FOUND, exactly like a mailbox that
// does not exist, and never reaches Google.
func TestChainMailForeignMailboxIsNotFoundEverywhere(t *testing.T) {
	h := adminHarness(t, loopback, ChainMail{})
	ctx := t.Context()
	admin := mailAdmin(t, h)
	owner, stranger := h.FreshBrowser(), h.FreshBrowser()
	userID, err := owner.Register(ctx, "mail-b", "", "B")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = stranger.Register(ctx, "mail-a", "", "A"); err != nil {
		t.Fatal(err)
	}
	box := grantMailbox(t, h, admin, userID, "bee")
	h.Google.Deliver(box.GetEmail(), mailfake.Mail{ID: "m1", Thread: "t1", Subject: "private", Text: "private", Files: []mailfake.File{{Name: "a", Data: []byte("a")}}, Raw: []byte("raw")})
	covered := ownerCalls(stranger, "")
	for _, service := range ownerServices {
		for i := range service.Methods().Len() {
			if name := string(service.Methods().Get(i).Name()); name != "ListMailboxes" && covered[name] == nil {
				t.Errorf("%s.%s is not covered", service.Name(), name)
			}
		}
	}
	before := h.Google.Total()
	for name, call := range ownerCalls(stranger, box.GetId()) {
		foreign := call(ctx)
		missing := ownerCalls(stranger, uuid.NewString())[name](ctx)
		byAddress := ownerCalls(stranger, box.GetEmail())[name](ctx)
		for what, err := range map[string]error{"foreign": foreign, "missing": missing, "address": byAddress} {
			if err == nil || connect.CodeOf(err) != connect.CodeNotFound || err.Error() != foreign.Error() {
				t.Errorf("%s with a %s mailbox: %v", name, what, err)
			}
		}
	}
	if n := h.Google.Total(); n != before {
		t.Fatalf("%d requests reached Google", n-before)
	}
	list, err := stranger.Mailbox.ListMailboxes(ctx, connect.NewRequest(&bffmailv1.ListMailboxesRequest{}))
	if err != nil || len(list.Msg.GetMailboxes()) != 0 {
		t.Fatalf("the stranger sees %v %v", list, err)
	}
}

// adminCalls is one call per management method; writes carry a CSRF token.
func mailAdminCalls(b *Browser, client bffmailv1connect.MailAdminServiceClient) map[string]func(context.Context) error {
	const id = "00000000-0000-4000-8000-000000000001"
	return map[string]func(context.Context) error{
		"ListPlans": func(ctx context.Context) error {
			_, err := client.ListPlans(ctx, connect.NewRequest(&bffmailv1.ListPlansRequest{}))
			return err
		},
		"CreatePlan": func(ctx context.Context) error {
			_, err := client.CreatePlan(ctx, mailWrite(b, &bffmailv1.CreatePlanRequest{}))
			return err
		},
		"UpdatePlan": func(ctx context.Context) error {
			_, err := client.UpdatePlan(ctx, mailWrite(b, &bffmailv1.UpdatePlanRequest{PlanId: id}))
			return err
		},
		"GrantMailbox": func(ctx context.Context) error {
			_, err := client.GrantMailbox(ctx, mailWrite(b, &bffmailv1.GrantMailboxRequest{UserId: id}))
			return err
		},
		"ListAdminMailboxes": func(ctx context.Context) error {
			_, err := client.ListAdminMailboxes(ctx, connect.NewRequest(&bffmailv1.ListAdminMailboxesRequest{}))
			return err
		},
		"GetAdminMailbox": func(ctx context.Context) error {
			_, err := client.GetAdminMailbox(ctx, connect.NewRequest(&bffmailv1.GetAdminMailboxRequest{MailboxId: id}))
			return err
		},
		"ExtendOrder": func(ctx context.Context) error {
			_, err := client.ExtendOrder(ctx, mailWrite(b, &bffmailv1.ExtendOrderRequest{OrderId: id}))
			return err
		},
		"SuspendMailbox": func(ctx context.Context) error {
			_, err := client.SuspendMailbox(ctx, mailWrite(b, &bffmailv1.SuspendMailboxRequest{MailboxId: id}))
			return err
		},
		"ResumeMailbox": func(ctx context.Context) error {
			_, err := client.ResumeMailbox(ctx, mailWrite(b, &bffmailv1.ResumeMailboxRequest{MailboxId: id}))
			return err
		},
		"CancelMailbox": func(ctx context.Context) error {
			_, err := client.CancelMailbox(ctx, mailWrite(b, &bffmailv1.CancelMailboxRequest{MailboxId: id}))
			return err
		},
		"ConfirmDeleteMailbox": func(ctx context.Context) error {
			_, err := client.ConfirmDeleteMailbox(ctx, mailWrite(b, &bffmailv1.ConfirmDeleteMailboxRequest{MailboxId: id}))
			return err
		},
		"RetryProvision": func(ctx context.Context) error {
			_, err := client.RetryProvision(ctx, mailWrite(b, &bffmailv1.RetryProvisionRequest{MailboxId: id}))
			return err
		},
		"GrantDomain": func(ctx context.Context) error {
			_, err := client.GrantDomain(ctx, mailWrite(b, &bffmailv1.GrantDomainRequest{UserId: id}))
			return err
		},
		"ListAdminDomains": func(ctx context.Context) error {
			_, err := client.ListAdminDomains(ctx, connect.NewRequest(&bffmailv1.ListAdminDomainsRequest{}))
			return err
		},
		"GetAdminDomain": func(ctx context.Context) error {
			_, err := client.GetAdminDomain(ctx, connect.NewRequest(&bffmailv1.GetAdminDomainRequest{DomainId: id}))
			return err
		},
		"SuspendDomain": func(ctx context.Context) error {
			_, err := client.SuspendDomain(ctx, mailWrite(b, &bffmailv1.SuspendDomainRequest{DomainId: id}))
			return err
		},
		"ResumeDomain": func(ctx context.Context) error {
			_, err := client.ResumeDomain(ctx, mailWrite(b, &bffmailv1.ResumeDomainRequest{DomainId: id}))
			return err
		},
		"CancelDomain": func(ctx context.Context) error {
			_, err := client.CancelDomain(ctx, mailWrite(b, &bffmailv1.CancelDomainRequest{DomainId: id}))
			return err
		},
		"ConfirmDeleteDomain": func(ctx context.Context) error {
			_, err := client.ConfirmDeleteDomain(ctx, mailWrite(b, &bffmailv1.ConfirmDeleteDomainRequest{DomainId: id}))
			return err
		},
		"RetryDomain": func(ctx context.Context) error {
			_, err := client.RetryDomain(ctx, mailWrite(b, &bffmailv1.RetryDomainRequest{DomainId: id}))
			return err
		},
		"ListDomainUsage": func(ctx context.Context) error {
			_, err := client.ListDomainUsage(ctx, connect.NewRequest(&bffmailv1.ListDomainUsageRequest{}))
			return err
		},
		"ListAuditLogs": func(ctx context.Context) error {
			_, err := client.ListAuditLogs(ctx, connect.NewRequest(&bffmailv1.ListAuditLogsRequest{}))
			return err
		},
		"ListHostedDomains": func(ctx context.Context) error {
			_, err := client.ListHostedDomains(ctx, connect.NewRequest(&bffmailv1.ListHostedDomainsRequest{}))
			return err
		},
		"CreateHostedDomain": func(ctx context.Context) error {
			_, err := client.CreateHostedDomain(ctx, mailWrite(b, &bffmailv1.CreateHostedDomainRequest{}))
			return err
		},
		"UpdateHostedDomain": func(ctx context.Context) error {
			_, err := client.UpdateHostedDomain(ctx, mailWrite(b, &bffmailv1.UpdateHostedDomainRequest{}))
			return err
		},
		"RemoveHostedDomain": func(ctx context.Context) error {
			_, err := client.RemoveHostedDomain(ctx, mailWrite(b, &bffmailv1.RemoveHostedDomainRequest{}))
			return err
		},
	}
}

func coversAdminService(t *testing.T, calls map[string]func(context.Context) error) {
	t.Helper()
	methods := bffmailv1.File_bff_mail_v1_admin_proto.Services().ByName("MailAdminService").Methods()
	for i := range methods.Len() {
		if name := string(methods.Get(i).Name()); calls[name] == nil {
			t.Errorf("MailAdminService.%s is not covered", name)
		}
	}
}

// Scenario 13: every management method needs mail-admin (which ozid-admin does not imply), the
// console's origin and a source address on the allowlist.
func TestChainMailAdminNeedsRoleAndPerimeter(t *testing.T) {
	h := adminHarness(t, loopback, ChainMail{})
	ctx := t.Context()
	admin := mailAdmin(t, h)
	coversAdminService(t, mailAdminCalls(admin, admin.MailAdmin))
	for name, call := range mailAdminCalls(admin, admin.MailAdmin) {
		if c := connect.CodeOf(call(ctx)); c == connect.CodePermissionDenied || c == connect.CodeUnauthenticated || c == connect.CodeUnimplemented {
			t.Errorf("mail-admin %s: %v", name, c)
		}
	}
	for _, roles := range [][]string{nil, {"ozid-admin", "metro-admin"}} {
		b := h.FreshBrowser()
		if err := b.LoginWithRoles(ctx, "without-mail-"+strings.Join(roles, "-"), roles...); err != nil {
			t.Fatal(err)
		}
		for name, call := range mailAdminCalls(b, b.MailAdmin) {
			if err := call(ctx); connect.CodeOf(err) != connect.CodePermissionDenied {
				t.Errorf("roles %v, %s: %v", roles, name, err)
			}
		}
	}
	anonymous := h.FreshBrowser()
	for name, call := range mailAdminCalls(anonymous, anonymous.MailAdmin) {
		if err := call(ctx); connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Errorf("anonymous %s: %v", name, err)
		}
	}
	// The right role from any other page.
	elsewhere := bffmailv1connect.NewMailAdminServiceClient(admin.HTTP, admin.APIURL, connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set("Origin", tripOrigin)
			return next(ctx, req)
		}
	})))
	for name, call := range mailAdminCalls(admin, elsewhere) {
		if err := call(ctx); err == nil || !isPerimeterRefusal(err) {
			t.Errorf("%s from another origin: %v", name, err)
		}
	}
	// The service checks the role itself: a credential without it is refused although it is signed.
	direct := mailv1.NewMailAdminServiceClient(h.DirectMailGRPC())
	_, err := direct.ListPlans(rpcauth.WithCall(ctx, rpcauth.Call{UserID: uuid.NewString(), Roles: []string{"ozid-admin"}}), &mailv1.ListPlansRequest{})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("direct call without the role: %v", err)
	}
}

// An administrator adds a mail domain in the console, sells nothing on it yet but grants a mailbox there,
// stops it and cannot remove it, all without a restart of the mail service. Every change needs the CSRF
// token and a password that was confirmed a short while ago.
func TestChainMailHostedDomains(t *testing.T) {
	h := adminHarness(t, loopback, ChainMail{})
	ctx := t.Context()
	const added = "added.example.test"
	h.Google.AddDomain(added, mailfake.WorkspaceDomain{Verified: true})
	admin := mailAdmin(t, h)
	create := &bffmailv1.CreateHostedDomainRequest{MutationId: "h-1", Domain: added, AdminSubject: mailfake.AdminSubject, MaxAccounts: 1}
	if _, err := admin.MailAdmin.CreateHostedDomain(ctx, connect.NewRequest(create)); err == nil {
		t.Fatal("a write without a CSRF token was accepted")
	}
	changes := map[string]func() error{
		"create": func() error { _, err := admin.MailAdmin.CreateHostedDomain(ctx, mailWrite(admin, create)); return err },
		"update": func() error {
			_, err := admin.MailAdmin.UpdateHostedDomain(ctx, mailWrite(admin, &bffmailv1.UpdateHostedDomainRequest{Domain: mailDomain, ExpectedRevision: 2, AdminSubject: mailfake.AdminSubject, MaxAccounts: 9}))
			return err
		},
		"remove": func() error {
			_, err := admin.MailAdmin.RemoveHostedDomain(ctx, mailWrite(admin, &bffmailv1.RemoveHostedDomainRequest{Domain: mailDomain, ExpectedRevision: 2}))
			return err
		},
	}
	h.ageSession(admin, 16*time.Minute)
	for name, change := range changes {
		if err := change(); mailReason(err) != "reauth_required" {
			t.Errorf("%s with an old password check: %v", name, err)
		}
	}
	list := func() []*bffmailv1.HostedDomain {
		t.Helper()
		res, err := admin.MailAdmin.ListHostedDomains(ctx, connect.NewRequest(&bffmailv1.ListHostedDomainsRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		return res.Msg.GetDomains()
	}
	// Reading needs no fresh password, and nothing had changed.
	if got := list(); len(got) != 1 || got[0].GetDomain() != mailDomain || got[0].GetMaxAccounts() != 5 || got[0].GetStatus() != bffmailv1.HostedDomainStatus_HOSTED_DOMAIN_STATUS_ENABLED {
		t.Fatalf("hosted domains %v", got)
	}
	if err := admin.Reauthenticate(ctx, E2EPassword); err != nil {
		t.Fatal(err)
	}
	if err := changes["create"](); err != nil {
		t.Fatal(err)
	}
	if err := changes["create"](); err != nil {
		t.Fatalf("the same request again: %v", err)
	}
	plans, err := admin.MailAdmin.ListPlans(ctx, connect.NewRequest(&bffmailv1.ListPlansRequest{}))
	if err != nil || !slices.Equal(plans.Msg.GetDomains(), []string{added, mailDomain}) {
		t.Fatalf("domains for plans: %v %v", plans, err)
	}
	plan, err := admin.MailAdmin.CreatePlan(ctx, mailWrite(admin, &bffmailv1.CreatePlanRequest{MutationId: "h-plan", Kind: bffmailv1.PlanKind_PLAN_KIND_MAILBOX, Name: "新域名", Domain: added, Currency: "CNY"}))
	if err != nil {
		t.Fatal(err)
	}
	owner := h.FreshBrowser()
	userID, err := owner.Register(ctx, "hosted-owner", "", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	grant := func(local string) (*connect.Response[bffmailv1.GrantMailboxResponse], error) {
		return admin.MailAdmin.GrantMailbox(ctx, mailWrite(admin, &bffmailv1.GrantMailboxRequest{MutationId: "h-" + local, UserId: userID, PlanId: plan.Msg.GetPlan().GetId(), LocalPart: local, ExpiresAt: inDays(30)}))
	}
	if _, err = grant("first"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the new domain has the account", func() bool { _, ok := h.Google.UserByEmail("first@" + added); return ok })
	if _, err = grant("second"); mailReason(err) != "domain_full" {
		t.Fatalf("a grant over the limit: %v", err)
	}
	d := list()[0]
	if d.GetDomain() != added || d.GetUsed() != 1 || d.GetActivePlans() != 1 || d.GetActiveOrders() != 1 {
		t.Fatalf("the new domain in use: %v", d)
	}
	updated, err := admin.MailAdmin.UpdateHostedDomain(ctx, mailWrite(admin, &bffmailv1.UpdateHostedDomainRequest{Domain: added, ExpectedRevision: d.GetRevision(), AdminSubject: d.GetAdminSubject(), MaxAccounts: 3}))
	if err != nil || updated.Msg.GetDomain().GetStatus() != bffmailv1.HostedDomainStatus_HOSTED_DOMAIN_STATUS_DISABLED {
		t.Fatalf("disable: %v %v", updated, err)
	}
	if _, err = grant("third"); mailReason(err) != "hosted_domain_disabled" {
		t.Fatalf("a grant on a disabled domain: %v", err)
	}
	_, err = admin.MailAdmin.RemoveHostedDomain(ctx, mailWrite(admin, &bffmailv1.RemoveHostedDomainRequest{Domain: added, ExpectedRevision: updated.Msg.GetDomain().GetRevision()}))
	if mailReason(err) != "hosted_domain_in_use" {
		t.Fatalf("removing a domain in use: %v", err)
	}
	logs, err := admin.MailAdmin.ListAuditLogs(ctx, connect.NewRequest(&bffmailv1.ListAuditLogsRequest{Target: "hosted_domain:" + added, Action: "hosted_domain.update"}))
	if err != nil || len(logs.Msg.GetLogs()) != 1 || logs.Msg.GetLogs()[0].GetActorKind() != "admin" || uuid.Validate(logs.Msg.GetLogs()[0].GetActorId()) != nil {
		t.Fatalf("audit: %v %v", logs, err)
	}
	if c := logs.Msg.GetLogs()[0].GetChanges(); len(c) != 2 || c[0].GetBefore() != "enabled" || c[0].GetAfter() != "disabled" || c[1].GetBefore() != "1" || c[1].GetAfter() != "3" {
		t.Fatalf("audited changes: %v", c)
	}
}

func TestChainMailAdminOutsideTheAllowlist(t *testing.T) {
	h := adminHarness(t, adminguard.Config{AllowedCIDRs: []string{"192.0.2.0/24"}}, ChainMail{})
	admin := mailAdmin(t, h)
	for name, call := range mailAdminCalls(admin, admin.MailAdmin) {
		if err := call(t.Context()); err == nil || !isPerimeterRefusal(err) {
			t.Errorf("%s from outside the allowlist: %v", name, err)
		}
	}
	// The owner's API is not behind the console's perimeter.
	if _, err := admin.Mailbox.ListMailboxes(t.Context(), connect.NewRequest(&bffmailv1.ListMailboxesRequest{})); err != nil {
		t.Fatal(err)
	}
}

// DirectMailGRPC dials the mail service without the BFF, with the BFF's credential interceptor.
func (h *ChainHarness) DirectMailGRPC() *grpc.ClientConn {
	h.T.Helper()
	creds := insecure.NewCredentials()
	if h.transport != "h2c" {
		pem, err := os.ReadFile(h.caFile)
		if err != nil {
			h.T.Fatal(err)
		}
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM(pem)
		creds = credentials.NewTLS(&tls.Config{RootCAs: pool, ServerName: "mail.internal", MinVersion: tls.VersionTLS13})
	}
	conn, err := grpc.NewClient(h.Mail.GRPCAddr(), grpc.WithTransportCredentials(creds), grpc.WithUnaryInterceptor(rpcauth.UnaryClientInterceptor(h.signer, "mail")))
	if err != nil {
		h.T.Fatal(err)
	}
	h.T.Cleanup(func() { _ = conn.Close() })
	return conn
}

// Scenario 8 through the real account deletion: suspended and detached at once, deleted after the
// retention, and the address can be granted again.
func TestChainClosingTheAccountStopsTheMailbox(t *testing.T) {
	h := adminHarness(t, loopback, ChainMail{})
	ctx := t.Context()
	admin := mailAdmin(t, h)
	owner := h.FreshBrowser()
	userID, err := owner.Register(ctx, "leaving", "", "Leaving")
	if err != nil {
		t.Fatal(err)
	}
	box := grantMailbox(t, h, admin, userID, "leaving")
	if err = owner.DeleteAccount(ctx, &bffv1.DeleteAccountRequest{Confirmation: "DELETE", MutationId: "close-1"}); err != nil {
		t.Fatal(err)
	}
	after := waitMailbox(t, admin, box.GetId(), bffmailv1.MailboxStatus_MAILBOX_STATUS_CANCELLED)
	if after.GetUserId() != "" || after.GetOrder().GetUserId() != "" || !after.GetAutoDelete() {
		t.Fatalf("still attached: %v", after)
	}
	if u, ok := h.Google.UserByEmail(box.GetEmail()); !ok || !u.Suspended {
		t.Fatalf("Workspace account %+v %v", u, ok)
	}
	next := h.FreshBrowser()
	nextID, err := next.Register(ctx, "arriving", "", "Arriving")
	if err != nil {
		t.Fatal(err)
	}
	plan := mailPlan(t, admin, bffmailv1.PlanKind_PLAN_KIND_MAILBOX)
	grant := func(mutation string) error {
		_, err := admin.MailAdmin.GrantMailbox(ctx, mailWrite(admin, &bffmailv1.GrantMailboxRequest{MutationId: mutation, UserId: nextID, PlanId: plan.GetId(), LocalPart: "leaving", ExpiresAt: inDays(30)}))
		return err
	}
	if err = grant("early"); mailReason(err) != "address_in_use" {
		t.Fatalf("the address was granted during the retention: %v", err)
	}
	// 30 days later.
	if _, err = h.MailSQL.ExecContext(ctx, `UPDATE mailboxes SET delete_after = now() - interval '1 second' WHERE id = $1`, box.GetId()); err != nil {
		t.Fatal(err)
	}
	waitMailbox(t, admin, box.GetId(), bffmailv1.MailboxStatus_MAILBOX_STATUS_DELETED)
	if _, ok := h.Google.UserByEmail(box.GetEmail()); ok {
		t.Fatal("the Workspace account still exists")
	}
	if err = grant("late"); err != nil {
		t.Fatalf("the freed address cannot be granted: %v", err)
	}
}

type tapped struct {
	next http.RoundTripper
	mu   sync.Mutex
	seen bytes.Buffer
}

func (t *tapped) RoundTrip(r *http.Request) (*http.Response, error) {
	// Uncompressed: in a gzip body a leaked value would not be found.
	r = r.Clone(r.Context())
	r.Header.Set("Accept-Encoding", "identity")
	res, err := t.next.RoundTrip(r)
	if err != nil {
		return res, err
	}
	body, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	res.Body = io.NopCloser(bytes.NewReader(body))
	t.mu.Lock()
	defer t.mu.Unlock()
	_ = res.Header.Write(&t.seen)
	t.seen.Write(body)
	return res, err
}

// Scenario 14: no password in the database, the logs or a response, whether the change succeeds
// or fails.
func TestChainMailPasswordLeavesNoTrace(t *testing.T) {
	sink := captureLogs(t)
	h := adminHarness(t, loopback, ChainMail{})
	ctx := t.Context()
	admin := mailAdmin(t, h)
	owner := h.FreshBrowser()
	tap := &tapped{next: http.DefaultTransport}
	owner.HTTP.Transport = tap
	userID, err := owner.Register(ctx, "secretive", "", "S")
	if err != nil {
		t.Fatal(err)
	}
	box := grantMailbox(t, h, admin, userID, "secretive")
	account, _ := h.Google.UserByEmail(box.GetEmail())
	secrets := map[string]string{"initial": account.Password, "accepted": "Acc3pted-phrase-xyz", "refused": "R3fused-phrase-xyz", "invalid": "Inv4lid-phrase-\n", "stranger": "Str4nger-phrase-xyz"}
	set := func(id, password string) error {
		_, err := owner.Mailbox.SetPassword(ctx, mailWrite(owner, &bffmailv1.SetPasswordRequest{MailboxId: id, Password: password}))
		return err
	}
	if err = set(box.GetId(), secrets["accepted"]); err != nil {
		t.Fatal(err)
	}
	h.Google.FailWith(func(r mailfake.Request) int {
		if r.Method == http.MethodPut {
			return http.StatusInternalServerError
		}
		return 0
	})
	if err = set(box.GetId(), secrets["refused"]); mailReason(err) != "provider_unavailable" {
		t.Fatalf("Google down: %v", err)
	}
	h.Google.FailWith(nil)
	if err = set(box.GetId(), secrets["invalid"]); mailReason(err) != "invalid_password" {
		t.Fatalf("invalid password: %v", err)
	}
	if err = set(uuid.NewString(), secrets["stranger"]); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("unknown mailbox: %v", err)
	}
	logged, answered := sink.String(), tap.seen.String()
	if !strings.Contains(answered, box.GetEmail()) || logged == "" {
		t.Fatal("the recording is empty; the check below would prove nothing")
	}
	if strings.Contains(answered, "Content-Encoding: gzip") {
		t.Fatal("a recorded response is compressed; a password in it would not be found")
	}
	for name, secret := range secrets {
		secret = strings.TrimSpace(secret)
		if strings.Contains(logged, secret) {
			t.Errorf("the %s password is in the logs", name)
		}
		if strings.Contains(answered, secret) {
			t.Errorf("the %s password is in a response", name)
		}
		for _, table := range []string{"plans", "orders", "mailboxes", "provider_jobs", "audit_logs", "mutation_receipts", "hosted_domains"} {
			var n int
			if err = h.MailSQL.QueryRowContext(ctx, `SELECT count(*) FROM `+table+` t WHERE strpos(t::text, $1) > 0`, secret).Scan(&n); err != nil || n != 0 {
				t.Errorf("the %s password is in %s (%d rows, %v)", name, table, n, err)
			}
		}
	}
	// The address is personal data and does not belong into the mail service's logs either.
	if strings.Contains(logged, box.GetEmail()) {
		t.Error("the logs name the address")
	}
}

func httpStatus(t *testing.T, url string) int {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

// Scenario 15: the mail service going away, or never being there, does not touch other products.
func TestChainMailOutageStaysWithMail(t *testing.T) {
	h := adminHarness(t, loopback, ChainMail{})
	ctx := t.Context()
	b := h.FreshBrowser()
	if _, err := b.Register(ctx, "unaffected", "", "U"); err != nil {
		t.Fatal(err)
	}
	if got := httpStatus(t, h.BFFURL+"/readyz/mail"); got != http.StatusOK {
		t.Fatalf("/readyz/mail while up: %d", got)
	}
	if err := h.Mail.Shutdown(); err != nil {
		t.Fatal(err)
	}
	h.MailHTTP.Close()
	if _, err := b.Mailbox.ListMailboxes(ctx, connect.NewRequest(&bffmailv1.ListMailboxesRequest{})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("mail while down: %v", err)
	}
	if got := httpStatus(t, h.BFFURL+"/readyz/mail"); got != http.StatusServiceUnavailable {
		t.Fatalf("/readyz/mail while down: %d", got)
	}
	if got := httpStatus(t, h.BFFURL+"/readyz"); got != http.StatusOK {
		t.Fatalf("/readyz while mail is down: %d", got)
	}
	if _, err := b.Me(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := b.GetFootprints(ctx); err != nil {
		t.Fatal(err)
	}
	if err := h.FreshBrowser().Login(ctx, "unaffected", "", ""); err != nil {
		t.Fatal(err)
	}
}

func TestChainWithoutMail(t *testing.T) {
	h := adminHarness(t, loopback)
	ctx := t.Context()
	b := h.FreshBrowser()
	if _, err := b.Register(ctx, "no-mail", "", "N"); err != nil {
		t.Fatal(err)
	}
	if got := httpStatus(t, h.BFFURL+"/readyz"); got != http.StatusOK {
		t.Fatalf("/readyz: %d", got)
	}
	if got := httpStatus(t, h.BFFURL+"/readyz/mail"); got != http.StatusNotFound {
		t.Fatalf("/readyz/mail without the product: %d", got)
	}
	if _, err := b.Mailbox.ListMailboxes(ctx, connect.NewRequest(&bffmailv1.ListMailboxesRequest{})); connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Fatalf("mail without the product: %v", err)
	}
	if err := b.DeleteAccount(ctx, &bffv1.DeleteAccountRequest{Confirmation: "DELETE", MutationId: "close-2"}); err != nil {
		t.Fatalf("closing an account without mail: %v", err)
	}
	// Once deployed, mail cannot be left out of closing an account.
	cfg := bffconfig.Config{Upstreams: map[string]string{"tripmap": "http://t", "filesrv": "http://f", "mail": "http://m"}, Auth: bffconfig.AuthConfig{AccountCleanup: []string{"tripmap", "filesrv"}}}
	if err := cfg.Validate([]string{"tripmap", "filesrv", "mail"}); err == nil || !strings.Contains(err.Error(), `must list "mail"`) {
		t.Fatalf("cleanup list without mail: %v", err)
	}
}
