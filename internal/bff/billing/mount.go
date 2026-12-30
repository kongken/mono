package billing

import (
	"net/http"

	"connectrpc.com/connect"
	"github.com/gin-gonic/gin"
	"github.com/kongken/mono/internal/bff/ingress"
	"github.com/kongken/mono/pkg/proto/bff/billing/v1/bffbillingv1connect"
	"google.golang.org/grpc"
)

// MountRPC registers the console's payment section. The caller mounts it inside the admin perimeter.
func MountRPC(mux *http.ServeMux, conn grpc.ClientConnInterface, policies map[string]RefundPolicy, opts []connect.HandlerOption) {
	route, handler := bffbillingv1connect.NewBillingAdminServiceHandler(newAdmin(conn, policies), opts...)
	mux.Handle(route, ingress.ConnectOnly(handler))
}

// MountPublicHTTP registers the address Stripe calls. It is outside the session, CSRF and CORS rules: the
// signature is the only credential, and billing checks it.
func MountPublicHTTP(r *gin.Engine, conn grpc.ClientConnInterface) {
	r.Any(WebhookPath, gin.WrapH(NewWebhook(conn)))
}
