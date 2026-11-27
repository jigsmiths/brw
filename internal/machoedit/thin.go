package machoedit

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
)

const (
	headerSize32 = 28
	headerSize64 = 32

	offsetCputype     = 4
	offsetCpusubtype  = 8
	offsetFiletype    = 12
	offsetNcmds       = 16
	offsetSizeofcmds  = 20
	cpuSubtypeMask    = 0xff000000
	loadCommandHeader = 8
	alignment32       = 4
	alignment64       = 8

	magic32Big    = 0xfeedface
	magic32Little = 0xcefaedfe
	magic64Big    = 0xfeedfacf
	magic64Little = 0xcffaedfe
	fatMagic      = 0xcafebabe
	fatMagic64    = 0xcafebabf

	mhExecute = 0x2
	mhDylib   = 0x6
	mhBundle  = 0x8

	lcRequiredByDyld = 0x80000000

	lcSegment         = 0x1
	lcLoadDylib       = 0xc
	lcIDDylib         = 0xd
	lcSegment64       = 0x19
	lcRpath           = lcRequiredByDyld | 0x1c
	lcCodeSignature   = 0x1d
	lcLoadWeakDylib   = lcRequiredByDyld | 0x18
	lcReexportDylib   = lcRequiredByDyld | 0x1f
	lcLazyLoadDylib   = 0x20
	lcLoadUpwardDylib = lcRequiredByDyld | 0x23
	lcUUID            = 0x1b
	lcVersionMinMacOS = 0x24
	lcBuildVersion    = 0x32

	dylibHeader = 24
	rpathHeader = 12

	sectionZerofill            = 0x1
	sectionThreadLocalZerofill = 0x12
	sectionTypeMask            = 0xff

	segmentHeader32  = 56
	segmentHeader64  = 72
	sectionSize32    = 68
	sectionSize64    = 80
	linkeditDataSize = 16
)

var dylibLoadCommands = []uint32{lcLoadDylib, lcLoadWeakDylib, lcReexportDylib, lcLazyLoadDylib, lcLoadUpwardDylib}

type commandInfo struct {
	name string
	size int
	// strField is the offset of the lc_str offset field, 0 if the command has none.
	strField int
}

const filesetStrField = 24

var commandTable = map[uint32]commandInfo{
	0x1: {"LC_SEGMENT", 56, 0}, 0x2: {"LC_SYMTAB", 24, 0}, 0x3: {"LC_SYMSEG", 16, 0},
	0x4: {"LC_THREAD", 8, 0}, 0x5: {"LC_UNIXTHREAD", 8, 0}, 0x6: {"LC_LOADFVMLIB", 20, 8},
	0x7: {"LC_IDFVMLIB", 20, 8}, 0x8: {"LC_IDENT", 8, 0}, 0x9: {"LC_FVMFILE", 16, 8},
	0xa: {"LC_PREPAGE", 8, 0}, 0xb: {"LC_DYSYMTAB", 80, 0}, 0xc: {"LC_LOAD_DYLIB", 28, 8},
	0xd: {"LC_ID_DYLIB", 24, 8}, 0xe: {"LC_LOAD_DYLINKER", 12, 8}, 0xf: {"LC_ID_DYLINKER", 12, 8},
	0x10: {"LC_PREBOUND_DYLIB", 20, 8}, 0x11: {"LC_ROUTINES", 40, 0}, 0x12: {"LC_SUB_FRAMEWORK", 12, 8},
	0x13: {"LC_SUB_UMBRELLA", 12, 8}, 0x14: {"LC_SUB_CLIENT", 12, 8}, 0x15: {"LC_SUB_LIBRARY", 12, 8},
	0x16: {"LC_TWOLEVEL_HINTS", 16, 0}, 0x17: {"LC_PREBIND_CKSUM", 12, 0},
	lcLoadWeakDylib: {"LC_LOAD_WEAK_DYLIB", 28, 8}, 0x19: {"LC_SEGMENT_64", 72, 0},
	0x1a: {"LC_ROUTINES_64", 72, 0}, 0x1b: {"LC_UUID", 24, 0}, lcRpath: {"LC_RPATH", 12, 8},
	0x1d: {"LC_CODE_SIGNATURE", 16, 0}, 0x1e: {"LC_SEGMENT_SPLIT_INFO", 16, 0},
	lcReexportDylib: {"LC_REEXPORT_DYLIB", 24, 8}, 0x20: {"LC_LAZY_LOAD_DYLIB", 24, 8},
	0x21: {"LC_ENCRYPTION_INFO", 20, 0}, 0x22: {"LC_DYLD_INFO", 48, 0},
	lcRequiredByDyld | 0x22: {"LC_DYLD_INFO_ONLY", 48, 0}, lcLoadUpwardDylib: {"LC_LOAD_UPWARD_DYLIB", 24, 8},
	0x24: {"LC_VERSION_MIN_MACOSX", 16, 0}, 0x25: {"LC_VERSION_MIN_IPHONEOS", 16, 0},
	0x26: {"LC_FUNCTION_STARTS", 16, 0}, 0x27: {"LC_DYLD_ENVIRONMENT", 12, 8},
	lcRequiredByDyld | 0x28: {"LC_MAIN", 24, 0}, 0x29: {"LC_DATA_IN_CODE", 16, 0},
	0x2a: {"LC_SOURCE_VERSION", 16, 0}, 0x2b: {"LC_DYLIB_CODE_SIGN_DRS", 16, 0},
	0x2c: {"LC_ENCRYPTION_INFO_64", 24, 0}, 0x2d: {"LC_LINKER_OPTION", 12, 0},
	0x2e: {"LC_LINKER_OPTIMIZATION_HINT", 16, 0}, 0x2f: {"LC_VERSION_MIN_TVOS", 16, 0},
	0x30: {"LC_VERSION_MIN_WATCHOS", 16, 0}, 0x31: {"LC_NOTE", 40, 0}, 0x32: {"LC_BUILD_VERSION", 24, 0},
	lcRequiredByDyld | 0x33: {"LC_DYLD_EXPORTS_TRIE", 16, 0}, lcRequiredByDyld | 0x34: {"LC_DYLD_CHAINED_FIXUPS", 16, 0},
	lcRequiredByDyld | 0x35: {"LC_FILESET_ENTRY", 32, filesetStrField}, 0x36: {"LC_ATOM_INFO", 16, 0},
	0x37: {"LC_FUNCTION_VARIANTS", 16, 0}, 0x38: {"LC_FUNCTION_VARIANT_FIXUPS", 16, 0},
	0x39: {"LC_TARGET_TRIPLE", 12, 8}, 0x3a: {"LC_LAZY_LOAD_DYLIB_INFO", 16, 0},
}

// lcStrMinOffset is the size of the command's class, which a string offset
// may not point into; ruby-macho's DylibUseCommand is parsed as a plain
// DylibCommand first.
func lcStrMinOffset(cmd uint32, info commandInfo) int {
	if cmd == lcLoadDylib || cmd == lcLoadWeakDylib {
		return dylibHeader
	}
	return info.size
}

type cpuKey struct{ cpu, sub uint32 }

const (
	cpuTypeI386    = 0x7
	cpuTypeX86_64  = 0x01000007
	cpuTypeARM     = 0xc
	cpuTypeARM64   = 0x0100000c
	cpuTypeARM6432 = 0x0200000c
	cpuTypePPC     = 0x12
	cpuTypePPC64   = 0x01000012
)

var cpuSubtypes = func() map[cpuKey]bool {
	set := map[cpuKey]bool{}
	add := func(cpu uint32, subs ...uint32) {
		for _, s := range subs {
			set[cpuKey{cpu, s}] = true
		}
	}
	add(cpuTypeI386, 3, 4, 132, 5, 22, 54, 86, 10)
	add(cpuTypeX86_64, 3, 8)
	add(cpuTypeARM, 0, 5, 6, 7, 8, 9, 10, 11, 12, 14, 15, 16, 13)
	add(cpuTypeARM64, 0, 1, 2)
	add(cpuTypeARM6432, 1)
	add(cpuTypePPC, 0, 1, 3, 4, 5, 6, 7, 9, 10, 11, 100)
	add(cpuTypePPC64, 0, 100)
	return set
}()

var cpuTypes = []uint32{cpuTypeI386, cpuTypeX86_64, cpuTypeARM, cpuTypeARM64, cpuTypeARM6432, cpuTypePPC, cpuTypePPC64}

const filetypeCount = 0xe

type command struct {
	off, size int
	cmd       uint32
}

// thin is one Mach-O image, ruby-macho's MachOFile.
type thin struct {
	name  string
	data  []byte
	order binary.ByteOrder
	is64  bool
	cmds  []command
}

func newThin(name string, data []byte) (*thin, error) {
	t := &thin{name: name, data: data}
	return t, t.populate()
}

func (t *thin) headerSize() int {
	if t.is64 {
		return headerSize64
	}
	return headerSize32
}

func (t *thin) alignment() int {
	if t.is64 {
		return alignment64
	}
	return alignment32
}

func (t *thin) u32(off int) uint32 { return t.order.Uint32(t.data[off:]) }

func (t *thin) cputype() uint32 { return t.u32(offsetCputype) }

func (t *thin) cpusubtype() uint32 { return t.u32(offsetCpusubtype) &^ cpuSubtypeMask }

func (t *thin) filetype() uint32 { return t.u32(offsetFiletype) }

func (t *thin) ncmds() int { return int(t.u32(offsetNcmds)) }

func (t *thin) sizeofcmds() int { return int(t.u32(offsetSizeofcmds)) }

func (t *thin) isDylib() bool { return t.filetype() == mhDylib }

func (t *thin) isExecutable() bool { return t.filetype() == mhExecute }

func (t *thin) isBundle() bool { return t.filetype() == mhBundle }

func (t *thin) putU32(off int, v uint32) { t.order.PutUint32(t.data[off:], v) }

func (t *thin) populate() error {
	if len(t.data) < headerSize32 {
		return notMachO("File is too short to be a valid Mach-O")
	}
	switch magic := binary.BigEndian.Uint32(t.data); magic {
	case magic32Little:
		t.order, t.is64 = binary.LittleEndian, false
	case magic64Little:
		t.order, t.is64 = binary.LittleEndian, true
	case magic32Big:
		t.order, t.is64 = binary.BigEndian, false
	case magic64Big:
		t.order, t.is64 = binary.BigEndian, true
	case fatMagic, fatMagic64:
		return machoError("Fat binaries must be loaded with MachO::FatFile")
	default:
		return notMachO("Unrecognized Mach-O magic: 0x%02x", magic)
	}
	if len(t.data) < t.headerSize() {
		return notMachO("File is too short to be a valid Mach-O")
	}
	cpu, sub := t.cputype(), t.cpusubtype()
	if !slices.Contains(cpuTypes, cpu) {
		return machoError("Unrecognized CPU type: 0x%08x", cpu)
	}
	if !cpuSubtypes[cpuKey{cpu, sub}] {
		return machoError("Unrecognized CPU sub-type: 0x%08x (for CPU type: 0x%08x", sub, cpu)
	}
	if ft := t.filetype(); ft == 0 || ft > filetypeCount {
		return machoError("Unrecognized Mach-O filetype code: 0x%02x", ft)
	}
	return t.populateCommands()
}

func (t *thin) populateCommands() error {
	off := t.headerSize()
	end := off + t.sizeofcmds()
	if end > len(t.data) {
		return notMachO("File is too short to be a valid Mach-O")
	}
	t.cmds = t.cmds[:0]
	for range t.ncmds() {
		if off+loadCommandHeader > end {
			return notMachO("File is too short to be a valid Mach-O")
		}
		cmd, size := t.u32(off), int(t.u32(off+4))
		if size%4 != 0 || off+size > end {
			return notMachO("Invalid Mach-O load command size: %d", size)
		}
		info, ok := commandTable[cmd]
		if !ok {
			return machoError("Unrecognized Mach-O load command: 0x%02x", cmd)
		}
		if size < info.size {
			return notMachO("Invalid Mach-O load command size: %d", size)
		}
		c := command{off: off, size: size, cmd: cmd}
		if info.strField != 0 {
			if err := t.checkString(c, info); err != nil {
				return err
			}
		}
		t.cmds = append(t.cmds, c)
		off += size
	}
	return nil
}

func (t *thin) checkString(c command, info commandInfo) error {
	str := int(t.u32(c.off + info.strField))
	malformed := machoError("Load command %s at offset %d contains a malformed string", info.name, c.off)
	if str < lcStrMinOffset(c.cmd, info) || str >= c.size {
		return malformed
	}
	if bytes.IndexByte(t.data[c.off+str:c.off+c.size], 0) < 0 {
		return malformed
	}
	return nil
}

// str reads the string of a dylib, rpath or other lc_str command.
func (t *thin) str(c command) string {
	s := t.data[c.off+int(t.u32(c.off+8)) : c.off+c.size]
	return string(s[:bytes.IndexByte(s, 0)])
}

func (t *thin) commands(cmd uint32) []command {
	var out []command
	for _, c := range t.cmds {
		if c.cmd == cmd {
			out = append(out, c)
		}
	}
	return out
}

func (t *thin) dylibCommands() []command {
	var out []command
	for _, c := range t.cmds {
		if slices.Contains(dylibLoadCommands, c.cmd) {
			out = append(out, c)
		}
	}
	return out
}

func (t *thin) dylibID() (string, bool) {
	if !t.isDylib() {
		return "", false
	}
	if cs := t.commands(lcIDDylib); len(cs) > 0 {
		return t.str(cs[0]), true
	}
	return "", false
}

func (t *thin) linkedDylibs() []string {
	var names []string
	for _, c := range t.dylibCommands() {
		if name := t.str(c); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

func (t *thin) rpaths() []string {
	var paths []string
	for _, c := range t.commands(lcRpath) {
		paths = append(paths, t.str(c))
	}
	return paths
}

// segments are the LC_SEGMENT commands of the file's word size.
func (t *thin) segments() []command {
	if t.is64 {
		return t.commands(lcSegment64)
	}
	return t.commands(lcSegment)
}

type segmentInfo struct {
	c                  command
	name               string
	vmaddr, vmsize     uint64
	fileoff, filesize  uint64
	nsects, sectOffset int
}

func (t *thin) segment(c command) segmentInfo {
	s := segmentInfo{c: c}
	name := t.data[c.off+8 : c.off+24]
	if i := bytes.IndexByte(name, 0); i >= 0 {
		name = name[:i]
	}
	s.name = string(name)
	if t.is64 {
		s.vmaddr, s.vmsize = t.order.Uint64(t.data[c.off+24:]), t.order.Uint64(t.data[c.off+32:])
		s.fileoff, s.filesize = t.order.Uint64(t.data[c.off+40:]), t.order.Uint64(t.data[c.off+48:])
		s.nsects, s.sectOffset = int(t.u32(c.off+64)), segmentHeader64
	} else {
		s.vmaddr, s.vmsize = uint64(t.u32(c.off+24)), uint64(t.u32(c.off+28))
		s.fileoff, s.filesize = uint64(t.u32(c.off+32)), uint64(t.u32(c.off+36))
		s.nsects, s.sectOffset = int(t.u32(c.off+48)), segmentHeader32
	}
	return s
}

type sectionInfo struct {
	name, segname string
	size, offset  uint64
	align, flags  uint32
}

func cstring(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

func (t *thin) sections(s segmentInfo) ([]sectionInfo, error) {
	each := sectionSize32
	if t.is64 {
		each = sectionSize64
	}
	start := s.c.off + s.sectOffset
	length := s.nsects * each
	if length > len(t.data)-start || s.sectOffset+length > s.c.size {
		return nil, notMachO("Invalid Mach-O load command size: %d", s.c.size)
	}
	out := make([]sectionInfo, s.nsects)
	for i := range out {
		b := t.data[start+i*each:]
		sec := sectionInfo{name: cstring(b[:16]), segname: cstring(b[16:32])}
		if t.is64 {
			sec.size, sec.offset = t.order.Uint64(b[40:]), uint64(t.u32(start+i*each+48))
			sec.align, sec.flags = t.u32(start+i*each+52), t.u32(start+i*each+64)
		} else {
			sec.size, sec.offset = uint64(t.u32(start+i*each+36)), uint64(t.u32(start+i*each+40))
			sec.align, sec.flags = t.u32(start+i*each+44), t.u32(start+i*each+56)
		}
		out[i] = sec
	}
	return out, nil
}

// lowFileoff is where the load commands must stop: the lowest file offset of
// a section with contents, or of a segment with none.
func (t *thin) lowFileoff() (uint64, error) {
	low := uint64(len(t.data))
	for _, c := range t.segments() {
		seg := t.segment(c)
		if seg.nsects == 0 && seg.fileoff > 0 && seg.filesize > 0 && seg.fileoff < low {
			low = seg.fileoff
		}
		secs, err := t.sections(seg)
		if err != nil {
			return 0, err
		}
		for _, sec := range secs {
			typ := sec.flags & sectionTypeMask
			if sec.size == 0 || typ == sectionZerofill || typ == sectionThreadLocalZerofill {
				continue
			}
			if sec.offset < low {
				low = sec.offset
			}
		}
	}
	return low, nil
}

type commandPayload struct {
	cmd    uint32
	header int
	fixed  []byte
	str    string
}

// serialize lays a command out as ruby-macho does: cmd, cmdsize, string
// offset, the fixed fields, then the string and zeros up to the word size.
func (t *thin) serialize(p commandPayload) []byte {
	size := p.header + len(p.str) + 1
	size += (t.alignment() - size%t.alignment()) % t.alignment()
	b := make([]byte, size)
	t.order.PutUint32(b[0:], p.cmd)
	t.order.PutUint32(b[4:], uint32(size))
	t.order.PutUint32(b[8:], uint32(p.header))
	copy(b[12:], p.fixed)
	copy(b[p.header:], p.str)
	return b
}

// reuse names a library with a dylib command like c: the same kind, timestamp
// and versions. Like ruby-macho it drops the extra fields of a dylib use command.
func (t *thin) reuse(c command, name string) []byte {
	return t.serialize(commandPayload{cmd: c.cmd, header: dylibHeader, fixed: t.data[c.off+12 : c.off+24], str: name})
}

func (t *thin) insertCommand(offset int, raw []byte) error {
	end := offset + len(raw)
	low, err := t.lowFileoff()
	if err != nil {
		return err
	}
	if offset < t.headerSize() || uint64(end) > low {
		return newError(ErrModify, "Insertion at offset %d is not valid", offset)
	}
	sizeofcmds := t.sizeofcmds() + len(raw)
	if uint64(t.headerSize()+sizeofcmds) > low {
		return headerPad(t.name)
	}
	t.putU32(offsetNcmds, uint32(t.ncmds()+1))
	t.putU32(offsetSizeofcmds, uint32(sizeofcmds))
	t.data = slices.Insert(t.data, offset, raw...)
	start := t.headerSize() + sizeofcmds
	t.data = slices.Delete(t.data, start, start+len(raw))
	return t.populateCommands()
}

func (t *thin) deleteCommand(c command) error {
	t.data = slices.Delete(t.data, c.off, c.off+c.size)
	sizeofcmds := t.sizeofcmds()
	t.putU32(offsetNcmds, uint32(t.ncmds()-1))
	t.putU32(offsetSizeofcmds, uint32(sizeofcmds-c.size))
	t.data = slices.Insert(t.data, t.headerSize()+sizeofcmds-c.size, make([]byte, c.size)...)
	return t.populateCommands()
}

func (t *thin) replaceCommand(old command, raw []byte) error {
	low, err := t.lowFileoff()
	if err != nil {
		return err
	}
	if uint64(t.headerSize()+t.sizeofcmds()+len(raw)-old.size) > low {
		return headerPad(t.name)
	}
	offset := old.off
	if err := t.deleteCommand(old); err != nil {
		return err
	}
	return t.insertCommand(offset, raw)
}

func (t *thin) changeID(id string) error {
	if !t.isDylib() {
		return nil
	}
	cs := t.commands(lcIDDylib)
	if len(cs) == 0 {
		return notFound("Dylib is missing a dylib ID")
	}
	return t.replaceCommand(cs[0], t.reuse(cs[0], id))
}

func (t *thin) changeInstallName(old, name string) error {
	for _, c := range t.dylibCommands() {
		if t.str(c) == old {
			return t.replaceCommand(c, t.reuse(c, name))
		}
	}
	return notFound("No such dylib name: %s", old)
}

func (t *thin) rpathCommand(path string) []byte {
	return t.serialize(commandPayload{cmd: lcRpath, header: rpathHeader, str: path})
}

func (t *thin) changeRpath(old, path string, o Options) error {
	var first *command
	for _, c := range t.commands(lcRpath) {
		if t.str(c) == old {
			first = &c
			break
		}
	}
	if first == nil {
		return notFound("No such runtime path: %s", old)
	}
	offset := first.off
	if err := t.deleteRpath(old, o); err != nil {
		return err
	}
	return t.insertCommand(offset, t.rpathCommand(path))
}

func (t *thin) addRpath(path string) error {
	if slices.Contains(t.rpaths(), path) {
		return exists("%s already exists", path)
	}
	return t.insertCommand(t.headerSize()+t.sizeofcmds(), t.rpathCommand(path))
}

func (t *thin) deleteRpath(path string, o Options) error {
	if o.Uniq && o.Last {
		return errors.New("Cannot set both :uniq and :last to true") //nolint:staticcheck // ruby-macho's ArgumentError message
	}
	var matches []command
	for _, c := range t.commands(lcRpath) {
		if t.str(c) == path {
			matches = append(matches, c)
		}
	}
	switch {
	case len(matches) == 0:
		return notFound("No such runtime path: %s", path)
	case o.Uniq:
	case o.Last:
		matches = matches[len(matches)-1:]
	default:
		matches = matches[:1]
	}
	for _, c := range slices.Backward(matches) {
		if err := t.deleteCommand(c); err != nil {
			return err
		}
	}
	return nil
}
