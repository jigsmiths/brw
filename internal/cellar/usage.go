package cellar

import (
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// Usage counts the files and bytes of a keg by brew's rules: apparent sizes,
// hard links once, directories and directory symlinks add size but are not
// files, .DS_Store is not a file.
func (k Keg) Usage() (files int, size int64, err error) {
	return usageOf(k.Path)
}

func (p Prefix) Stats() (kegs, files int, size int64, err error) {
	root, err := filepath.EvalSymlinks(p.cellarDir())
	if err != nil {
		return 0, 0, 0, err
	}
	if kegs, err = countRacks(root); err != nil {
		return 0, 0, 0, err
	}
	files, size, err = usageOf(root)
	return kegs, files, size, err
}

// countRacks skips symlinks, dot entries and racks with no version, as brew's Formula.racks does.
func countRacks(cellar string) (int, error) {
	entries, err := os.ReadDir(cellar)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		versions, err := os.ReadDir(filepath.Join(cellar, e.Name()))
		if err != nil {
			return 0, err
		}
		if slices.ContainsFunc(versions, func(v fs.DirEntry) bool {
			fi, err := os.Stat(filepath.Join(cellar, e.Name(), v.Name()))
			return err == nil && fi.IsDir()
		}) {
			count++
		}
	}
	return count, nil
}

func usageOf(root string) (files int, size int64, err error) {
	seen := map[[2]any]bool{} // device and inode; field types differ by platform
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if fi.IsDir() {
			size += fi.Size()
			return nil
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			if target, err := os.Stat(path); err == nil && target.IsDir() {
				size += fi.Size()
				return nil
			}
		}
		if filepath.Base(path) != ".DS_Store" {
			files++
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			id := [2]any{st.Dev, st.Ino}
			if seen[id] {
				return nil
			}
			seen[id] = true
		}
		size += fi.Size()
		return nil
	})
	return files, size, err
}

func (k Keg) Abv() (string, error) {
	files, size, err := k.Usage()
	if err != nil {
		return "", err
	}
	return FormatAbv(files, size), nil
}

func FormatAbv(files int, size int64) string {
	var b strings.Builder
	if files > 1 {
		b.WriteString(withCommas(files) + " files, ")
	}
	b.WriteString(readableSize(size))
	return b.String()
}

func ReadableSize(bytes int64) string { return readableSize(bytes) }

func withCommas(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// readableSize uses units of 1000 and drops a trailing ".0".
func readableSize(bytes int64) string {
	size, unit := float64(bytes), "B"
	for _, next := range []string{"KB", "MB", "GB"} {
		if math.Round(size*10)/10 < 1000 {
			break
		}
		size /= 1000
		unit = next
	}
	size = math.Round(size*10) / 10
	if size == math.Trunc(size) {
		return strconv.FormatInt(int64(size), 10) + unit
	}
	return strconv.FormatFloat(size, 'f', 1, 64) + unit
}
