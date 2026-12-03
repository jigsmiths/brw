package main

import (
	"slices"
	"strings"
	"testing"
)

// Expected values come from Ruby's DidYouMean::SpellChecker on the same dictionary.
func TestSpellSuggestions(t *testing.T) {
	dict := strings.Fields("search info install reinstall update upgrade uninstall autoremove list leaves outdated deps uses link unlink pin unpin cleanup tap untap services trust untrust version tag help config shellenv --prefix --cellar --caskroom --cache --repository --taps --env --version ls rm remove uninstal instal abv up ln homepage -S dr post_install lc tc x environment --repo --config -v jq jqp jql jaq jaws awscli")
	cases := map[string][]string{
		"instll":    {"install", "instal"},
		"serch":     {"search"},
		"foo":       nil,
		"uninstal":  {"uninstall", "instal"},
		"upgade":    {"upgrade", "update"},
		"lst":       {"list", "ls"},
		"leavs":     {"leaves"},
		"oudated":   {"outdated"},
		"depz":      {"deps"},
		"unlik":     {"unlink"},
		"sevices":   {"services"},
		"tapp":      {"tap"},
		"hel":       {"help"},
		"confg":     {"config"},
		"shellenv1": {"shellenv"},
		"shelenv":   {"shellenv"},
		"vresion":   {"version"},
		"prefix":    {"--prefix"},
		"--prefx":   {"--prefix"},
		"--cellr":   {"--cellar"},
		"jqq":       {"jq", "jql", "jqp", "jaq"},
		"jqw":       {"jq", "jql", "jqp"},
		"awscl":     {"awscli"},
		"ab":        {"abv"},
		"uppgrade":  {"upgrade"},
		"inf":       {"info"},
		"rem":       nil,
		"lnk":       {"link", "ln"},
	}
	for input, want := range cases {
		if got := spellSuggestions(dict, input); !slices.Equal(got, want) {
			t.Errorf("spellSuggestions(%q) = %v, want %v", input, got, want)
		}
	}
}

// Ruby drops "@" before comparing, so versioned names are compared by their base.
func TestSpellSuggestionsIgnoreAt(t *testing.T) {
	dict := strings.Fields("bpython ipython cython jython python@3.12 python@3.13 python-lsp-server node nodenv node@24 node@22 node@20 nodebox")
	cases := map[string][]string{
		"python@2": {"ipython", "bpython", "jython", "cython"},
		"node@99":  {"node", "nodenv", "node@20", "node@22", "node@24"},
	}
	for input, want := range cases {
		if got := spellSuggestions(dict, input); !slices.Equal(got, want) {
			t.Errorf("spellSuggestions(%q) = %v, want %v", input, got, want)
		}
	}
}

func TestOrSentence(t *testing.T) {
	for want, words := range map[string][]string{
		"": nil, "a": {"a"}, "a or b": {"a", "b"}, "a, b or c": {"a", "b", "c"},
	} {
		if got := orSentence(words); got != want {
			t.Errorf("orSentence(%v) = %q, want %q", words, got, want)
		}
	}
}
