package machoedit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const runPath = "/work/libfoo.dylib"

type expectedCase struct {
	Name    string `json:"name"`
	Fixture string `json:"fixture"`
	Mutate  []struct {
		At       int    `json:"at"`
		Hex      string `json:"hex"`
		Truncate int    `json:"truncate"`
		Append   string `json:"append"`
	} `json:"mutate"`
	Ops []struct {
		Op     string `json:"op"`
		Value  string `json:"value"`
		Old    string `json:"old"`
		New    string `json:"new"`
		Path   string `json:"path"`
		Strict bool   `json:"strict"`
		Uniq   bool   `json:"uniq"`
		Last   bool   `json:"last"`
	} `json:"ops"`
	Result struct {
		OK       bool     `json:"ok"`
		SHA256   string   `json:"sha256"`
		Size     int      `json:"size"`
		DylibID  *string  `json:"dylib_id"`
		Dylibs   []string `json:"dylibs"`
		Rpaths   []string `json:"rpaths"`
		Class    string   `json:"class"`
		Message  string   `json:"message"`
		NumSlice []struct {
			Ncmds      int `json:"ncmds"`
			Sizeofcmds int `json:"sizeofcmds"`
		} `json:"slices"`
	} `json:"result"`
}

var errorKinds = map[string]error{
	"MachO::HeaderPadError":          ErrHeaderPad,
	"MachO::OffsetInsertionError":    ErrModify,
	"MachO::DylibUnknownError":       ErrNotFound,
	"MachO::DylibIdMissingError":     ErrNotFound,
	"MachO::RpathUnknownError":       ErrNotFound,
	"MachO::RpathExistsError":        ErrExists,
	"MachO::CodeSigningError":        ErrCodeSigning,
	"MachO::TruncatedFileError":      ErrNotMachO,
	"MachO::MagicError":              ErrNotMachO,
	"MachO::JavaClassFileError":      ErrNotMachO,
	"MachO::ZeroArchitectureError":   ErrNotMachO,
	"MachO::CPUTypeMismatchError":    ErrNotMachO,
	"MachO::LoadCommandSizeError":    ErrNotMachO,
	"MachO::CPUTypeError":            ErrMachO,
	"MachO::CPUSubtypeError":         ErrMachO,
	"MachO::FiletypeError":           ErrMachO,
	"MachO::LoadCommandError":        ErrMachO,
	"MachO::LCStrMalformedError":     ErrMachO,
	"MachO::FatBinaryError":          ErrMachO,
	"ArgumentError":                  nil,
	"MachO::FatArchOffsetOverflowEr": ErrMachO,
}

func loadExpected(t *testing.T) []expectedCase {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []expectedCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

func patched(t *testing.T, c expectedCase) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", c.Fixture+".macho"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range c.Mutate {
		switch {
		case m.Truncate != 0:
			data = data[:m.Truncate]
		case m.Append != "":
			b, _ := hex.DecodeString(m.Append)
			data = append(data, b...)
		default:
			b, _ := hex.DecodeString(m.Hex)
			copy(data[m.At:], b)
		}
	}
	return data
}

// run is the case's steps on one open file: what ruby-macho does with it.
func run(c expectedCase, data []byte) (*File, error) {
	f, err := Parse(runPath, data)
	if err != nil {
		return nil, err
	}
	for _, op := range c.Ops {
		o := Options{Strict: op.Strict, Uniq: op.Uniq, Last: op.Last}
		switch op.Op {
		case "id":
			err = f.ChangeID(op.Value, o)
		case "install_name":
			err = f.ChangeInstallName(op.Old, op.New, o)
		case "change_rpath":
			err = f.ChangeRpath(op.Old, op.New, o)
		case "add_rpath":
			err = f.AddRpath(op.Path, o)
		case "delete_rpath":
			err = f.DeleteRpath(op.Path, o)
		case "codesign":
			err = f.Codesign()
		}
		if err != nil {
			return nil, err
		}
	}
	return f, nil
}

func TestMatchesRubyMacho(t *testing.T) {
	cases := loadExpected(t)
	if len(cases) < 400 {
		t.Fatalf("only %d recorded cases", len(cases))
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			f, err := run(c, patched(t, c))
			if !c.Result.OK {
				want := strings.ReplaceAll(c.Result.Message, "{path}", runPath)
				if err == nil {
					t.Fatalf("succeeded, ruby-macho fails with %s: %s", c.Result.Class, want)
				}
				if err.Error() != want {
					t.Fatalf("error = %q\nwant      %q", err, want)
				}
				if kind := errorKinds[c.Result.Class]; kind != nil && !errors.Is(err, kind) {
					t.Fatalf("%q is not a %v", err, kind)
				}
				return
			}
			if err != nil {
				t.Fatalf("failed with %q, ruby-macho succeeds", err)
			}
			out := f.Bytes()
			sum := sha256.Sum256(out)
			if got := hex.EncodeToString(sum[:]); got != c.Result.SHA256 || len(out) != c.Result.Size {
				t.Fatalf("output differs from ruby-macho: sha256 %s size %d, want %s size %d", got, len(out), c.Result.SHA256, c.Result.Size)
			}
			id, ok := f.DylibID()
			switch {
			case c.Result.DylibID == nil && ok, c.Result.DylibID != nil && (!ok || id != *c.Result.DylibID):
				t.Fatalf("dylib id = %q, %v", id, ok)
			}
			if got := f.Dylibs(); !slices.Equal(got, nonNil(c.Result.Dylibs)) {
				t.Fatalf("dylibs = %q, want %q", got, c.Result.Dylibs)
			}
			if got := f.Rpaths(); !slices.Equal(got, nonNil(c.Result.Rpaths)) {
				t.Fatalf("rpaths = %q, want %q", got, c.Result.Rpaths)
			}
			for i, s := range f.slices {
				if want := c.Result.NumSlice[i]; s.ncmds() != want.Ncmds || s.sizeofcmds() != want.Sizeofcmds {
					t.Fatalf("slice %d has %d commands of %d bytes, want %d of %d", i, s.ncmds(), s.sizeofcmds(), want.Ncmds, want.Sizeofcmds)
				}
			}
		})
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
