package mail

import (
	"reflect"
	"strings"
	"testing"

	"github.com/kongken/mono/internal/bff/protorelay"
	bffmailv1 "github.com/kongken/mono/pkg/proto/bff/mail/v1"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	platformv1 "github.com/kongken/mono/pkg/proto/platform/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

// role returns the required_role of a method.
func role(m protoreflect.MethodDescriptor) string {
	opts, _ := m.Options().(*descriptorpb.MethodOptions)
	r, _ := proto.GetExtension(opts, platformv1.E_RequiredRole).(string)
	return r
}

// The adapter converts through the wire format, which is only correct while both contracts have
// the same messages, field numbers and types; and every management method needs mail-admin on both
// sides, no user method any role.
func TestContractsStayWireCompatible(t *testing.T) {
	for _, c := range []struct {
		internal, browser protoreflect.FileDescriptor
		service, role     string
	}{
		{mailv1.File_mail_v1_mailbox_proto, bffmailv1.File_bff_mail_v1_mailbox_proto, "MailboxService", ""},
		{mailv1.File_mail_v1_message_proto, bffmailv1.File_bff_mail_v1_message_proto, "MessageService", ""},
		{mailv1.File_mail_v1_domain_proto, bffmailv1.File_bff_mail_v1_domain_proto, "DomainService", ""},
		{mailv1.File_mail_v1_admin_proto, bffmailv1.File_bff_mail_v1_admin_proto, "MailAdminService", "mail-admin"},
	} {
		for _, p := range protorelay.Compatible(c.internal, c.browser, c.service) {
			t.Errorf("%s: %s", c.service, p)
		}
		for _, file := range []protoreflect.FileDescriptor{c.internal, c.browser} {
			methods := file.Services().ByName(protoreflect.Name(c.service)).Methods()
			for i := range methods.Len() {
				if got := role(methods.Get(i)); got != c.role {
					t.Errorf("%s requires role %q, want %q", methods.Get(i).FullName(), got, c.role)
				}
			}
			enums := file.Enums()
			for i := range enums.Len() {
				other := c.internal.Enums().ByName(enums.Get(i).Name())
				if other == nil || other.Values().Len() != enums.Get(i).Values().Len() {
					t.Errorf("enum %s differs", enums.Get(i).FullName())
					continue
				}
				for j := range other.Values().Len() {
					if a, b := other.Values().Get(j), enums.Get(i).Values().Get(j); a.Name() != b.Name() || a.Number() != b.Number() {
						t.Errorf("enum value %s differs from %s", a.FullName(), b.FullName())
					}
				}
			}
		}
	}
}

// The handlers embed the generated Unimplemented types; a method nobody wrote would answer
// "unimplemented" in production instead of failing the build, so it fails here.
func TestEveryBrowserMethodIsImplemented(t *testing.T) {
	for service, handler := range map[string]any{"MailboxService": &mailboxHandler{}, "MessageService": &messageHandler{}, "DomainService": &domainHandler{}, "MailAdminService": &adminHandler{}} {
		typ := reflect.TypeOf(handler)
		for _, file := range []protoreflect.FileDescriptor{bffmailv1.File_bff_mail_v1_mailbox_proto, bffmailv1.File_bff_mail_v1_message_proto, bffmailv1.File_bff_mail_v1_domain_proto, bffmailv1.File_bff_mail_v1_admin_proto} {
			svc := file.Services().ByName(protoreflect.Name(service))
			if svc == nil {
				continue
			}
			for i := range svc.Methods().Len() {
				name := string(svc.Methods().Get(i).Name())
				m, ok := typ.MethodByName(name)
				if !ok {
					t.Errorf("%s has no %s", service, name)
					continue
				}
				// A promoted method of the embedded type takes the embedded value; calling it on the
				// zero handler returns "unimplemented" without touching a client.
				func() {
					defer func() { _ = recover() }()
					args := []reflect.Value{reflect.ValueOf(handler), reflect.ValueOf(t.Context()), reflect.New(m.Type.In(2).Elem())}
					if out := m.Func.Call(args); !out[1].IsNil() && strings.Contains(out[1].Interface().(error).Error(), "is not implemented") {
						t.Errorf("%s.%s is not implemented", service, name)
					}
				}()
			}
		}
	}
}
