// Package provider describes what billing needs from the payment processor, without naming one.
// The Stripe adapter implements it; the tests put a local fake behind the same adapter.
package provider

import (
	"errors"
	"time"
)

// The kinds of failure a caller tells apart. Every adapter error unwraps to one of them.
var (
	// ErrTemporary: the outcome is unknown or the processor is unavailable; ask again later.
	ErrTemporary = errors.New("payment processor unavailable")
	// ErrInvalid: the request was refused and repeating it changes nothing.
	ErrInvalid = errors.New("payment processor refused the request")
	// ErrUnauthorized: the key is not valid or may not do this.
	ErrUnauthorized = errors.New("payment processor refused the key")
	ErrNotFound     = errors.New("not found at the payment processor")
	// ErrAlreadyRefunded: the money went back already, by whatever way.
	ErrAlreadyRefunded = errors.New("already refunded")
	// ErrSignature: a webhook that was not signed by the processor, or too long ago.
	ErrSignature = errors.New("invalid webhook signature")
	// ErrPayload: a signed webhook that cannot be read.
	ErrPayload = errors.New("unreadable webhook")
)

// NewSession describes a checkout page. It carries everything the processor is told: no address, no
// domain and no user.
type NewSession struct {
	// PaymentID is billing's ID; the processor returns it with every answer.
	PaymentID   string
	Description string
	AmountMinor int64
	Currency    string
	ExpiresAt   time.Time
	SuccessURL  string
	CancelURL   string
}

// SessionState is what became of a checkout page.
type SessionState string

const (
	// SessionOpen can be paid.
	SessionOpen SessionState = "open"
	// SessionPaid: the money is there.
	SessionPaid SessionState = "paid"
	// SessionProcessing was submitted, but the money has not arrived.
	SessionProcessing SessionState = "processing"
	// SessionFailed was submitted and the payment failed for good.
	SessionFailed SessionState = "failed"
	// SessionExpired can no longer be paid.
	SessionExpired SessionState = "expired"
)

// Session is a checkout page as the processor reports it.
type Session struct {
	ID string
	// PaymentID is the billing ID the page was opened with.
	PaymentID   string
	State       SessionState
	AmountMinor int64
	Currency    string
	Livemode    bool
	// ProviderPaymentID is set once the page was submitted.
	ProviderPaymentID string
	// URL is the page's address while it is open. It is handed to the payer and kept nowhere.
	URL string
}

// NewRefund describes a full refund.
type NewRefund struct {
	// RefundID is billing's ID, returned with the refund.
	RefundID          string
	ProviderPaymentID string
	AmountMinor       int64
}

// RefundState is what became of a refund.
type RefundState string

const (
	RefundPending   RefundState = "pending"
	RefundSucceeded RefundState = "succeeded"
	RefundFailed    RefundState = "failed"
)

// Refund is a refund as the processor reports it, whoever made it.
type Refund struct {
	ID string
	// RefundID is the billing ID it was made with; empty when it was made elsewhere.
	RefundID    string
	AmountMinor int64
	State       RefundState
	CreatedAt   time.Time
}

// Dispute is a payer's objection at their bank.
type Dispute struct {
	ID        string
	Status    string
	CreatedAt time.Time
}

// Event is a verified webhook, reduced to what it is about. What happened is looked up afterwards.
type Event struct {
	ID       string
	Type     string
	Livemode bool
	// SessionID and PaymentID name a checkout page; ProviderPaymentID names a payment. All are empty for
	// an event billing does not use.
	SessionID         string
	PaymentID         string
	ProviderPaymentID string
}
