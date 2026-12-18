//go:build darwin

package poststep

import (
	"bytes"
	"crypto/x509"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestCABundleMatchesScript(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the script, which takes about ten seconds")
	}
	exported, err := exec.Command(securityPath, "find-certificate", "-a", "-p", systemRootsKeychain).Output()
	if err != nil {
		t.Fatal(err)
	}
	mozilla := append(exported, testCertificatesPEM(t)...)

	f := caBundleFixture(t, mozilla)
	start := time.Now()
	f.mustRun(caBundleStep)
	inProcess := time.Since(start)
	got := f.read("etc/ca-certificates/cert.pem")

	want := filepath.Join(t.TempDir(), "cert.pem")
	start = time.Now()
	if out, err := exec.Command(filepath.Join(f.prefix, f.ctx.Keg, "libexec/post-install"),
		filepath.Join(f.prefix, f.ctx.Keg, "share/ca-certificates/cacert.pem"), want).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	script := time.Since(start)
	t.Logf("in process %v, script %v", inProcess, script)
	b, err := os.ReadFile(want)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal([]byte(got), b) {
		t.Errorf("bundles differ: in process %d bytes, script %d", len(got), len(b))
		g, w := awkSplitCertificates([]byte(got)), awkSplitCertificates(b)
		for i := range min(len(g), len(w)) {
			if !bytes.Equal(g[i], w[i]) {
				t.Errorf("certificate %d: in process %s, script %s", i, commonName(t, g[i]), commonName(t, w[i]))
				break
			}
		}
	}
}

func testCertificatesPEM(t *testing.T) []byte {
	ec := testCertificate(t, "ec ca", nil)
	return slices.Concat(testCertificate(t, "rsa ca", nil), ec, ec, testCertificate(t, "ec leaf", func(c *x509.Certificate) {
		c.IsCA, c.KeyUsage = false, x509.KeyUsageDigitalSignature
	}))
}

func commonName(t *testing.T, text []byte) string {
	c, err := parseCertificate(text)
	if err != nil {
		t.Fatal(err)
	}
	return c.Subject.CommonName
}
