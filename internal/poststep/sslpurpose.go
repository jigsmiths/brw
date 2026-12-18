package poststep

import (
	"bytes"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"fmt"
	"slices"
)

var (
	oidKeyUsage         = asn1.ObjectIdentifier{2, 5, 29, 15}
	oidExtKeyUsage      = asn1.ObjectIdentifier{2, 5, 29, 37}
	oidNetscapeCertType = asn1.ObjectIdentifier{2, 16, 840, 1, 113730, 1, 1}
)

const (
	nsObjSignCA = 0x01
	nsSMIMECA   = 0x02
	nsSSLCA     = 0x04
	nsAnyCA     = nsSSLCA | nsSMIMECA | nsObjSignCA
)

type caVerdict int

const (
	caNot caVerdict = iota
	caByNetscape
	caByOtherRule
)

// sslServerCA is LibreSSL's x509_purp.c check_purpose_ssl_server with ca set.
func sslServerCA(c *x509.Certificate) (bool, error) {
	if hasExtension(c, oidExtKeyUsage) && !slices.ContainsFunc(c.ExtKeyUsage, func(u x509.ExtKeyUsage) bool {
		return u == x509.ExtKeyUsageServerAuth || u == x509.ExtKeyUsageNetscapeServerGatedCrypto ||
			u == x509.ExtKeyUsageMicrosoftServerGatedCrypto
	}) {
		return false, nil
	}
	ns, hasNS, err := netscapeCertType(c)
	if err != nil {
		return false, err
	}
	switch checkCA(c, ns, hasNS) {
	case caNot:
		return false, nil
	case caByNetscape:
		return ns&nsSSLCA != 0, nil
	}
	return true, nil
}

func checkCA(c *x509.Certificate, ns byte, hasNS bool) caVerdict {
	hasKU := hasExtension(c, oidKeyUsage)
	if hasKU && c.KeyUsage&x509.KeyUsageCertSign == 0 {
		return caNot
	}
	switch {
	case c.BasicConstraintsValid:
		if c.IsCA {
			return caByOtherRule
		}
		return caNot
	case c.Version == 1 && bytes.Equal(c.RawSubject, c.RawIssuer):
		return caByOtherRule
	case hasKU:
		return caByOtherRule
	case hasNS && ns&nsAnyCA != 0:
		return caByNetscape
	}
	return caNot
}

func netscapeCertType(c *x509.Certificate) (byte, bool, error) {
	for _, e := range c.Extensions {
		if !e.Id.Equal(oidNetscapeCertType) {
			continue
		}
		var bits asn1.BitString
		if rest, err := asn1.Unmarshal(e.Value, &bits); err != nil || len(rest) > 0 {
			return 0, false, fmt.Errorf("%w: nsCertType", errCABundleUnsure)
		}
		if len(bits.Bytes) == 0 {
			return 0, true, nil
		}
		return bits.Bytes[0], true, nil
	}
	return 0, false, nil
}

func hasExtension(c *x509.Certificate, id asn1.ObjectIdentifier) bool {
	return slices.ContainsFunc(c.Extensions, func(e pkix.Extension) bool { return e.Id.Equal(id) })
}
