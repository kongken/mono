package mail

import (
	"context"

	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/grpc"
)

// Cleaner is the mail step of closing an account.
type Cleaner struct {
	client mailv1.AccountCleanupServiceClient
}

func NewCleaner(conn grpc.ClientConnInterface) *Cleaner {
	return &Cleaner{client: mailv1.NewAccountCleanupServiceClient(conn)}
}

func (*Cleaner) Name() string { return Service }

func (c *Cleaner) CleanupUserData(ctx context.Context, userID string) error {
	_, err := c.client.CleanupUserData(ctx, &mailv1.CleanupUserDataRequest{UserId: userID})
	return err
}
