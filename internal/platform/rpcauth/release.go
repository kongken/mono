package rpcauth

import (
	"context"
	"regexp"
	"strings"
)

// The controlled release identity. Publishing, activating and rolling back platform artifacts
// (the flight airport catalog) is not a user action: the BFF signs these calls only for a publisher
// it has configured, with the role below and a subject made of the prefix and the publisher's
// configured ID. A signed-in user's subject (a user ID) can never carry the prefix, so even a
// user who somehow held the role name is refused by the services' own check.
const (
	// ReleaseRole is the required_role of the release RPCs in proto.
	ReleaseRole = "platform-release"
	// ReleaseSubjectPrefix starts the subject of every release credential.
	ReleaseSubjectPrefix = "release:"
)

var publisherIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{2,31}$`)

// ValidPublisherID reports whether id is an acceptable configured publisher ID.
func ValidPublisherID(id string) bool { return publisherIDPattern.MatchString(id) }

// ReleaseSubject is the credential subject of a publisher.
func ReleaseSubject(publisherID string) string { return ReleaseSubjectPrefix + publisherID }

// ReleaseActor returns the verified publisher subject of the current call ("release:<id>"), or
// false when the call was not made by the release identity: no subject, a subject without the
// prefix, or without the role.
func ReleaseActor(ctx context.Context) (string, bool) {
	c := CallFrom(ctx)
	id, ok := strings.CutPrefix(c.UserID, ReleaseSubjectPrefix)
	if !ok || !ValidPublisherID(id) || !HasRole(c.Roles, ReleaseRole) {
		return "", false
	}
	return c.UserID, true
}
