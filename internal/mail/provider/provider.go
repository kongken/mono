// Package provider is what the mail business needs from the mail host (Google Workspace), as
// interfaces and errors. internal/mail/google implements it; tests use the same implementation
// against a local fake server.
//
// Every operation names an account or domain, and the implementation refuses one outside the
// managed domains before it sends anything (ErrUnmanaged).
package provider

import (
	"context"
	"errors"
	"io"
	"time"
)

// The ways a call can fail. Errors carry an operation, a status and a short reason code; they
// never carry an address, a query, a URL or a body.
var (
	// ErrUnmanaged is the refusal of a target outside the managed domains. Nothing was sent.
	ErrUnmanaged = errors.New("target is not on a managed domain")
	ErrNotFound  = errors.New("not found")
	// ErrConflict means the address or name is already in use.
	ErrConflict = errors.New("already exists")
	// ErrInvalid means the provider refused the values that were sent.
	ErrInvalid = errors.New("refused as invalid")
	// ErrUnauthorized means the service account lacks the scope or privilege for this call.
	ErrUnauthorized = errors.New("not authorized")
	// ErrNotReady means the account exists but its mail service does not answer yet.
	ErrNotReady = errors.New("not ready")
	// ErrTemporary is everything worth repeating: rate limits, 5xx, network trouble.
	ErrTemporary = errors.New("temporarily unavailable")
	// ErrTooLarge means the content is over the size limit.
	ErrTooLarge = errors.New("too large")
)

// Account identifies one Workspace account. Email decides whether it is managed; ProviderID, when
// known, is what is actually addressed, so a renamed or recreated account is never hit by name.
type Account struct {
	Email      string
	ProviderID string
}

// User is a Workspace account as the provider reports it.
type User struct {
	ProviderID string
	Email      string
	Suspended  bool
	// Marker is the mailbox ID this service wrote when it created the account; empty on
	// every account it did not create.
	Marker string
}

// NewUser describes an account to create.
type NewUser struct {
	Email      string
	GivenName  string
	FamilyName string
	// Password is the generated initial password. It is never stored or logged.
	Password string
	// Marker is stored on the account and proves later that this service created it.
	Marker string
}

// Directory manages accounts.
type Directory interface {
	// GetUser finds an account by provider ID, or by address when the ID is empty. An address
	// that is an alias finds the account behind it, whose Email then differs.
	GetUser(ctx context.Context, a Account) (User, error)
	CreateUser(ctx context.Context, u NewUser) (User, error)
	SetSuspended(ctx context.Context, a Account, suspended bool) error
	SetPassword(ctx context.Context, a Account, password string) error
	DeleteUser(ctx context.Context, a Account) error
}

// Label is a mail label.
type Label struct {
	ID     string
	Name   string
	System bool
}

// ThreadQuery selects a page of conversations.
type ThreadQuery struct {
	LabelID   string
	Query     string
	PageSize  int
	PageToken string
}

// ThreadSummary is one line of a conversation list.
type ThreadSummary struct {
	ID       string
	Subject  string
	Senders  []string
	Snippet  string
	Date     time.Time
	Unread   bool
	Messages int
}

// Address is a mail address with an optional display name.
type Address struct {
	Name  string
	Email string
}

// Attachment describes a file of a message. ID is its position in the message and stays the same;
// Gmail's own attachment IDs do not.
type Attachment struct {
	ID          string
	Filename    string
	ContentType string
	Size        int64
}

// Message is one mail with its readable bodies. HTML is the sender's markup, untrusted.
type Message struct {
	ID          string
	From        Address
	To          []Address
	Cc          []Address
	Date        time.Time
	Subject     string
	Unread      bool
	Text        string
	HTML        string
	Truncated   bool
	Attachments []Attachment
}

// Thread is a conversation.
type Thread struct {
	ID       string
	Subject  string
	Messages []Message
}

// MaxContent is the largest attachment or message that can be downloaded.
const MaxContent = 25 << 20

// Reader reads mail as the owner of the account, with a read-only scope. It has no operation that
// changes a mailbox.
type Reader interface {
	ListLabels(ctx context.Context, a Account) ([]Label, error)
	ListThreads(ctx context.Context, a Account, q ThreadQuery) (threads []ThreadSummary, next string, err error)
	GetThread(ctx context.Context, a Account, id string) (Thread, error)
	// OpenAttachment and OpenMessage stream the content. The reader ends with an error when the
	// content is incomplete or over MaxContent, never with a silent cut.
	OpenAttachment(ctx context.Context, a Account, messageID, attachmentID string) (filename string, body io.ReadCloser, err error)
	OpenMessage(ctx context.Context, a Account, messageID string) (io.ReadCloser, error)
}

// Profile is what the owner can see of the account itself.
type Profile struct {
	TwoStepEnrolled bool
	TwoStepEnforced bool
}

// Disposition is what happens to the copy of a forwarded mail in the mailbox.
type Disposition string

const (
	DispositionKeep     Disposition = "leaveInInbox"
	DispositionMarkRead Disposition = "markRead"
	DispositionArchive  Disposition = "archive"
	DispositionTrash    Disposition = "trash"
)

// ForwardingAddress is a target of forwarding; mail goes there only once its owner confirmed.
type ForwardingAddress struct {
	Email    string
	Verified bool
}

// Forwarding is the automatic forwarding of a mailbox.
type Forwarding struct {
	Enabled     bool
	Address     string
	Disposition Disposition
	Addresses   []ForwardingAddress
}

// Vacation is the automatic reply. Formatted says the reply has HTML the plain body does not show.
type Vacation struct {
	Enabled      bool
	Subject      string
	Body         string
	Formatted    bool
	Start, End   time.Time
	ContactsOnly bool
	DomainOnly   bool
}

// AppToken is the access a third-party application was given.
type AppToken struct {
	ClientID string
	Name     string
	Scopes   []string
}

// Storage is what the account uses, from a report of the day AsOf. Total is 0 without a limit.
type Storage struct {
	Used, Mail, Total int64
	AsOf              time.Time
}

// Settings are the self-service functions. They need different scopes, so one of them can be
// refused (ErrUnauthorized) while the others work.
type Settings interface {
	GetProfile(ctx context.Context, a Account) (Profile, error)
	UpdateName(ctx context.Context, a Account, given, family string) error
	ListAliases(ctx context.Context, a Account) ([]string, error)
	GetForwarding(ctx context.Context, a Account) (Forwarding, error)
	// AddForwardingAddress registers a target. Google mails it a confirmation link unless it
	// needs none; the result says whether it can be used now.
	AddForwardingAddress(ctx context.Context, a Account, address string) (ForwardingAddress, error)
	SetForwarding(ctx context.Context, a Account, f Forwarding) error
	GetVacation(ctx context.Context, a Account) (Vacation, error)
	SetVacation(ctx context.Context, a Account, v Vacation) (Vacation, error)
	SignOut(ctx context.Context, a Account) error
	ListAppTokens(ctx context.Context, a Account) ([]AppToken, error)
	RevokeAppToken(ctx context.Context, a Account, clientID string) error
	// GetStorage returns ErrNotReady while there is no report yet.
	GetStorage(ctx context.Context, a Account) (Storage, error)
}

// Domain is a domain of the Workspace customer.
type Domain struct {
	Name      string
	Verified  bool
	Primary   bool
	CreatedAt time.Time
}

// Group is a mail group; ID is its immutable provider ID.
type Group struct {
	ID      string
	Email   string
	Name    string
	Members int
}

// Member is somebody a group delivers to.
type Member struct {
	ID    string
	Email string
}

// Domains manages users' own domains and what lies inside them. The operations on a domain itself
// accept only domains this service registered, never a hosted mail domain. There is no
// operation that lists the domains of the customer.
type Domains interface {
	// CheckHosting looks whether the Workspace of adminSubject has the domain and lets this service
	// manage accounts on it. It is for a domain that is not managed yet, and changes nothing.
	// ErrNotReady means that there is no such administrator.
	CheckHosting(ctx context.Context, name, adminSubject string) (Domain, error)

	GetDomain(ctx context.Context, name string) (Domain, error)
	AddDomain(ctx context.Context, name string) error
	// VerificationToken is the public TXT value that proves control of the domain.
	VerificationToken(ctx context.Context, name string) (string, error)
	// VerifyDomain looks for the TXT record now; ErrInvalid means it is not there yet.
	VerifyDomain(ctx context.Context, name string) error
	DeleteDomain(ctx context.Context, name string) error

	CreateAlias(ctx context.Context, a Account, alias string) error
	DeleteAlias(ctx context.Context, a Account, alias string) error

	ListGroups(ctx context.Context, domain string) ([]Group, error)
	CreateGroup(ctx context.Context, email, name string) (Group, error)
	FindGroup(ctx context.Context, email string) (Group, error)
	// The group operations first look the group up by ID and answer ErrNotFound unless it lies on
	// domain.
	DeleteGroup(ctx context.Context, domain, groupID string) error
	ListMembers(ctx context.Context, domain, groupID string) ([]Member, error)
	AddMember(ctx context.Context, domain, groupID, email string) (Member, error)
	RemoveMember(ctx context.Context, domain, groupID, memberID string) error
}
