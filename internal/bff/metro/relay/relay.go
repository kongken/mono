// Package relay carries a browser-facing call to the internal metro service.
//
// The browser contracts (bff.metro.v1) and the internal ones (metro.v1) are
// separate files and separate Go packages, but for administration and rider data
// they are deliberately identical in shape, so a client sees exactly the error
// details and revisions metro produces. Instead of hundreds of hand-written field
// copies, each call converts through the protobuf wire format (package protorelay,
// whose Compatible backs each adapter's contract test).
package relay

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/kongken/mono/internal/bff/protorelay"
	"github.com/kongken/mono/internal/bff/upstream"
	bffmetrov1 "github.com/kongken/mono/pkg/proto/bff/metro/v1"
	metrov1 "github.com/kongken/mono/pkg/proto/metro/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/protoadapt"
)

// Service is the upstream name used in errors and logs.
const Service = "metro"

// Call forwards one call: browser request -> internal request, the call,
// internal response -> browser response.
func Call(ctx context.Context, browserReq, internalReq proto.Message,
	call func(context.Context) (proto.Message, error), browserRes proto.Message) error {
	if err := protorelay.Convert(browserReq, internalReq); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("malformed request"))
	}
	res, err := call(ctx)
	if err != nil {
		return MapError(err)
	}
	if err = protorelay.Convert(res, browserRes); err != nil {
		return connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
	return nil
}

// MapError turns a metro status into a Connect error. Domain failures keep their
// message and typed details (field errors, the current revision, what still
// references a record) so a client can act on them; everything else goes through
// the shared mapping that hides internals.
func MapError(err error) error {
	st := status.Convert(err)
	switch st.Code() {
	case codes.InvalidArgument, codes.AlreadyExists, codes.FailedPrecondition, codes.NotFound, codes.PermissionDenied:
	default:
		return upstream.ToConnect(Service, err)
	}
	out := connect.NewError(connect.Code(st.Code()), errors.New(st.Message()))
	for _, d := range st.Details() {
		var src proto.Message
		switch m := d.(type) {
		case protoadapt.MessageV1:
			src = protoadapt.MessageV2Of(m)
		case proto.Message:
			src = m
		default:
			continue
		}
		var dst proto.Message
		switch src.(type) {
		case *metrov1.ValidationDetail:
			dst = &bffmetrov1.ValidationDetail{}
		case *metrov1.RevisionConflictDetail:
			dst = &bffmetrov1.RevisionConflictDetail{}
		case *metrov1.ReferencedDetail:
			dst = &bffmetrov1.ReferencedDetail{}
		default:
			continue
		}
		if protorelay.Convert(src, dst) != nil {
			continue
		}
		if detail, derr := connect.NewErrorDetail(dst); derr == nil {
			out.AddDetail(detail)
		}
	}
	return out
}
