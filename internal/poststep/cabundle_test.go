package poststep

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"encoding/pem"
	"errors"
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
	switch {
	case strings.HasPrefix(name, "rsa"):
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		key = k
	case strings.HasPrefix(name, "ed25519"):
		_, k, err := ed25519.GenerateKey(rand.Reader)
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

func runCABundle(f *fixture, s step) (bool, error) {
	r := &runner{ctx: context.Background(), c: f.ctx, guards: map[string]bool{}}
	keg := filepath.Join(f.prefix, f.ctx.Keg)
	return r.caBundle(s, filepath.Join(keg, "libexec/post-install"),
		[]string{filepath.Join(keg, "share/ca-certificates/cacert.pem"), filepath.Join(f.prefix, "etc/ca-certificates/cert.pem")}, nil)
}

func TestCABundleLeavesUnsureCasesToScript(t *testing.T) {
	garbled := "-----BEGIN CERTIFICATE-----\nnot base64\n-----END CERTIFICATE-----\n"
	badDER := "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"
	mozilla := func(f *fixture, body string) { f.write(f.ctx.Keg+"/share/ca-certificates/cacert.pem", body, 0o644) }
	keychain := func(f *fixture, pem []byte) {
		f.ctx.Sudo = (&keychainStub{exports: map[string][]byte{systemKeychain: pem}}).run
	}
	cases := map[string]func(*fixture, *step){
		"unparsable certificate": func(f *fixture, _ *step) { mozilla(f, garbled) },
		"malformed DER":          func(f *fixture, _ *step) { mozilla(f, badDER) },
		"ed25519 in bundle":      func(f *fixture, _ *step) { mozilla(f, string(testCertificate(t, "ed25519 ca", nil))) },
		"ed25519 in keychain":    func(f *fixture, _ *step) { keychain(f, testCertificate(t, "ed25519 ca", nil)) },
		"unparsable keychain":    func(f *fixture, _ *step) { keychain(f, []byte(garbled)) },
		"malformed nsCertType": func(f *fixture, _ *step) {
			keychain(f, testCertificate(t, "ec ns", func(c *x509.Certificate) {
				c.ExtraExtensions = []pkix.Extension{{Id: oidNetscapeCertType, Value: []byte{0xff}}}
			}))
		},
		"missing script": func(f *fixture, _ *step) { _ = os.Remove(f.abs(f.ctx.Keg + "/libexec/post-install")) },
		"missing bundle": func(f *fixture, _ *step) {
			_ = os.Remove(f.abs(f.ctx.Keg + "/share/ca-certificates/cacert.pem"))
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
			if done, err := runCABundle(f, s); done || err != nil {
				t.Errorf("done = %v, err = %v; want the script to run", done, err)
			}
		})
	}
}

func TestCABundleReportsFailures(t *testing.T) {
	cases := map[string]func(*testing.T, *fixture){
		"keychain export fails": func(_ *testing.T, f *fixture) {
			f.ctx.Sudo = func(context.Context, sudo.Command) (sudo.Result, error) {
				return sudo.Result{}, errors.New("security failed")
			}
		},
		"no temp dir":          func(_ *testing.T, f *fixture) { f.ctx.Temp = f.abs("missing") },
		"bundle dir is a file": func(_ *testing.T, f *fixture) { f.write("etc/ca-certificates", "", 0o644) },
		"bundle not removable": func(t *testing.T, f *fixture) {
			f.write("etc/ca-certificates/cert.pem", "old", 0o644)
			dir := f.abs("etc/ca-certificates")
			if err := os.Chmod(dir, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		},
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			f := caBundleFixture(t, testCertificate(t, "ec ca", nil))
			f.ctx.Sudo = (&keychainStub{}).run
			edit(t, f)
			if done, err := runCABundle(f, step{}); !done || err == nil {
				t.Errorf("done = %v, err = %v; want the failure reported", done, err)
			}
		})
	}
}

func TestCABundleSkipsExcludedKeys(t *testing.T) {
	certs, err := parseCertificates(testCertificate(t, "ec excluded", nil))
	if err != nil {
		t.Fatal(err)
	}
	spki := sha256.Sum256(certs[0].cert.RawSubjectPublicKeyInfo)
	b := &caBundleBuilder{excluded: []spkiSHA256{spkiSHA256(hex.EncodeToString(spki[:]))}, seen: map[[sha256.Size]byte]bool{}}
	if err := b.appendUniqueCertificate(certs[0]); err != nil || b.out.Len() > 0 {
		t.Errorf("err = %v, out = %q; want the certificate left out", err, b.out.String())
	}
}

func TestWillExpireLikeLibreSSL(t *testing.T) {
	tbs := func(t *testing.T, notAfter time.Time, params string) []byte {
		t.Helper()
		when, err := asn1.MarshalWithParams(notAfter, params)
		if err != nil {
			t.Fatal(err)
		}
		validity, err := asn1.Marshal(struct{ NotBefore, NotAfter asn1.RawValue }{asn1.RawValue{FullBytes: when}, asn1.RawValue{FullBytes: when}})
		if err != nil {
			t.Fatal(err)
		}
		null := asn1.RawValue{FullBytes: asn1.NullBytes}
		raw, err := asn1.Marshal(struct {
			Serial                      int
			Signature, Issuer, Validity asn1.RawValue
		}{1, null, null, asn1.RawValue{FullBytes: validity}})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	now := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	cases := map[string]struct {
		notAfter time.Time
		params   string
		want     bool
	}{
		"utc in future":               {now.AddDate(1, 0, 0), "utc", false},
		"utc in past":                 {now.AddDate(-1, 0, 0), "utc", true},
		"generalized before cutover":  {time.Date(2046, 10, 18, 0, 0, 0, 0, time.UTC), "generalized", true},
		"generalized from cutover on": {time.Date(2051, 1, 1, 0, 0, 0, 0, time.UTC), "generalized", false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c := &x509.Certificate{RawTBSCertificate: tbs(t, tc.notAfter, tc.params), NotAfter: tc.notAfter}
			if got, err := willExpire(c, now); err != nil || got != tc.want {
				t.Errorf("willExpire = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
	if _, err := willExpire(&x509.Certificate{RawTBSCertificate: []byte{0xff}}, now); !errors.Is(err, errCABundleUnsure) {
		t.Errorf("garbled TBS: err = %v, want errCABundleUnsure", err)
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
