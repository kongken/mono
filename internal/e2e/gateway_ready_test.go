package e2e_test

import (
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// The gateway scenario once sent its first console request 0.16 s before Caddy had that host's certificate
// and failed with "tls: internal error". This listener behaves like that Caddy without needing one: its
// port is open from the start and each host gets its certificate only after a few refused handshakes.
func TestWaitCertificatesOutlastsAnOpenPortWithoutCertificates(t *testing.T) {
	hosts := gatewaySets[0].hosts()
	var mu sync.Mutex
	refused := map[string]int{}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("waiting for the certificates must not send a request")
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		mu.Lock()
		defer mu.Unlock()
		if refused[hello.ServerName] < 3 {
			refused[hello.ServerName]++
			return nil, errors.New("no certificate yet")
		}
		return nil, nil // the server's own certificate
	}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	handshake := func(host string) error {
		c, err := tls.Dial("tcp", srv.Listener.Addr().String(), &tls.Config{InsecureSkipVerify: true, ServerName: host}) //nolint:gosec // a test listener
		if err == nil {
			_ = c.Close()
		}
		return err
	}

	waitPort(t, port, "listener", "")
	if err := handshake(hosts[0]); err == nil || !strings.Contains(err.Error(), "tls: internal error") {
		t.Fatalf("an open port must not be enough here, got %v", err)
	}
	waitCertificates(t, port, hosts, "listener", "")
	for _, host := range hosts {
		if err := handshake(host); err != nil {
			t.Errorf("%s: %v", host, err)
		}
	}
}
