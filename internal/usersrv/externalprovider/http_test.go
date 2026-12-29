package externalprovider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// A response can still be delivered after its request was cancelled (see
// rejected). The same unusable response is a rejection only while the caller is
// waiting for it.
func TestUnusableResponseAfterCancellationIsNotARejection(t *testing.T) {
	for _, tc := range []struct {
		name, contentType, body string
		status                  int
	}{
		{"empty", "application/json", "", http.StatusOK},
		{"truncated", "application/json", `{"id":`, http.StatusOK},
		{"no-content-type", "", "", http.StatusOK},
		{"bad-request", "application/json", "", http.StatusBadRequest},
	} {
		for _, cancelled := range []bool{false, true} {
			name, want := tc.name+"/waiting", ErrRejected
			if cancelled {
				name, want = tc.name+"/cancelled", ErrUnavailable
			}
			t.Run(name, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				client := newHTTPClient(roundTripFunc(func(r *http.Request) (*http.Response, error) {
					if cancelled {
						cancel()
					}
					return &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": {tc.contentType}},
						Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
				}))
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubUserURL, nil)
				if err != nil {
					t.Fatal(err)
				}
				var dst map[string]any
				if _, err := readJSON(client, req, &dst); !errors.Is(err, want) {
					t.Fatalf("err = %v, want %v", err, want)
				}
			})
		}
	}
}
