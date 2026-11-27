// Package machoedit edits Mach-O files as ruby-macho does for brew: thin and
// universal files, both byte orders, both word sizes, in place, within the
// space the linker left after the load commands.
package machoedit

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
)

const (
	fatHeaderSize = 8
	fatArchSize32 = 20
	fatArchSize64 = 32
	// maxFatArchs is where ruby-macho decides a fat file is a Java class file.
	maxFatArchs = 30
	// fatOffsetLimit32 is the largest offset a fat_arch can hold.
	fatOffsetLimit32 = 0xffffffff
)

// Options are the keyword options of ruby-macho's edits.
type Options struct {
	// Strict makes a slice that cannot take the change fail the edit of a
	// universal file; otherwise only a change no slice can take fails.
	Strict bool
	// Uniq changes or deletes every copy of a runtime path.
	Uniq bool
	// Last picks the last copy of a runtime path to delete, not the first.
	Last bool
}

type fatArch struct {
	cputype, cpusubtype uint32
	offset, size        uint64
	align               uint32
}

// File is a thin or universal Mach-O file, ruby-macho's MachOFile or FatFile.
type File struct {
	name   string
	raw    []byte
	fat    bool
	fat64  bool
	archs  []fatArch
	slices []*thin
}

// Parse reads a Mach-O file. name is the path the file came from, which
// ruby-macho puts in its errors and uses to name the code signature.
func Parse(name string, data []byte) (*File, error) {
	if len(data) < 4 {
		return nil, notMachO("File is too short to be a valid Mach-O")
	}
	magic := binary.BigEndian.Uint32(data)
	f := &File{name: name, raw: data}
	switch magic {
	case fatMagic, fatMagic64:
		f.fat, f.fat64 = true, magic == fatMagic64
		return f, f.populateFat()
	case magic32Little, magic64Little, magic32Big, magic64Big:
		t, err := newThin(name, data)
		if err != nil {
			return nil, err
		}
		f.slices = []*thin{t}
		return f, nil
	}
	return nil, notMachO("Unrecognized Mach-O magic: 0x%02x", magic)
}

func (f *File) populateFat() error {
	if len(f.raw) < fatHeaderSize {
		return notMachO("File is too short to be a valid Mach-O")
	}
	n := int(binary.BigEndian.Uint32(f.raw[4:]))
	if n > maxFatArchs {
		return notMachO("File is a Java class file")
	}
	if n == 0 {
		return notMachO("Fat file has zero internal architectures")
	}
	each := fatArchSize32
	if f.fat64 {
		each = fatArchSize64
	}
	if fatHeaderSize+n*each > len(f.raw) {
		return notMachO("File is too short to be a valid Mach-O")
	}
	f.archs, f.slices = nil, nil
	be := binary.BigEndian
	for i := range n {
		b := f.raw[fatHeaderSize+i*each:]
		a := fatArch{cputype: be.Uint32(b), cpusubtype: be.Uint32(b[4:]) &^ cpuSubtypeMask}
		if f.fat64 {
			a.offset, a.size, a.align = be.Uint64(b[8:]), be.Uint64(b[16:]), be.Uint32(b[24:])
		} else {
			a.offset, a.size, a.align = uint64(be.Uint32(b[8:])), uint64(be.Uint32(b[12:])), be.Uint32(b[16:])
		}
		f.archs = append(f.archs, a)
		if a.offset > uint64(len(f.raw)) {
			return notMachO("File is too short to be a valid Mach-O")
		}
		end := min(a.offset+a.size, uint64(len(f.raw)))
		t, err := newThin("", bytes.Clone(f.raw[a.offset:end]))
		if err != nil {
			return err
		}
		f.slices = append(f.slices, t)
		if t.cputype() != a.cputype || t.cpusubtype() != a.cpusubtype {
			return notMachO("Mismatch between cputypes >> 0x%08x and 0x%08x\nand/or cpusubtypes >> 0x%08x and 0x%08x",
				a.cputype, t.cputype(), a.cpusubtype, t.cpusubtype())
		}
	}
	return nil
}

// Bytes returns the whole file with the edits made so far.
func (f *File) Bytes() []byte {
	if !f.fat {
		return f.slices[0].data
	}
	return f.raw
}

func (f *File) canonical() *thin { return f.slices[0] }

// IsDylib reports whether any image is a dynamic library.
func (f *File) IsDylib() bool { return slices.ContainsFunc(f.slices, (*thin).isDylib) }

// IsExecutable reports whether any image is an executable.
func (f *File) IsExecutable() bool { return slices.ContainsFunc(f.slices, (*thin).isExecutable) }

// IsBundle reports whether any image is a bundle.
func (f *File) IsBundle() bool { return slices.ContainsFunc(f.slices, (*thin).isBundle) }

// DylibID is the install name of the first image of a dynamic library.
func (f *File) DylibID() (string, bool) { return f.canonical().dylibID() }

// Dylibs lists the libraries linked, once each.
func (f *File) Dylibs() []string {
	var names []string
	for _, t := range f.slices {
		for _, n := range t.linkedDylibs() {
			if !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}
	return names
}

// Rpaths lists the runtime search paths, once each.
func (f *File) Rpaths() []string {
	var paths []string
	for _, t := range f.slices {
		for _, p := range t.rpaths() {
			if !slices.Contains(paths, p) {
				paths = append(paths, p)
			}
		}
	}
	return paths
}

// each runs an edit on every image like ruby-macho's each_macho.
func (f *File) each(o Options, edit func(*thin) error) error {
	if !f.fat {
		return edit(f.slices[0])
	}
	var errs []error
	for i, t := range f.slices {
		err := edit(t)
		var rec recoverable
		if !errors.As(err, &rec) {
			if err != nil {
				return err
			}
			continue
		}
		err = rec.withSlice(i)
		if o.Strict {
			return err
		}
		errs = append(errs, err)
	}
	if len(errs) == len(f.slices) {
		return errs[0]
	}
	return nil
}

func (f *File) sync() {
	if !f.fat {
		return
	}
	for i, t := range f.slices {
		copy(f.raw[f.archs[i].offset:], t.data)
	}
}

func (f *File) edit(o Options, edit func(*thin) error) error {
	if err := f.each(o, edit); err != nil {
		return err
	}
	f.sync()
	return nil
}

// ChangeID sets the install name of a dynamic library. A file that is not one
// is left as it is, as in ruby-macho.
func (f *File) ChangeID(id string, o Options) error {
	if slices.ContainsFunc(f.slices, func(t *thin) bool { return !t.isDylib() }) {
		return nil
	}
	return f.edit(o, func(t *thin) error { return t.changeID(id) })
}

// ChangeInstallName replaces the first load command that names old.
func (f *File) ChangeInstallName(old, name string, o Options) error {
	return f.edit(o, func(t *thin) error { return t.changeInstallName(old, name) })
}

// ChangeRpath replaces a runtime path, at the place of its first copy.
func (f *File) ChangeRpath(old, path string, o Options) error {
	return f.edit(o, func(t *thin) error { return t.changeRpath(old, path, o) })
}

// AddRpath appends a runtime path.
func (f *File) AddRpath(path string, o Options) error {
	return f.edit(o, func(t *thin) error { return t.addRpath(path) })
}

// DeleteRpath removes a runtime path.
func (f *File) DeleteRpath(path string, o Options) error {
	return f.edit(o, func(t *thin) error { return t.deleteRpath(path, o) })
}
