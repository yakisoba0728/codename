package gateway

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/transport/agentwire"
)

type refusingIntake struct{}

func (refusingIntake) Enroll(context.Context, *agentwire.EnrollRequest) (*agentwire.EnrollResponse, error) {
	return nil, context.Canceled
}

func (refusingIntake) Return(context.Context, *agentwire.ReturnRequest) (*agentwire.ReturnResponse, error) {
	return nil, context.Canceled
}

func selfSignedCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}, &x509.Certificate{SerialNumber: big.NewInt(1)}, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestEnrollmentRefusesOversizedHeaders(t *testing.T) {
	server, err := Enrollment(selfSignedCertificate(t), refusingIntake{}, func(context.Context, EnrollmentEvent) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	listener, err := new(net.ListenConfig).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.ServeTLS(listener, "", "") }()
	t.Cleanup(func() { _ = server.Close() })
	target := "https://" + listener.Addr().String() + "/codename.agent.v1.EnrollmentService/Enroll"

	for name, transport := range map[string]*http.Transport{
		"h2": {ForceAttemptHTTP2: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13}},
		"h1": {TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{}, TLSClientConfig: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(transport.CloseIdleConnections)
			request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, target, strings.NewReader(""))
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("X-Pad", strings.Repeat("a", 64<<10))
			response, err := (&http.Client{Transport: transport, Timeout: 10 * time.Second}).Do(request)
			if err != nil {
				// HTTP/2 refuses oversized headers by client check or server GOAWAY.
				if name == "h2" && (strings.Contains(err.Error(), "advertised limit") || strings.Contains(err.Error(), "COMPRESSION_ERROR")) {
					return
				}
				t.Fatal(err)
			}
			defer func() { _ = response.Body.Close() }()
			if response.StatusCode != http.StatusRequestHeaderFieldsTooLarge {
				t.Fatalf("status %d, want %d", response.StatusCode, http.StatusRequestHeaderFieldsTooLarge)
			}
		})
	}
}

func TestOperationsBoundsHeadersAndIdleConnections(t *testing.T) {
	g := &Gateway{Authority: &scriptedAuthority{}, Inbox: &receiptInbox{}, Relay: relayStub{}}
	server, err := g.Operations(selfSignedCertificate(t), x509.NewCertPool())
	if err != nil {
		t.Fatal(err)
	}
	if server.MaxHeaderBytes <= 0 || server.MaxHeaderBytes > 16<<10 {
		t.Fatalf("MaxHeaderBytes = %d, want 1..16 KiB", server.MaxHeaderBytes)
	}
	if server.IdleTimeout <= 0 {
		t.Fatal("IdleTimeout unset")
	}
	if server.ReadTimeout != 0 || server.WriteTimeout != 0 {
		t.Fatal("per-request deadlines would cut the long-lived agent stream")
	}
}

type relayStub struct{}

func (relayStub) Work(context.Context, Scope) <-chan *agentwire.SignedEnvelope { return nil }
func (relayStub) Observe(context.Context, Scope, *agentwire.Observation) error { return nil }
