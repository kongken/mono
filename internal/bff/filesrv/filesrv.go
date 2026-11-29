// Package filesrv is the BFF's side of the internal file service. The BFF is the only
// orchestrator between a business service and filesrv: it reserves, confirms and releases
// files on behalf of the signed-in user, and compensates through the release outbox when
// one side succeeds and the other does not. Business services never call filesrv.
package filesrv

import (
	"google.golang.org/grpc"

	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
)

// Service is the name of filesrv in the route table and in auth.account_cleanup.
const Service = "filesrv"

// Namespaces name the business services that own files. They are the filesrv policy
// namespaces and, on a claim, the consumer.
const (
	NamespaceTripmap  = "tripmap"
	NamespaceTimeline = "timeline"
)

// Client is the typed gRPC client of filesrv.
type Client struct {
	files filesrvv1.FileServiceClient
}

// New wraps a signed connection to filesrv.
func New(conn grpc.ClientConnInterface) *Client {
	return &Client{files: filesrvv1.NewFileServiceClient(conn)}
}

// Files returns the raw FileService client for calls the helpers do not wrap.
func (c *Client) Files() filesrvv1.FileServiceClient { return c.files }
