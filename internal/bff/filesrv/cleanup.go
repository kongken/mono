package filesrv

import (
	"context"

	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	"google.golang.org/grpc"
)

// Cleaner removes every file of a deleted account. It is listed last in
// auth.account_cleanup (the configuration enforces it) so that, normally, the products drop
// their file_refs before the files go. The workflow keeps going past a failed product and
// every step is idempotent, so a retry always converges.
type Cleaner struct {
	client filesrvv1.AccountCleanupServiceClient
}

func NewCleaner(conn grpc.ClientConnInterface) *Cleaner {
	return &Cleaner{client: filesrvv1.NewAccountCleanupServiceClient(conn)}
}

func (*Cleaner) Name() string { return Service }

func (c *Cleaner) CleanupUserData(ctx context.Context, userID string) error {
	_, err := c.client.DeleteAccountData(ctx, &filesrvv1.DeleteAccountDataRequest{UserId: userID})
	return err
}
