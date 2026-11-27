package machoedit

import (
	"bytes"
	"crypto/sha1" //nolint:gosec // the code directory of an old deployment target is hashed with SHA-1
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"maps"
	"math/bits"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	csMagicRequirements  = 0xfade0c01
	csMagicCodeDirectory = 0xfade0c02
	csMagicBlobWrapper   = 0xfade0b01
	csMagicEmbedded      = 0xfade0cc0

	slotCodeDirectory = 0
	slotInfo          = 1
	slotRequirements  = 2
	slotEntitlements  = 5
	slotDEREntitle    = 7
	slotAlternateCD   = 0x1000
	slotSignature     = 0x10000

	hashSHA1   = 1
	hashSHA256 = 2

	csAdhoc        = 0x2
	csRuntime      = 0x10000
	csLinkerSigned = 0x20000

	csSupportsScatter    = 0x20100
	csSupportsTeam       = 0x20200
	csSupportsCodeLimit  = 0x20300
	csSupportsExecSeg    = 0x20400
	csSupportsRuntime    = 0x20500
	csSupportsLinkage    = 0x20600
	execSegMainBinary    = 0x1
	signaturePageSize    = 4096
	signaturePageShift   = 12
	signatureAlign       = 16
	blobHeader           = 8
	superBlobHeader      = 12
	blobIndexSize        = 8
	codeDirFixed         = 88
	codeDirFixedRuntime  = 96
	maxTrailingZeros     = 15
	platformMacOS        = 1
	macOSNoSHA1          = 0x000a0b04
	maxUint32            = 0xffffffff
	maxSectionAlign      = 15
	linkeditName         = "__LINKEDIT"
	textName             = "__TEXT"
	infoPlistName        = "__info_plist"
	linkeditFilesize32   = 36
	linkeditVmsize32     = 28
	linkeditFilesize64   = 48
	linkeditVmsize64     = 32
	versionMinVersion    = 8
	buildVersionPlatform = 8
	buildVersionMinos    = 12
	uuidOffset           = 8
	uuidSize             = 16
)

var bundleIdentifier = regexp.MustCompile(`<key>\s*CFBundleIdentifier\s*</key>\s*<string>\s*([^<]+?)\s*</string>`)

type blobIndex struct{ typ, offset uint32 }

type codeDirectory struct {
	hashType, flags, runtime uint32
	execSegFlags             uint64
}

type parsedBlob struct {
	magic uint32
	raw   []byte
	cd    *codeDirectory
}

type superBlob struct {
	indices []blobIndex
	blobs   []parsedBlob
}

func parseBlob(data []byte) (parsedBlob, error) {
	if len(data) < blobHeader {
		return parsedBlob{}, signingError("code-signing blob is truncated")
	}
	be := binary.BigEndian
	magic, length := be.Uint32(data), be.Uint32(data[4:])
	if length < blobHeader || int(length) > len(data) {
		return parsedBlob{}, signingError("invalid code-signing blob length: %d", length)
	}
	b := parsedBlob{magic: magic, raw: data[:length]}
	switch magic {
	case csMagicCodeDirectory:
		cd, err := parseCodeDirectory(b.raw)
		b.cd = cd
		return b, err
	case csMagicEmbedded:
		_, err := parseSuperBlob(b.raw)
		return b, err
	}
	return b, nil
}

func parseSuperBlob(data []byte) (*superBlob, error) {
	be := binary.BigEndian
	if len(data) < blobHeader {
		return nil, signingError("code-signing blob is truncated")
	}
	length := be.Uint32(data[4:])
	if length < blobHeader || int(length) > len(data) {
		return nil, signingError("invalid code-signing blob length: %d", length)
	}
	data = data[:length]
	if magic := be.Uint32(data); magic != csMagicEmbedded {
		return nil, signingError("invalid embedded-signature magic: 0x%x", magic)
	}
	if length < superBlobHeader {
		return nil, signingError("code-signing SuperBlob is truncated")
	}
	count := int(be.Uint32(data[8:]))
	if superBlobHeader+count*blobIndexSize > int(length) {
		return nil, signingError("code-signing SuperBlob index is truncated")
	}
	sb := &superBlob{}
	for i := range count {
		at := superBlobHeader + i*blobIndexSize
		sb.indices = append(sb.indices, blobIndex{be.Uint32(data[at:]), be.Uint32(data[at+4:])})
	}
	for _, e := range sb.indices {
		if int(e.offset) < superBlobHeader+count*blobIndexSize || int(e.offset)+blobHeader > int(length) {
			return nil, signingError("code-signing blob offset is invalid: %d", e.offset)
		}
		b, err := parseBlob(data[e.offset:])
		if err != nil {
			return nil, err
		}
		sb.blobs = append(sb.blobs, b)
	}
	return sb, nil
}

func (s *superBlob) blob(typ uint32) []byte {
	for i, e := range s.indices {
		if e.typ == typ {
			return s.blobs[i].raw
		}
	}
	return nil
}

func parseCodeDirectory(data []byte) (*codeDirectory, error) {
	be := binary.BigEndian
	length := uint32(len(data))
	if be.Uint32(data) != csMagicCodeDirectory {
		return nil, signingError("invalid CodeDirectory magic: 0x%x", be.Uint32(data))
	}
	truncated := signingError("CodeDirectory is truncated")
	if length < 44 {
		return nil, truncated
	}
	version, flags := be.Uint32(data[8:]), be.Uint32(data[12:])
	hashOffset, identOffset := be.Uint32(data[16:]), be.Uint32(data[20:])
	nSpecial, nCode := be.Uint32(data[24:]), be.Uint32(data[28:])
	hashSize, hashType := uint32(data[36]), uint32(data[37])
	cd := &codeDirectory{hashType: hashType, flags: flags}
	fixed := uint32(44)
	for _, step := range []struct {
		version, size uint32
		minLength     uint32
	}{
		{csSupportsScatter, 48, 48}, {csSupportsTeam, 52, 52}, {csSupportsCodeLimit, 64, 64},
		{csSupportsExecSeg, 88, 88}, {csSupportsRuntime, 96, 96}, {csSupportsLinkage, 108, 108},
	} {
		if version < step.version {
			break
		}
		if length < step.minLength {
			return nil, truncated
		}
		fixed = step.size
	}
	if version >= csSupportsExecSeg {
		cd.execSegFlags = be.Uint64(data[80:])
	}
	if version >= csSupportsRuntime {
		cd.runtime = be.Uint32(data[88:])
	}
	if identOffset < fixed || identOffset >= length {
		return nil, signingError("CodeDirectory identifier offset is invalid")
	}
	terminator := bytes.IndexByte(data[identOffset:], 0)
	if terminator < 0 {
		return nil, signingError("CodeDirectory identifier is unterminated")
	}
	terminator += int(identOffset)
	if hashSize == 0 || hashOffset < fixed || int64(hashOffset)-int64(nSpecial)*int64(hashSize) < int64(terminator)+1 ||
		int64(hashOffset)+int64(nCode)*int64(hashSize) > int64(length) {
		return nil, signingError("CodeDirectory hash range is invalid")
	}
	return cd, nil
}

type signMetadata struct {
	components   map[uint32][]byte
	execSegFlags uint64
	flags        uint32
	runtime      uint32
}

func defaultMetadata() signMetadata {
	return signMetadata{components: map[uint32][]byte{}, flags: csAdhoc}
}

func (t *thin) linkeditData(c command) (dataoff, datasize uint32) {
	return t.u32(c.off + 8), t.u32(c.off + 12)
}

func (t *thin) metadata(sig *command) (signMetadata, error) {
	if sig == nil {
		return defaultMetadata(), nil
	}
	dataoff, datasize := t.linkeditData(*sig)
	if datasize == 0 {
		return defaultMetadata(), nil
	}
	if int(dataoff) > len(t.data) {
		return signMetadata{}, signingError("code-signing blob is truncated")
	}
	end := min(int(dataoff)+int(datasize), len(t.data))
	sb, err := parseSuperBlob(t.data[dataoff:end])
	if err != nil {
		return signMetadata{}, err
	}
	var cd *codeDirectory
	for _, b := range sb.blobs {
		if b.cd != nil && (cd == nil || cd.hashType != hashSHA256 && b.cd.hashType == hashSHA256) {
			cd = b.cd
		}
	}
	if cd == nil || cd.flags&csLinkerSigned != 0 {
		return defaultMetadata(), nil
	}
	m := signMetadata{components: map[uint32][]byte{}, execSegFlags: cd.execSegFlags,
		flags: cd.flags&^csLinkerSigned | csAdhoc, runtime: cd.runtime}
	for _, slot := range []uint32{slotRequirements, slotEntitlements, slotDEREntitle} {
		if raw := sb.blob(slot); raw != nil {
			m.components[slot] = raw
		}
	}
	return m, nil
}

func round(value, to uint64) uint64 {
	to--
	return (value + to) &^ to
}

func padding(size, to uint64) uint64 { return round(size, to) - size }

func (t *thin) infoPlist() ([]byte, error) {
	for _, c := range t.segments() {
		secs, err := t.sections(t.segment(c))
		if err != nil {
			return nil, err
		}
		for _, s := range secs {
			if s.segname != textName || s.name != infoPlistName {
				continue
			}
			if s.offset > uint64(len(t.data)) {
				return nil, nil
			}
			return t.data[s.offset:min(s.offset+s.size, uint64(len(t.data)))], nil
		}
	}
	return nil, nil
}

func (t *thin) identifier(filename string) (string, error) {
	plist, err := t.infoPlist()
	if err != nil {
		return "", err
	}
	if m := bundleIdentifier.FindSubmatch(plist); m != nil {
		return string(m[1]), nil
	}
	base := filepath.Base(filename)
	if i := strings.LastIndexByte(base, '.'); i > 0 {
		base = strings.TrimSuffix(base, base[i:])
	}
	if strings.Contains(base, ".") {
		return base, nil
	}
	var identity string
	if uuids := t.commands(lcUUID); len(uuids) > 0 {
		identity = fmt.Sprintf("%x%x", "UUID", t.data[uuids[0].off+uuidOffset:uuids[0].off+uuidOffset+uuidSize])
	} else {
		h := sha1.New() //nolint:gosec // ruby-macho names unsigned files this way
		h.Write(t.data[:headerSize32])
		h.Write(t.data[t.headerSize():min(t.headerSize()+t.sizeofcmds(), len(t.data))])
		identity = fmt.Sprintf("%x", h.Sum(nil))
	}
	return base + "-" + identity, nil
}

func (t *thin) hashTypes() []uint32 {
	var version uint32
	var have bool
	if cs := t.commands(lcVersionMinMacOS); len(cs) > 0 {
		version, have = t.u32(cs[0].off+versionMinVersion), true
	}
	if cs := t.commands(lcBuildVersion); len(cs) > 0 && !have && t.u32(cs[0].off+buildVersionPlatform) == platformMacOS {
		version, have = t.u32(cs[0].off+buildVersionMinos), true
	}
	if have && version < macOSNoSHA1 {
		return []uint32{hashSHA1, hashSHA256}
	}
	return []uint32{hashSHA256}
}

func newHash(typ uint32) (func() hash.Hash, int) {
	if typ == hashSHA1 {
		return sha1.New, sha1.Size //nolint:gosec // see above
	}
	return sha256.New, sha256.Size
}

type directorySpec struct {
	identifier   string
	hashType     uint32
	flags        uint32
	special      map[uint32][]byte
	execSegBase  uint64
	execSegLimit uint64
	execSegFlags uint64
	runtime      uint32
	hashes       bool
}

func buildCodeDirectory(source []byte, s directorySpec) []byte {
	be := binary.BigEndian
	newH, hashSize := newHash(s.hashType)
	version, fixed := uint32(csSupportsExecSeg), codeDirFixed
	if s.runtime != 0 {
		version, fixed = csSupportsRuntime, codeDirFixedRuntime
	}
	ident := append([]byte(strings.ReplaceAll(s.identifier, "\x00", "")), 0)
	var nSpecial uint32
	for k := range s.special {
		nSpecial = max(nSpecial, k)
	}
	nCode := (len(source) + signaturePageSize - 1) / signaturePageSize
	hashOffset := fixed + len(ident) + int(nSpecial)*hashSize
	length := hashOffset + nCode*hashSize
	var limit64 uint64
	if len(source) > maxUint32 {
		limit64 = uint64(len(source))
	}
	out := make([]byte, 0, length)
	for _, v := range []uint32{csMagicCodeDirectory, uint32(length), version, s.flags, uint32(hashOffset),
		uint32(fixed), nSpecial, uint32(nCode), uint32(min(len(source), maxUint32))} {
		out = be.AppendUint32(out, v)
	}
	out = append(out, byte(hashSize), byte(s.hashType), 0, signaturePageShift)
	out = append(out, make([]byte, 16)...)
	for _, v := range []uint64{limit64, s.execSegBase, s.execSegLimit, s.execSegFlags} {
		out = be.AppendUint64(out, v)
	}
	if s.runtime != 0 {
		out = be.AppendUint32(out, s.runtime)
		out = be.AppendUint32(out, 0)
	}
	out = append(out, ident...)
	if !s.hashes {
		return append(out, make([]byte, (int(nSpecial)+nCode)*hashSize)...)
	}
	for slot := nSpecial; slot >= 1; slot-- {
		if data, ok := s.special[slot]; ok {
			h := newH()
			h.Write(data)
			out = h.Sum(out)
		} else {
			out = append(out, make([]byte, hashSize)...)
		}
	}
	for off := 0; off < len(source); off += signaturePageSize {
		h := newH()
		h.Write(source[off:min(off+signaturePageSize, len(source))])
		out = h.Sum(out)
	}
	return out
}

func buildSuperBlob(entries map[uint32][]byte) []byte {
	types := make([]uint32, 0, len(entries))
	for k := range entries {
		types = append(types, k)
	}
	slices.Sort(types)
	be := binary.BigEndian
	offset := superBlobHeader + len(types)*blobIndexSize
	var index, payload []byte
	for _, k := range types {
		index = be.AppendUint32(index, k)
		index = be.AppendUint32(index, uint32(offset))
		payload = append(payload, entries[k]...)
		offset += len(entries[k])
	}
	out := be.AppendUint32(nil, csMagicEmbedded)
	out = be.AppendUint32(out, uint32(offset))
	out = be.AppendUint32(out, uint32(len(types)))
	return append(append(out, index...), payload...)
}

func (t *thin) signatureEntries(m signMetadata, identifier string, hashes bool) (map[uint32][]byte, error) {
	be := binary.BigEndian
	components := map[uint32][]byte{}
	maps.Copy(components, m.components)
	if _, ok := components[slotRequirements]; !ok {
		components[slotRequirements] = be.AppendUint32(be.AppendUint32(be.AppendUint32(nil, csMagicRequirements), 12), 0)
	}
	special := map[uint32][]byte{}
	maps.Copy(special, components)
	plist, err := t.infoPlist()
	if err != nil {
		return nil, err
	}
	if plist != nil {
		special[slotInfo] = plist
	}
	var textBase, textSize uint64
	for _, c := range t.segments() {
		if seg := t.segment(c); seg.name == textName {
			textBase, textSize = seg.fileoff, seg.filesize
			break
		}
	}
	execSegFlags := m.execSegFlags
	if t.isExecutable() {
		execSegFlags |= execSegMainBinary
	} else {
		execSegFlags &^= execSegMainBinary
	}
	entries := map[uint32][]byte{}
	for i, typ := range t.hashTypes() {
		slot := uint32(slotCodeDirectory)
		if i > 0 {
			slot = slotAlternateCD + uint32(i) - 1
		}
		entries[slot] = buildCodeDirectory(t.data, directorySpec{identifier: identifier, hashType: typ, flags: m.flags,
			special: special, execSegBase: textBase, execSegLimit: textSize, execSegFlags: execSegFlags,
			runtime: m.runtime, hashes: hashes})
	}
	maps.Copy(entries, components)
	entries[slotSignature] = be.AppendUint32(be.AppendUint32(nil, csMagicBlobWrapper), blobHeader)
	return entries, nil
}

func (t *thin) segmentAlignment() uint64 {
	switch t.cputype() {
	case cpuTypeI386, cpuTypeX86_64, cpuTypePPC, cpuTypePPC64:
		return 12
	case cpuTypeARM, cpuTypeARM64:
		return 14
	}
	current := uint64(maxSectionAlign)
	for _, c := range t.segments() {
		seg := t.segment(c)
		var align uint64
		if t.filetype() == mhObject {
			align = 3
			if !t.is64 {
				align = 2
			}
			secs, _ := t.sections(seg)
			for _, s := range secs {
				align = max(align, uint64(s.align))
			}
		} else {
			align = guessAlign(seg.vmaddr)
		}
		current = min(current, align)
	}
	return current
}

func guessAlign(vmaddr uint64) uint64 {
	if vmaddr == 0 {
		return maxSectionAlign
	}
	return min(max(uint64(bits.TrailingZeros64(vmaddr)), 2), maxSectionAlign)
}

const mhObject = 0x1

func (t *thin) removeSignature(sig command) error {
	dataoff, datasize := t.linkeditData(sig)
	end := uint64(dataoff) + uint64(datasize)
	if uint64(dataoff) > uint64(len(t.data)) || end > uint64(len(t.data)) ||
		len(t.data)-int(end) > maxTrailingZeros || slices.ContainsFunc(t.data[end:], func(b byte) bool { return b != 0 }) {
		return signingError("LC_CODE_SIGNATURE does not point to the end of the Mach-O")
	}
	t.data = t.data[:dataoff]
	return t.populateCommands()
}

func (t *thin) addSignatureCommand() error {
	raw := make([]byte, linkeditDataSize)
	t.order.PutUint32(raw, lcCodeSignature)
	t.order.PutUint32(raw[4:], linkeditDataSize)
	if err := t.insertCommand(t.headerSize()+t.sizeofcmds(), raw); err != nil {
		if e, ok := errors.AsType[*Error](err); ok {
			return signingError("%s", e.msg)
		}
		return err
	}
	return nil
}

func (t *thin) putWord(off int, v uint64, size int) {
	if size == 8 {
		t.order.PutUint64(t.data[off:], v)
		return
	}
	t.order.PutUint32(t.data[off:], uint32(v))
}

func (t *thin) sign(identifier string) error {
	sigs := t.commands(lcCodeSignature)
	if len(sigs) > 1 {
		return signingError("Mach-O contains multiple LC_CODE_SIGNATURE commands")
	}
	var sig *command
	if len(sigs) == 1 {
		sig = &sigs[0]
	}
	m, err := t.metadata(sig)
	if err != nil {
		return err
	}
	if sig != nil {
		if _, size := t.linkeditData(*sig); size > 0 {
			if err := t.removeSignature(*sig); err != nil {
				return err
			}
		}
	} else if err := t.addSignatureCommand(); err != nil {
		return err
	}
	cmd := t.commands(lcCodeSignature)[0]
	var linkedit []segmentInfo
	for _, c := range t.segments() {
		if seg := t.segment(c); seg.name == linkeditName {
			linkedit = append(linkedit, seg)
		}
	}
	if len(linkedit) != 1 {
		return signingError("Mach-O must contain exactly one __LINKEDIT segment")
	}
	t.data = append(t.data, make([]byte, padding(uint64(len(t.data)), signatureAlign))...)
	dataoff := len(t.data)
	if dataoff > maxUint32 {
		return signingError("code signature offset exceeds LC_CODE_SIGNATURE")
	}
	entries, err := t.signatureEntries(m, identifier, false)
	if err != nil {
		return err
	}
	datasize := int(round(uint64(len(buildSuperBlob(entries))), signatureAlign))
	t.putU32(cmd.off+8, uint32(dataoff))
	t.putU32(cmd.off+12, uint32(datasize))
	if err := t.updateLinkedit(linkedit[0], uint64(dataoff+datasize)); err != nil {
		return err
	}
	if entries, err = t.signatureEntries(m, identifier, true); err != nil {
		return err
	}
	signature := buildSuperBlob(entries)
	t.data = append(t.data, signature...)
	t.data = append(t.data, make([]byte, datasize-len(signature))...)
	return t.populateCommands()
}

func (t *thin) updateLinkedit(seg segmentInfo, finalSize uint64) error {
	if finalSize < seg.fileoff {
		return signingError("__LINKEDIT extends past the end of the Mach-O")
	}
	filesize := finalSize - seg.fileoff
	if !t.is64 && filesize > maxUint32 {
		return signingError("__LINKEDIT exceeds its 32-bit filesize")
	}
	sizeAt, vmAt, word := linkeditFilesize32, linkeditVmsize32, 4
	if t.is64 {
		sizeAt, vmAt, word = linkeditFilesize64, linkeditVmsize64, 8
	}
	t.putWord(seg.c.off+sizeAt, filesize, word)
	if filesize > seg.vmsize {
		t.putWord(seg.c.off+vmAt, round(filesize, 1<<t.segmentAlignment()), word)
	}
	return nil
}

// Codesign replaces the signature with an ad-hoc one, as MachO.codesign! of
// ruby-macho does and brew calls on Apple Silicon.
func (f *File) Codesign() error {
	if err := f.codesign(); err != nil {
		if e, ok := errors.AsType[*Error](err); ok {
			return signingError("%s: signing failed: %s", f.name, e.msg)
		}
		return err
	}
	return nil
}

func (f *File) codesign() error {
	identifier, err := f.canonical().identifier(f.name)
	if err != nil {
		return err
	}
	for _, t := range f.slices {
		if err := t.sign(identifier); err != nil {
			return err
		}
	}
	if !f.fat {
		return nil
	}
	return f.rebuildFat()
}

func (f *File) rebuildFat() error {
	each := fatArchSize32
	if f.fat64 {
		each = fatArchSize64
	}
	headerLen := fatHeaderSize + len(f.archs)*each
	header := bytes.Clone(f.raw[:headerLen])
	var body []byte
	offset := uint64(headerLen)
	be := binary.BigEndian
	for i, a := range f.archs {
		at := round(offset, 1<<a.align)
		body = append(body, make([]byte, at-offset)...)
		body = append(body, f.slices[i].data...)
		size := uint64(len(f.slices[i].data))
		if f.fat64 {
			be.PutUint64(header[fatHeaderSize+i*each+8:], at)
			be.PutUint64(header[fatHeaderSize+i*each+16:], size)
		} else {
			if at > fatOffsetLimit32 {
				return machoError("Offset %d exceeds the 32-bit width of a fat_arch offset. Consider merging with `fat64: true`", at)
			}
			be.PutUint32(header[fatHeaderSize+i*each+8:], uint32(at))
			be.PutUint32(header[fatHeaderSize+i*each+12:], uint32(size))
		}
		offset = at + size
	}
	f.raw = append(header, body...)
	return f.populateFat()
}
