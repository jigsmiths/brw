package poststep

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jigsmiths/brw/internal/sudo"
)

const caBundleStep = `[{"command":{"base":"libexec","path":"post-install"},"type":"run",
	"args":["{{pkgshare}}/cacert.pem","{{pkgetc}}/cert.pem"]}]`

func caBundleFixture(t *testing.T, mozilla []byte) *fixture {
	t.Helper()
	script, err := os.ReadFile("testdata/ca-certificates-post-install")
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	f.ctx.Name, f.ctx.Version, f.ctx.Keg = caBundleFormula, "2026-12-03", "Cellar/ca-certificates/2026-12-03"
	f.write(f.ctx.Keg+"/libexec/post-install", string(script), 0o755)
	f.write(f.ctx.Keg+"/share/ca-certificates/cacert.pem", string(mozilla), 0o644)
	return f
}

var testKey = sync.OnceValue(func() *ecdsa.PrivateKey {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	return k
})

func testCertificate(t *testing.T, name string, edit func(*x509.Certificate)) []byte {
	t.Helper()
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		BasicConstraintsValid: true,
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	if edit != nil {
		edit(tmpl)
	}
	var key crypto.Signer = testKey()
	if strings.HasPrefix(name, "rsa") {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		key = k
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func testCertificatesPEM(t *testing.T) []byte {
	ec := testCertificate(t, "ec ca", nil)
	return slices.Concat(testCertificate(t, "rsa ca", nil), ec, ec, testCertificate(t, "ec leaf", func(c *x509.Certificate) {
		c.IsCA, c.KeyUsage = false, x509.KeyUsageDigitalSignature
	}))
}

type keychainStub struct {
	mu               sync.Mutex
	exports          map[string][]byte
	distrust         []byte
	verifiedPolicies []string
}

func (k *keychainStub) run(_ context.Context, c sudo.Command) (sudo.Result, error) {
	switch {
	case c.Exe == securityPath && c.Args[0] == "find-certificate":
		return sudo.Result{Stdout: string(k.exports[c.Args[len(c.Args)-1]])}, nil
	case c.Exe == securityPath && c.Args[0] == "verify-cert":
		b, err := os.ReadFile(c.Args[4])
		if err != nil {
			return sudo.Result{}, err
		}
		k.mu.Lock()
		k.verifiedPolicies = append(k.verifiedPolicies, c.Args[6])
		k.mu.Unlock()
		return sudo.Result{Failed: bytes.Equal(b, k.distrust)}, nil
	}
	return sudo.Result{}, nil
}

func TestCABundleOrderAndFilters(t *testing.T) {
	trusted := testCertificate(t, "rsa system", nil)
	leaf := testCertificate(t, "ec leaf", func(c *x509.Certificate) { c.IsCA = false })
	root := testCertificate(t, "ec root", nil)
	expired := testCertificate(t, "ec expired", func(c *x509.Certificate) { c.NotAfter = time.Now().Add(-time.Minute) })
	distrusted := testCertificate(t, "ec distrusted", nil)
	clientOnly := testCertificate(t, "ec client", func(c *x509.Certificate) {
		c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	})
	mozilla := testCertificate(t, "ec mozilla", nil)

	stub := &keychainStub{distrust: distrusted, exports: map[string][]byte{
		systemKeychain:      slices.Concat(trusted, leaf),
		systemRootsKeychain: slices.Concat(root, expired, distrusted, clientOnly, trusted),
	}}
	f := caBundleFixture(t, slices.Concat(root, []byte("junk between\n"), mozilla, leaf))
	f.ctx.Sudo = stub.run
	f.mustRun(caBundleStep)

	want := string(slices.Concat(trusted, []byte("\n"), root, []byte("\n"), mozilla, []byte("\n"), leaf, []byte("\n")))
	if got := f.read("etc/ca-certificates/cert.pem"); got != want {
		t.Errorf("bundle:\n%s\nwant:\n%s", got, want)
	}
	if fi, _ := os.Stat(filepath.Join(f.prefix, "etc/ca-certificates/cert.pem")); fi.Mode().Perm() != fileMode {
		t.Errorf("mode = %v", fi.Mode().Perm())
	}
	slices.Sort(stub.verifiedPolicies)
	if want := []string{"basic", "basic", "basic", "ssl"}; !slices.Equal(stub.verifiedPolicies, want) {
		t.Errorf("verify-cert policies = %v, want %v", stub.verifiedPolicies, want)
	}
}

func TestCABundleRunsAnotherScript(t *testing.T) {
	f := caBundleFixture(t, testCertificate(t, "ec ca", nil))
	f.write(f.ctx.Keg+"/libexec/post-install", "#!/bin/sh\necho ran > \"$2\"\n", 0o755)
	f.mkdir("etc/ca-certificates")
	f.mustRun(caBundleStep)
	if got := f.read("etc/ca-certificates/cert.pem"); got != "ran\n" {
		t.Errorf("cert.pem = %q, want the script's own output", got)
	}
}

func TestCABundleLeavesUnsureCasesToScript(t *testing.T) {
	garbled := "-----BEGIN CERTIFICATE-----\nnot base64\n-----END CERTIFICATE-----\n"
	cases := map[string]func(*fixture, *step){
		"unparsable certificate": func(f *fixture, _ *step) {
			f.write(f.ctx.Keg+"/share/ca-certificates/cacert.pem", garbled, 0o644)
		},
		"another formula": func(f *fixture, _ *step) { f.ctx.Name = "pkg" },
		"linux":           func(f *fixture, _ *step) { f.ctx.OS = "linux" },
		"sudo":            func(_ *fixture, s *step) { s.Sudo = sudoAlways },
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			f := caBundleFixture(t, testCertificate(t, "ec ca", nil))
			f.ctx.Sudo = (&keychainStub{}).run
			s := step{}
			edit(f, &s)
			r := &runner{ctx: context.Background(), c: f.ctx, guards: map[string]bool{}}
			keg := filepath.Join(f.prefix, f.ctx.Keg)
			done, err := r.caBundle(s, filepath.Join(keg, "libexec/post-install"),
				[]string{filepath.Join(keg, "share/ca-certificates/cacert.pem"), filepath.Join(f.prefix, "etc/ca-certificates/cert.pem")}, nil)
			if done || err != nil {
				t.Errorf("done = %v, err = %v; want the script to run", done, err)
			}
		})
	}
}

func TestSplitCertificatesLikeAwk(t *testing.T) {
	in := "lead\nx-----BEGIN CERTIFICATE-----\na\r\n-----BEGIN CERTIFICATE-----\nb\n-----END CERTIFICATE-----y\n" +
		"between\n-----BEGIN CERTIFICATE-----\nc\n-----END CERTIFICATE-----\n-----BEGIN CERTIFICATE-----\nunfinished"
	got := awkSplitCertificates([]byte(in))
	want := []string{
		"-----BEGIN CERTIFICATE-----\nb\n-----END CERTIFICATE-----y\n",
		"-----BEGIN CERTIFICATE-----\nc\n-----END CERTIFICATE-----\n",
	}
	if len(got) != len(want) {
		t.Fatalf("got %q", got)
	}
	for i := range want {
		if string(got[i]) != want[i] {
			t.Errorf("block %d = %q, want %q", i, got[i], want[i])
		}
	}
}
