package poststep

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"testing"
)

func TestSSLServerCAWithoutGoCertificates(t *testing.T) {
	nsCertType := func(value ...byte) []pkix.Extension {
		return []pkix.Extension{{Id: oidNetscapeCertType, Value: value}}
	}
	cases := map[string]struct {
		cert *x509.Certificate
		want bool
	}{
		"v1 self-signed":    {&x509.Certificate{Version: 1, RawSubject: []byte("ca"), RawIssuer: []byte("ca")}, true},
		"empty nsCertType":  {&x509.Certificate{Version: 3, Extensions: nsCertType(0x03, 0x01, 0x00)}, false},
		"nsCertType SSL CA": {&x509.Certificate{Version: 3, Extensions: nsCertType(0x03, 0x02, 0x00, nsSSLCA)}, true},
		"nsCertType S/MIME": {&x509.Certificate{Version: 3, Extensions: nsCertType(0x03, 0x02, 0x00, nsSMIMECA)}, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got, err := sslServerCA(tc.cert); err != nil || got != tc.want {
				t.Errorf("sslServerCA = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
	malformed := &x509.Certificate{Version: 3, Extensions: nsCertType(0xff)}
	if _, err := sslServerCA(malformed); !errors.Is(err, errCABundleUnsure) {
		t.Errorf("malformed nsCertType: err = %v, want errCABundleUnsure", err)
	}
}
