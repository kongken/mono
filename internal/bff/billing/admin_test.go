package billing

import (
	"testing"

	bffbillingv1 "github.com/kongken/mono/pkg/proto/bff/billing/v1"
	billingv1 "github.com/kongken/mono/pkg/proto/billing/v1"
	platformv1 "github.com/kongken/mono/pkg/proto/platform/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

// The records of the browser contract are converted through the wire format: every message and enum it
// shares with billing.v1 must have the same fields. The three that differ on purpose are built by hand.
func TestSharedMessagesStayWireCompatible(t *testing.T) {
	browser := bffbillingv1.File_bff_billing_v1_admin_proto
	internal := []protoreflect.FileDescriptor{billingv1.File_billing_v1_admin_proto, billingv1.File_billing_v1_payment_proto}
	byHand := map[protoreflect.Name]bool{"GetPaymentRequest": true, "GetPaymentResponse": true, "RefundPaymentRequest": true, "RefundTerms": true}
	for i := range browser.Messages().Len() {
		b := browser.Messages().Get(i)
		if byHand[b.Name()] {
			continue
		}
		var a protoreflect.MessageDescriptor
		for _, f := range internal {
			if m := f.Messages().ByName(b.Name()); m != nil {
				a = m
			}
		}
		if a == nil || a.Fields().Len() != b.Fields().Len() {
			t.Errorf("%s differs from billing.v1", b.Name())
			continue
		}
		for j := range b.Fields().Len() {
			x, y := b.Fields().Get(j), a.Fields().ByNumber(b.Fields().Get(j).Number())
			if y == nil || x.Name() != y.Name() || x.Kind() != y.Kind() || x.Cardinality() != y.Cardinality() ||
				(x.Message() != nil && x.Message().Name() != y.Message().Name()) || (x.Enum() != nil && x.Enum().Name() != y.Enum().Name()) {
				t.Errorf("%s.%s differs from billing.v1", b.Name(), x.Name())
			}
		}
	}
	for i := range browser.Enums().Len() {
		b := browser.Enums().Get(i)
		var a protoreflect.EnumDescriptor
		for _, f := range internal {
			if e := f.Enums().ByName(b.Name()); e != nil {
				a = e
			}
		}
		if a == nil || a.Values().Len() != b.Values().Len() {
			t.Errorf("enum %s differs", b.Name())
			continue
		}
		for j := range b.Values().Len() {
			if x, y := b.Values().Get(j), a.Values().Get(j); x.Name() != y.Name() || x.Number() != y.Number() {
				t.Errorf("enum value %s differs", x.Name())
			}
		}
	}
}

func TestEveryAdminMethodNeedsTheBillingRole(t *testing.T) {
	for _, f := range []protoreflect.FileDescriptor{bffbillingv1.File_bff_billing_v1_admin_proto, billingv1.File_billing_v1_admin_proto} {
		methods := f.Services().Get(0).Methods()
		if methods.Len() != 5 {
			t.Errorf("%s has %d methods", f.Path(), methods.Len())
		}
		for i := range methods.Len() {
			opts, _ := methods.Get(i).Options().(*descriptorpb.MethodOptions)
			if role, _ := proto.GetExtension(opts, platformv1.E_RequiredRole).(string); role != "billing-admin" {
				t.Errorf("%s requires %q", methods.Get(i).FullName(), role)
			}
		}
	}
}
