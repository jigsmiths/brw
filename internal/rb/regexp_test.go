package rb

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInreplaceBlocksUseRubyRegexps(t *testing.T) {
	conf := "Name=old\nname=OLD\nroot=/usr/local\nroot2=/usr/local\n"
	for _, tt := range []struct {
		name, body, want, err string
	}{
		{"lookbehind", `s.gsub! /(?<=^root=)\/usr\/local/, "/opt"`, "Name=old\nname=OLD\nroot=/opt\nroot2=/usr/local\n", ""},
		{"backreference in the replacement", `s.gsub!(/^(name)=(\w+)$/i, '\2=\1')`, "old=Name\nOLD=name\nroot=/usr/local\nroot2=/usr/local\n", ""},
		{"flags keep their meaning", `s.sub! /name=old/i, "x"`, "x\nname=OLD\nroot=/usr/local\nroot2=/usr/local\n", ""},
		{"string patterns expand replacement escapes", `s.sub! "Name", '[\0]'`, "[Name]=old\nname=OLD\nroot=/usr/local\nroot2=/usr/local\n", ""},
		{"audit shows the regexp flags", `s.gsub! /(?<=zzz)nowhere/mi, "x"`, "", `expected replacement of /(?<=zzz)nowhere/mi with "x"`},
		{"ruby regexp errors surface", `s.gsub! /(?<=a*)b/, "x"`, "", "invalid pattern in look-behind"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, keg, _, err := installInto(t, toolHead+"    inreplace \"conf\" do |s|\n      "+tt.body+"\n    end\n    prefix.install \"conf\"\n  end\nend\n",
				map[string]string{"conf": conf})
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("error = %v, want %q", err, tt.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			b, _ := os.ReadFile(filepath.Join(keg, "conf"))
			if string(b) != tt.want {
				t.Errorf("conf = %q\nwant   %q", b, tt.want)
			}
		})
	}
}

func TestStringSubAndGsubFollowRuby(t *testing.T) {
	src := toolHead + `    (prefix/"out").write [
      "abc".gsub(/b*/, "-"),
      "ab ab".gsub(/(?<=a)b/, "X"),
      "key: v".sub(/(?<k>\w+): (?<v>\w+)/, '\k<v>=\k<k>'),
      "a.c a.c".gsub("a.c", '<\0>'),
      "aAa".gsub(/a/i, "x"),
      "a, b;c,".split(/[,;]\s*/).join("+"),
      "a1b".split(/(\d)/).join("+"),
    ].join("|")
  end
end
`
	_, keg, _, err := installInto(t, src, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(keg, "out"))
	if want := "-a--c-|aX aX|v=key|<a.c> <a.c>|xxx|a+b+c|a+1+b"; string(b) != want {
		t.Errorf("out = %q, want %q", b, want)
	}
}

func TestInreplaceStepCarriesTheRegexpOptions(t *testing.T) {
	asBrewHost(t, "brewuser")
	src := "class Tool < Formula\n  url \"https://example.com/tool-1.0.tar.gz\"\n  post_install_steps do\n" +
		"    inreplace \"conf\", /(?<=a)b/ix, \"c\", base: :bin\n    inreplace \"conf\", /plain/, \"c\", base: :bin\n  end\nend\n"
	f, err := LoadFormula([]byte(src), "tool", "arm64_golden_gate")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	var h struct {
		Steps []map[string]any `json:"post_install_steps"`
	}
	if err := json.Unmarshal(b, &h); err != nil {
		t.Fatal(err)
	}
	if len(h.Steps) != 2 {
		t.Fatalf("steps = %v", h.Steps)
	}
	if got := h.Steps[0]["regexp_options"]; got != float64(3) {
		t.Errorf("regexp_options = %v, want 3 for /ix", got)
	}
	if _, ok := h.Steps[1]["regexp_options"]; ok {
		t.Errorf("a plain regexp carries no options: %v", h.Steps[1])
	}
}
