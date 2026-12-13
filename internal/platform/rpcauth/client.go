package rpcauth

import (
	"context"

	"github.com/kongken/mono/internal/platform/servicetoken"
	"go.opentelemetry.io/otel/propagation"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// UnaryClientInterceptor signs one credential per call for audience and sends the
// fixed metadata set built from the Call in ctx. The outgoing metadata is
// rebuilt from scratch, so nothing a caller put in ctx reaches the service.
// Anonymous calls (empty UserID) are signed too.
func UnaryClientInterceptor(signer *servicetoken.Signer, audience string) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		ctx, err := outgoingContext(ctx, signer, audience, method)
		if err != nil {
			return err
		}
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}

// StreamClientInterceptor is UnaryClientInterceptor for streaming methods: one
// credential is signed when the stream is opened, bound to the stream's method,
// and the metadata is rebuilt from scratch the same way.
func StreamClientInterceptor(signer *servicetoken.Signer, audience string) grpc.StreamClientInterceptor {
	return func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
		ctx, err := outgoingContext(ctx, signer, audience, method)
		if err != nil {
			return nil, err
		}
		return streamer(ctx, desc, cc, method, opts...)
	}
}

// outgoingContext signs the credential for method and returns ctx carrying the
// fixed outgoing metadata set.
func outgoingContext(ctx context.Context, signer *servicetoken.Signer, audience, method string) (context.Context, error) {
	call := CallFrom(ctx)
	// Roles travel only to methods that declare a role requirement, so a
	// service that never asks for roles never sees them.
	var roles []string
	if RequiredRole(method) != "" {
		roles = call.Roles
	}
	token, err := signer.SignRoles(audience, method, call.UserID, roles)
	if err != nil {
		return nil, status.Error(codes.Internal, "sign service credential")
	}
	md := metadata.Pairs(MetadataAuthorization, "Bearer "+token, MetadataRequestID, NormalizeRequestID(call.RequestID))
	if ip := validIP(call.ClientIP); ip != "" {
		md.Set(MetadataClientIP, ip)
	}
	if RequiredRole(method) != "" {
		md.Set(MetadataChannel, NormalizeChannel(call.Channel))
		if id := NormalizeTokenID(call.TokenID); id != "" {
			md.Set(MetadataTokenID, id)
		}
	}
	if call.TripmapSchema != "" {
		md.Set(MetadataTripmapSchema, call.TripmapSchema)
	}
	if call.TripmapRegions != "" {
		md.Set(MetadataTripmapRegions, call.TripmapRegions)
	}
	if tp := NormalizeTraceparent(call.TraceParent); tp != "" {
		md.Set(MetadataTraceparent, tp)
	} else {
		propagation.TraceContext{}.Inject(ctx, mdCarrier(md))
		if len(md.Get(MetadataTraceparent)) == 0 {
			md.Set(MetadataTraceparent, newTraceparent())
		}
	}
	return metadata.NewOutgoingContext(ctx, md), nil
}
