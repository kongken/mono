package e2e_test

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	mailfake "github.com/kongken/mono/internal/mail/fakegoogle"
	bffmailv1 "github.com/kongken/mono/pkg/proto/bff/mail/v1"
)

const ownDomain = "own.example.test"

// domainCalls is every method of the browser's DomainService that takes a domain ID.
func domainCalls(b *Browser, id, box, group string) map[string]func(context.Context) error {
	return map[string]func(context.Context) error{
		"GetDomain": func(ctx context.Context) error {
			_, err := b.Domains.GetDomain(ctx, connect.NewRequest(&bffmailv1.GetDomainRequest{DomainId: id}))
			return err
		},
		"VerifyDomain": func(ctx context.Context) error {
			_, err := b.Domains.VerifyDomain(ctx, mailWrite(b, &bffmailv1.VerifyDomainRequest{DomainId: id}))
			return err
		},
		"ListDomainMailboxes": func(ctx context.Context) error {
			_, err := b.Domains.ListDomainMailboxes(ctx, connect.NewRequest(&bffmailv1.ListDomainMailboxesRequest{DomainId: id}))
			return err
		},
		"CreateDomainMailbox": func(ctx context.Context) error {
			_, err := b.Domains.CreateDomainMailbox(ctx, mailWrite(b, &bffmailv1.CreateDomainMailboxRequest{DomainId: id, MutationId: uuid.NewString(), LocalPart: "new", GivenName: "A", FamilyName: "B"}))
			return err
		},
		"ListMailboxAliases": func(ctx context.Context) error {
			_, err := b.Domains.ListMailboxAliases(ctx, connect.NewRequest(&bffmailv1.ListMailboxAliasesRequest{DomainId: id, MailboxId: box}))
			return err
		},
		"CreateMailboxAlias": func(ctx context.Context) error {
			_, err := b.Domains.CreateMailboxAlias(ctx, mailWrite(b, &bffmailv1.CreateMailboxAliasRequest{DomainId: id, MutationId: uuid.NewString(), MailboxId: box, LocalPart: "alias"}))
			return err
		},
		"DeleteMailboxAlias": func(ctx context.Context) error {
			_, err := b.Domains.DeleteMailboxAlias(ctx, mailWrite(b, &bffmailv1.DeleteMailboxAliasRequest{DomainId: id, MailboxId: box, Alias: "alias@own.example.test"}))
			return err
		},
		"ListGroups": func(ctx context.Context) error {
			_, err := b.Domains.ListGroups(ctx, connect.NewRequest(&bffmailv1.ListGroupsRequest{DomainId: id}))
			return err
		},
		"CreateGroup": func(ctx context.Context) error {
			_, err := b.Domains.CreateGroup(ctx, mailWrite(b, &bffmailv1.CreateGroupRequest{DomainId: id, MutationId: uuid.NewString(), LocalPart: "team2", Name: "T"}))
			return err
		},
		"ListGroupMembers": func(ctx context.Context) error {
			_, err := b.Domains.ListGroupMembers(ctx, connect.NewRequest(&bffmailv1.ListGroupMembersRequest{DomainId: id, GroupId: group}))
			return err
		},
		"AddGroupMember": func(ctx context.Context) error {
			_, err := b.Domains.AddGroupMember(ctx, mailWrite(b, &bffmailv1.AddGroupMemberRequest{DomainId: id, MutationId: uuid.NewString(), GroupId: group, Email: "x@example.com"}))
			return err
		},
		"RemoveGroupMember": func(ctx context.Context) error {
			_, err := b.Domains.RemoveGroupMember(ctx, mailWrite(b, &bffmailv1.RemoveGroupMemberRequest{DomainId: id, GroupId: group, MemberId: "m1"}))
			return err
		},
		"DeleteGroup": func(ctx context.Context) error {
			_, err := b.Domains.DeleteGroup(ctx, mailWrite(b, &bffmailv1.DeleteGroupRequest{DomainId: id, GroupId: group}))
			return err
		},
		"DeleteDomainMailbox": func(ctx context.Context) error {
			_, err := b.Domains.DeleteDomainMailbox(ctx, mailWrite(b, &bffmailv1.DeleteDomainMailboxRequest{DomainId: id, MailboxId: box}))
			return err
		},
	}
}

// A custom domain through the real chain: granted by an administrator, proved over DNS by its
// owner, then used for a mailbox, an alias and a group; and out of reach for anybody else.
func TestChainMailCustomDomain(t *testing.T) {
	h := adminHarness(t, loopback, ChainMail{})
	ctx := t.Context()
	admin := mailAdmin(t, h)
	owner, stranger := h.FreshBrowser(), h.FreshBrowser()
	userID, err := owner.Register(ctx, "domain-owner", "", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = stranger.Register(ctx, "domain-stranger", "", "Stranger"); err != nil {
		t.Fatal(err)
	}
	plan := mailPlan(t, admin, bffmailv1.PlanKind_PLAN_KIND_CUSTOM_DOMAIN)
	_, err = admin.MailAdmin.GrantDomain(ctx, mailWrite(admin, &bffmailv1.GrantDomainRequest{MutationId: "d-0", UserId: uuid.NewString(), PlanId: plan.GetId(), Name: ownDomain, ExpiresAt: inDays(90)}))
	if mailReason(err) != "user_not_found" {
		t.Fatalf("grant to a missing account: %v", err)
	}
	granted, err := admin.MailAdmin.GrantDomain(ctx, mailWrite(admin, &bffmailv1.GrantDomainRequest{MutationId: "d-1", UserId: userID, PlanId: plan.GetId(), Name: ownDomain, ExpiresAt: inDays(90)}))
	if err != nil {
		t.Fatal(err)
	}
	id := granted.Msg.GetDomain().GetId()
	var mine *bffmailv1.Domain
	eventually(t, "the domain waits for DNS", func() bool {
		res, err := owner.Domains.ListDomains(ctx, connect.NewRequest(&bffmailv1.ListDomainsRequest{}))
		if err != nil || len(res.Msg.GetDomains()) != 1 {
			t.Fatalf("domains: %v %v", res, err)
		}
		mine = res.Msg.GetDomains()[0]
		return mine.GetStatus() == bffmailv1.DomainStatus_DOMAIN_STATUS_PENDING_DNS
	})
	if r := mine.GetDnsRecords(); len(r) != 2 || r[0].GetType() != "TXT" || r[0].GetValue() != mailfake.VerificationToken(ownDomain) || r[1].GetType() != "MX" {
		t.Fatalf("records: %v", r)
	}
	verify := func() error {
		_, err := owner.Domains.VerifyDomain(ctx, mailWrite(owner, &bffmailv1.VerifyDomainRequest{DomainId: id}))
		return err
	}
	if err = verify(); mailReason(err) != "dns_not_found" {
		t.Fatalf("verified without a record: %v", err)
	}
	h.Google.SetDNS(ownDomain, mailfake.VerificationToken(ownDomain))
	if err = verify(); err != nil {
		t.Fatal(err)
	}
	made, err := owner.Domains.CreateDomainMailbox(ctx, mailWrite(owner, &bffmailv1.CreateDomainMailboxRequest{MutationId: "b-1", DomainId: id, LocalPart: "hello", GivenName: "三", FamilyName: "张"}))
	if err != nil {
		t.Fatal(err)
	}
	box := made.Msg.GetMailbox().GetId()
	if m := waitMailbox(t, admin, box, bffmailv1.MailboxStatus_MAILBOX_STATUS_ACTIVE); m.GetDomainId() != id || m.GetEmail() != "hello@"+ownDomain {
		t.Fatalf("mailbox: %v", m)
	}
	group, err := owner.Domains.CreateGroup(ctx, mailWrite(owner, &bffmailv1.CreateGroupRequest{MutationId: "g-1", DomainId: id, LocalPart: "team", Name: "团队"}))
	if err != nil {
		t.Fatal(err)
	}
	groupID := group.Msg.GetGroup().GetId()

	// Everybody else gets NOT_FOUND from every method, exactly as for a domain that does not exist.
	service := bffmailv1.File_bff_mail_v1_domain_proto.Services().ByName("DomainService")
	covered := domainCalls(stranger, id, box, groupID)
	for i := range service.Methods().Len() {
		if name := string(service.Methods().Get(i).Name()); name != "ListDomains" && covered[name] == nil {
			t.Errorf("DomainService.%s is not covered", name)
		}
	}
	before := h.Google.Total()
	for name, call := range covered {
		foreign, missing := call(ctx), domainCalls(stranger, uuid.NewString(), box, groupID)[name](ctx)
		if connect.CodeOf(foreign) != connect.CodeNotFound || missing == nil || foreign.Error() != missing.Error() {
			t.Errorf("%s of a stranger: %v; of a missing domain: %v", name, foreign, missing)
		}
	}
	if h.Google.Total() != before {
		t.Fatal("a refused call reached Google")
	}

	// The owner reaches all of it; what removes things comes last.
	for _, name := range []string{"GetDomain", "VerifyDomain", "ListDomainMailboxes", "CreateMailboxAlias", "ListMailboxAliases", "DeleteMailboxAlias", "ListGroups", "CreateGroup", "AddGroupMember", "ListGroupMembers", "DeleteGroup", "DeleteDomainMailbox"} {
		if err := domainCalls(owner, id, box, groupID)[name](ctx); err != nil {
			t.Errorf("%s of the owner: %v", name, err)
		}
	}
	waitMailbox(t, admin, box, bffmailv1.MailboxStatus_MAILBOX_STATUS_CANCELLED)
	if u, ok := h.Google.UserByEmail("hello@" + ownDomain); !ok || !u.Suspended {
		t.Fatalf("Workspace account %+v %v", u, ok)
	}

	got, err := admin.MailAdmin.GetAdminDomain(ctx, connect.NewRequest(&bffmailv1.GetAdminDomainRequest{DomainId: id}))
	if err != nil || got.Msg.GetDomain().GetMailboxesUsed() != 1 || got.Msg.GetDomain().GetMailboxesMax() != 3 {
		t.Fatalf("admin view: %v %v", got, err)
	}
	revision := got.Msg.GetDomain().GetRevision()
	if _, err = admin.MailAdmin.ConfirmDeleteDomain(ctx, mailWrite(admin, &bffmailv1.ConfirmDeleteDomainRequest{DomainId: id, ExpectedRevision: revision})); mailReason(err) != "invalid_state" {
		t.Fatalf("deleting an active domain: %v", err)
	}
	cancelled, err := admin.MailAdmin.CancelDomain(ctx, mailWrite(admin, &bffmailv1.CancelDomainRequest{DomainId: id, ExpectedRevision: revision}))
	if err != nil || cancelled.Msg.GetDomain().GetDeletable() {
		t.Fatalf("cancel: %v %v", cancelled, err)
	}
	if err = domainCalls(owner, id, box, groupID)["ListGroups"](ctx); mailReason(err) != "domain_not_active" {
		t.Fatalf("a cancelled domain: %v", err)
	}
}
