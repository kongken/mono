package billing

import (
	"context"

	billingv1 "github.com/kongken/mono/pkg/proto/billing/v1"
	"google.golang.org/grpc"
)

// Cleaner is the billing step of closing an account.
type Cleaner struct {
	client billingv1.AccountCleanupServiceClient
}

func NewCleaner(conn grpc.ClientConnInterface) *Cleaner {
	return &Cleaner{client: billingv1.NewAccountCleanupServiceClient(conn)}
}

func (*Cleaner) Name() string { return Service }

func (c *Cleaner) CleanupUserData(ctx context.Context, userID string) error {
	_, err := c.client.CleanupUserData(ctx, &billingv1.CleanupUserDataRequest{UserId: userID})
	return err
}
