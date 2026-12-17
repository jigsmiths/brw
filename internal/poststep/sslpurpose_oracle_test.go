//go:build darwin

package poststep

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"os/exec"
	"strings"
	"testing"
)

func TestSSLServerCAMatchesLibreSSL(t *testing.T) {
	netscape := func(bits byte) func(*x509.Certificate) {
		return func(c *x509.Certificate) {
			c.BasicConstraintsValid, c.IsCA, c.KeyUsage = false, false, 0
			v, err := asn1.Marshal(asn1.BitString{Bytes: []byte{bits}, BitLength: 8})
			if err != nil {
				t.Fatal(err)
			}
			c.ExtraExtensions = []pkix.Extension{{Id: oidNetscapeCertType, Value: v}}
		}
	}
	usage := func(u x509.ExtKeyUsage) func(*x509.Certificate) {
		return func(c *x509.Certificate) { c.ExtKeyUsage = []x509.ExtKeyUsage{u} }
	}
	cases := map[string]func(*x509.Certificate){
		"ca":                 nil,
		"not a ca":           func(c *x509.Certificate) { c.IsCA = false },
		"no cert sign":       func(c *x509.Certificate) { c.KeyUsage = x509.KeyUsageDigitalSignature },
		"no constraints":     func(c *x509.Certificate) { c.BasicConstraintsValid, c.IsCA = false, false },
		"no extensions":      func(c *x509.Certificate) { c.BasicConstraintsValid, c.IsCA, c.KeyUsage = false, false, 0 },
		"server auth":        usage(x509.ExtKeyUsageServerAuth),
		"client auth":        usage(x509.ExtKeyUsageClientAuth),
		"any usage":          usage(x509.ExtKeyUsageAny),
		"netscape sgc":       usage(x509.ExtKeyUsageNetscapeServerGatedCrypto),
		"microsoft sgc":      usage(x509.ExtKeyUsageMicrosoftServerGatedCrypto),
		"netscape ssl ca":    netscape(nsSSLCA),
		"netscape smime ca":  netscape(nsSMIMECA),
		"netscape server":    netscape(0x40),
		"netscape any ca":    netscape(nsAnyCA),
		"netscape no ca bit": netscape(0),
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			text := testCertificate(t, "ec "+name, edit)
			cert, err := parseCertificate(text)
			if err != nil {
				t.Fatal(err)
			}
			got, err := sslServerCA(cert)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(opensslPath, "x509", "-inform", "pem", "-purpose", "-noout")
			cmd.Stdin = strings.NewReader(string(text))
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			if want := strings.Contains(string(out), "SSL server CA : Yes"); got != want {
				t.Errorf("sslServerCA = %v, openssl says %v:\n%s", got, want, out)
			}
		})
	}
}
