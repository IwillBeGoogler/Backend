package introspect

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain/diagram"
)

func TestTLSConfig(t *testing.T) {
	if c := tlsConfig(diagram.DBTarget{Host: "db.example.com"}); c != nil {
		t.Fatalf("ssl off: want no tls config, got %+v", c)
	}
	if c := tlsConfig(diagram.DBTarget{Host: "db.example.com", SSLInsecure: true}); c != nil {
		t.Fatalf("ssl off with sslInsecure: want no tls config, got %+v", c)
	}
	c := tlsConfig(diagram.DBTarget{Host: "db.example.com", SSL: true})
	if c == nil || c.InsecureSkipVerify || c.ServerName != "db.example.com" || c.MinVersion < tls.VersionTLS12 {
		t.Fatalf("verified config = %+v", c)
	}
	c = tlsConfig(diagram.DBTarget{Host: "db.example.com", SSL: true, SSLInsecure: true})
	if c == nil || !c.InsecureSkipVerify || c.MinVersion < tls.VersionTLS12 {
		t.Fatalf("opt-out config = %+v", c)
	}
}

func TestCertErrorHint(t *testing.T) {
	for _, err := range []error{
		fmt.Errorf("failed to connect: %w", x509.UnknownAuthorityError{}),
		errors.New("tls: failed to verify certificate: x509: certificate is valid for a, not b"),
	} {
		if m := friendlyError(err, err.Error()); !strings.Contains(m, "certificate could not be verified") || !strings.Contains(m, "sslInsecure") {
			t.Errorf("%v: msg = %q", err, m)
		}
	}
	if m := friendlyError(errors.New("other"), "other"); m != "other" {
		t.Errorf("msg = %q", m)
	}
}
