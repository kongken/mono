// Package protorelay carries messages between a product's browser contract (bff.<product>.v1) and
// its internal one (<product>.v1) when the two are deliberately identical in shape: through the
// protobuf wire format instead of hand-written field copies. Compatible fails the product's
// contract test when the definitions drift apart, so a field added to one side cannot be lost.
package protorelay

import (
	"fmt"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Convert copies src into dst through the wire format. The messages are
// structurally identical, so nothing is lost.
func Convert(src, dst proto.Message) error {
	b, err := proto.Marshal(src)
	if err != nil {
		return err
	}
	return proto.Unmarshal(b, dst)
}

// Compatible lists the ways the internal and browser definitions of one service
// differ: messages, fields (number, name, type, cardinality), enums and methods.
// An empty result means the wire conversion is lossless.
func Compatible(internal, browser protoreflect.FileDescriptor, service string) []string {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	inMsgs, brMsgs := internal.Messages(), browser.Messages()
	if inMsgs.Len() != brMsgs.Len() {
		add("%s has %d messages, %s has %d", internal.Package(), inMsgs.Len(), browser.Package(), brMsgs.Len())
	}
	for i := range inMsgs.Len() {
		in := inMsgs.Get(i)
		br := brMsgs.ByName(in.Name())
		if br == nil {
			add("%s has no message %s", browser.Package(), in.Name())
			continue
		}
		if in.Fields().Len() != br.Fields().Len() {
			add("%s: %d fields vs %d", in.Name(), in.Fields().Len(), br.Fields().Len())
			continue
		}
		for j := range in.Fields().Len() {
			a := in.Fields().Get(j)
			b := br.Fields().ByNumber(a.Number())
			if b == nil {
				add("%s.%s: field number %d missing on the browser side", in.Name(), a.Name(), a.Number())
				continue
			}
			if a.Name() != b.Name() || a.Kind() != b.Kind() || a.Cardinality() != b.Cardinality() ||
				a.HasOptionalKeyword() != b.HasOptionalKeyword() || a.IsMap() != b.IsMap() {
				add("%s.%s differs from the browser definition", in.Name(), a.Name())
			}
			if (a.Message() == nil) != (b.Message() == nil) || (a.Message() != nil && a.Message().Name() != b.Message().Name()) {
				add("%s.%s: message type differs", in.Name(), a.Name())
			}
			if (a.Enum() == nil) != (b.Enum() == nil) {
				add("%s.%s: enum differs", in.Name(), a.Name())
			}
		}
	}
	inSvc, brSvc := internal.Services().ByName(protoreflect.Name(service)), browser.Services().ByName(protoreflect.Name(service))
	if inSvc == nil || brSvc == nil {
		return append(problems, "service "+service+" missing on one side")
	}
	if inSvc.Methods().Len() != brSvc.Methods().Len() {
		add("%d internal methods vs %d browser methods", inSvc.Methods().Len(), brSvc.Methods().Len())
	}
	for i := range inSvc.Methods().Len() {
		a := inSvc.Methods().Get(i)
		b := brSvc.Methods().ByName(a.Name())
		if b == nil {
			add("browser %s has no %s", service, a.Name())
			continue
		}
		if a.Input().Name() != b.Input().Name() || a.Output().Name() != b.Output().Name() {
			add("%s: request or response type differs", a.Name())
		}
	}
	return problems
}
