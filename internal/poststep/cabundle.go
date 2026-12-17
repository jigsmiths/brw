package poststep

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jigsmiths/brw/internal/sudo"
)

const (
	caBundleFormula     = "ca-certificates"
	caBundleScript      = "post-install"
	systemKeychain      = "/Library/Keychains/System.keychain"
	systemRootsKeychain = "/System/Library/Keychains/SystemRootCertificates.keychain"
	pemBegin            = "-----BEGIN CERTIFICATE-----"
	pemEnd              = "-----END CERTIFICATE-----"
)

type (
	scriptSHA256 string
	spkiSHA256   string
)

var caBundleScripts = map[scriptSHA256][]spkiSHA256{
	"da9391b40cabf30802bab7f27cfbdd4292bbc79155a4731e671526351ee24825": {
		"bd153ed7b0434f6886b17bce8bbe84ed340c7132d702a8f4fa318f756ecbd6f3",
		"c619e4780ed8e0abeda24ad732567de4383a7ea941338f6d1a7d1b49ac792fe9",
		"8d417db2dd8bf5e3084d1e3f196d583849d81bdd4c00c70b9d39369e96b8c782",
	},
}

var errCABundleUnsure = errors.New("the certificate needs the script to judge it")

// Unlike brew, caBundle writes the script's bundle in process instead of running the script.
func (r *runner) caBundle(s step, program string, args, env []string) (done bool, err error) {
	if r.c.Name != caBundleFormula || r.c.cask() || r.c.OS != "darwin" || filepath.Base(program) != caBundleScript ||
		len(args) != 2 || len(env) > 0 || s.Sudo == sudoAlways || s.Chdir != nil || s.StdinPath != nil || s.StdoutPath != nil {
		return false, nil
	}
	script, err := os.ReadFile(program)
	if err != nil {
		return false, nil
	}
	sum := sha256.Sum256(script)
	excluded, known := caBundleScripts[scriptSHA256(hex.EncodeToString(sum[:]))]
	if !known {
		return false, nil
	}
	mozilla, err := os.ReadFile(args[0])
	if err != nil {
		return false, nil
	}
	b := &caBundleBuilder{r: r, excluded: excluded, seen: map[[sha256.Size]byte]bool{}, now: time.Now()}
	if err := b.build(mozilla); err != nil {
		if errors.Is(err, errCABundleUnsure) {
			return false, nil
		}
		return true, err
	}
	dest := args[1]
	if err := r.mkdirAll(filepath.Dir(dest)); err != nil {
		return true, err
	}
	if err := r.removeAny(dest); err != nil {
		return true, err
	}
	return true, r.writeFile(dest, b.out.Bytes(), fileMode)
}

type caBundleBuilder struct {
	r        *runner
	excluded []spkiSHA256
	seen     map[[sha256.Size]byte]bool
	now      time.Time
	out      bytes.Buffer
}

type pemCertificate struct {
	awkText []byte
	cert    *x509.Certificate
}

func (b *caBundleBuilder) build(mozilla []byte) error {
	for _, k := range []struct{ path, policy string }{{systemKeychain, "ssl"}, {systemRootsKeychain, "basic"}} {
		if err := b.appendKeychain(k.path, k.policy); err != nil {
			return err
		}
	}
	certs, err := parseCertificates(mozilla)
	if err != nil {
		return err
	}
	for _, c := range certs {
		if err := b.appendUniqueCertificate(c); err != nil {
			return err
		}
	}
	return nil
}

func (b *caBundleBuilder) appendKeychain(path, policy string) error {
	exported, err := b.r.commandOutput(securityPath, "find-certificate", "-a", "-p", path)
	if err != nil {
		return err
	}
	certs, err := parseCertificates([]byte(exported))
	if err != nil {
		return err
	}
	var candidates []pemCertificate
	for _, c := range certs {
		expires, err := willExpire(c.cert, b.now)
		if err != nil {
			return err
		}
		if expires {
			continue
		}
		ok, err := sslServerCA(c.cert)
		if err != nil {
			return err
		}
		if ok {
			candidates = append(candidates, c)
		}
	}
	trusted, err := b.verify(candidates, policy)
	if err != nil {
		return err
	}
	for i, c := range candidates {
		if !trusted[i] {
			continue
		}
		if err := b.appendUniqueCertificate(c); err != nil {
			return err
		}
	}
	return nil
}

func (b *caBundleBuilder) verify(certs []pemCertificate, policy string) ([]bool, error) {
	dir, err := os.MkdirTemp(b.r.tempDir(), "ca-certificates") //fsx:allow scratch files for security verify-cert
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }() //fsx:allow scratch files for security verify-cert
	trusted := make([]bool, len(certs))
	slots := make(chan struct{}, runtime.NumCPU())
	var wg sync.WaitGroup
	for i, c := range certs {
		file := filepath.Join(dir, strconv.Itoa(i)+".pem")
		if err := os.WriteFile(file, c.awkText, userRead); err != nil { //fsx:allow scratch files for security verify-cert
			wg.Wait()
			return nil, err
		}
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			res, err := b.r.sudoCommand(sudo.Command{
				Exe:       securityPath,
				Args:      []string{"verify-cert", "-l", "-L", "-c", file, "-p", policy, "-R", "offline"},
				Privilege: sudo.User, Stdout: io.Discard, Stderr: io.Discard,
			})
			trusted[i] = err == nil && !res.Failed
		})
	}
	wg.Wait()
	return trusted, nil
}

// rfc5280TimeCutover is the year from which RFC 5280 encodes times as GeneralizedTime, not UTCTime.
const rfc5280TimeCutover = 2050

// LibreSSL's x509 -checkend 0 fails a notAfter encoded against RFC 5280, such as Certum Trusted Network CA 2's.
func willExpire(c *x509.Certificate, now time.Time) (bool, error) {
	var tbs struct {
		Version   int `asn1:"optional,explicit,default:0,tag:0"`
		Serial    asn1.RawValue
		Signature asn1.RawValue
		Issuer    asn1.RawValue
		Validity  struct{ NotBefore, NotAfter asn1.RawValue }
	}
	if _, err := asn1.Unmarshal(c.RawTBSCertificate, &tbs); err != nil {
		return false, fmt.Errorf("%w: %w", errCABundleUnsure, err)
	}
	utc := tbs.Validity.NotAfter.Tag == asn1.TagUTCTime
	if utc != (c.NotAfter.Year() < rfc5280TimeCutover) {
		return true, nil
	}
	return !c.NotAfter.After(now), nil
}

func (b *caBundleBuilder) appendUniqueCertificate(c pemCertificate) error {
	fingerprint := sha256.Sum256(c.cert.Raw)
	if b.seen[fingerprint] {
		return nil
	}
	if !libreSSLReadsKey(c.cert.PublicKey) {
		return fmt.Errorf("%w: %s key", errCABundleUnsure, c.cert.PublicKeyAlgorithm)
	}
	spki := sha256.Sum256(c.cert.RawSubjectPublicKeyInfo)
	if slices.Contains(b.excluded, spkiSHA256(hex.EncodeToString(spki[:]))) {
		return nil
	}
	b.seen[fingerprint] = true
	b.out.Write(c.awkText)
	b.out.WriteByte('\n')
	return nil
}

func libreSSLReadsKey(key any) bool {
	switch key.(type) {
	case *rsa.PublicKey, *ecdsa.PublicKey:
		return true
	}
	return false
}

// The script's awk names split files 1.pem, 2.pem, ... and its glob reads them back sorted as text.
func parseCertificates(data []byte) ([]pemCertificate, error) {
	blocks := awkSplitCertificates(data)
	names := make([]string, len(blocks))
	for i := range blocks {
		names[i] = strconv.Itoa(i+1) + ".pem"
	}
	order := make([]int, len(blocks))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int { return strings.Compare(names[a], names[b]) })
	var out []pemCertificate
	for _, i := range order {
		text := blocks[i]
		cert, err := parseCertificate(text)
		if err != nil {
			return nil, err
		}
		out = append(out, pemCertificate{awkText: text, cert: cert})
	}
	return out, nil
}

func awkSplitCertificates(data []byte) [][]byte {
	var out [][]byte
	var cur []byte
	writing := false
	for line := range bytes.Lines(data) {
		line = bytes.TrimSuffix(line, []byte("\n"))
		if bytes.Contains(line, []byte(pemBegin)) {
			cur, writing = nil, true
		}
		if writing {
			cur = append(append(cur, line...), '\n')
		}
		if writing && bytes.Contains(line, []byte(pemEnd)) {
			out = append(out, cur)
			writing = false
		}
	}
	return out
}

func parseCertificate(text []byte) (*x509.Certificate, error) {
	block, rest := pem.Decode(text)
	if !bytes.HasPrefix(text, []byte(pemBegin)) || block == nil || block.Type != "CERTIFICATE" ||
		len(block.Headers) > 0 || len(bytes.TrimSpace(rest)) > 0 {
		return nil, fmt.Errorf("%w: not a plain PEM certificate", errCABundleUnsure)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errCABundleUnsure, err)
	}
	return cert, nil
}
