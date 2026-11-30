package poststep

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The expected lists are what Pathname.glob returns in the Ruby that brew ships, for this tree.
func TestGlobMatchesRuby(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"a/x.txt", "a/y.rb", "a/.hidden", "a/sub/z.txt", "a/sub/.z", "a/.dot/f", "b.txt", "f1.txt", "f2.txt", "fx", "a/sub/deep/q.txt"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.Dir(p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, p), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("a", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing", filepath.Join(root, "dangling")); err != nil {
		t.Fatal(err)
	}
	cases := map[string][]string{
		"a/*":                {"a/sub", "a/x.txt", "a/y.rb"},
		"a/.*":               {"a/.", "a/.dot", "a/.hidden"},
		"*":                  {"a", "b.txt", "dangling", "f1.txt", "f2.txt", "fx", "link"},
		"a/**/*.txt":         {"a/sub/deep/q.txt", "a/sub/z.txt", "a/x.txt"},
		"a/**":               {"a/sub", "a/x.txt", "a/y.rb"},
		"**/*.txt":           {"a/sub/deep/q.txt", "a/sub/z.txt", "a/x.txt", "b.txt", "f1.txt", "f2.txt"},
		"a/{x,y}.*":          {"a/x.txt", "a/y.rb"},
		"{a,b}*":             {"a", "b.txt"},
		"{nothere,b.txt}":    {"b.txt"},
		"{b.txt,nothere}":    {"b.txt"},
		"f[12].txt":          {"f1.txt", "f2.txt"},
		"f[!1].txt":          {"f2.txt"},
		"f?.txt":             {"f1.txt", "f2.txt"},
		"a/s*/":              {"a/sub/"},
		"a/*/":               {"a/sub/"},
		"link/*":             {"link/sub", "link/x.txt", "link/y.rb"},
		"dang*":              {"dangling"},
		"a/**/":              {"a/", "a/sub/", "a/sub/deep/"},
		"a/x.t[x]t":          {"a/x.txt"},
		"f\\*":               {},
		"{a/x.txt,a/y.rb}":   {"a/x.txt", "a/y.rb"},
		"a/{sub,.dot}/*":     {"a/.dot/f", "a/sub/deep", "a/sub/z.txt"},
		"a/*{.txt,.rb}":      {"a/x.txt", "a/y.rb"},
		"a/sub/**/*":         {"a/sub/deep", "a/sub/deep/q.txt", "a/sub/z.txt"},
		"**/.z":              {"a/sub/.z"},
		"a/{,sub/}*.txt":     {"a/sub/z.txt", "a/x.txt"},
		"a/s?b/**/q.*":       {"a/sub/deep/q.txt"},
		"a/[a-z]*/z.txt":     {"a/sub/z.txt"},
		"a/{sub/deep,sub}/*": {"a/sub/deep/q.txt", "a/sub/deep", "a/sub/z.txt"},
	}
	for pattern, want := range cases {
		got := globPattern(root + "/" + pattern)
		for i, p := range got {
			got[i] = strings.TrimPrefix(p, root+"/")
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s = %q, want %q", pattern, got, want)
		}
	}
}
