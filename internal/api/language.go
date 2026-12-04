package api

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var (
	languagePart = regexp.MustCompile(`^[a-z]{2,3}`)
	scriptPart   = regexp.MustCompile(`^[A-Z][a-z]{3}`)
	regionPart   = regexp.MustCompile(`^(?:[A-Z]{2}|\d{3})`)
)

type locale struct{ language, script, region string }

func parseLocale(s string) (locale, bool) {
	var l locale
	rest := s
	scan := func(re *regexp.Regexp) string {
		m := re.FindString(rest)
		rest = rest[len(m):]
		return m
	}
	separated := func() bool {
		sep := strings.HasPrefix(rest, "-")
		if sep {
			rest = rest[1:]
		}
		return (!sep || rest != "") && (sep || rest == "")
	}
	if l.language = scan(languagePart); l.language != "" && !separated() {
		return l, false
	}
	if l.script = scan(scriptPart); l.script != "" && !separated() {
		return l, false
	}
	l.region = scan(regionPart)
	return l, rest == "" && l != locale{}
}

func (l locale) includes(other locale) bool {
	return (other.language == "" || other.language == l.language) &&
		(other.script == "" || other.script == l.script) &&
		(other.region == "" || other.region == l.region)
}

func (l locale) detect(groups [][]string) []string {
	matches := func(match func(other locale) bool) []string {
		for _, g := range groups {
			if slices.ContainsFunc(g, func(s string) bool { o, ok := parseLocale(s); return ok && match(o) }) {
				return g
			}
		}
		return nil
	}
	if g := matches(func(o locale) bool { return o == l }); g != nil {
		return g
	}
	return matches(l.includes)
}

type languageVariation struct {
	Languages []string `json:"languages"`
	Default   bool     `json:"default"`
}

func (c Cask) ForLanguages(languages []string) (Cask, error) {
	if len(c.LanguageVariations) == 0 {
		return c, nil
	}
	variations := make([]languageVariation, len(c.LanguageVariations))
	groups := make([][]string, len(variations))
	for i, raw := range c.LanguageVariations {
		if err := json.Unmarshal(raw, &variations[i]); err != nil {
			return c, fmt.Errorf("%s language variation: %w", c.Token, err)
		}
		groups[i] = variations[i].Languages
	}
	chosen := slices.IndexFunc(variations, func(v languageVariation) bool { return v.Default })
	for _, language := range languages {
		l, ok := parseLocale(language)
		if !ok {
			continue
		}
		if group := l.detect(groups); group != nil {
			chosen = slices.IndexFunc(groups, func(g []string) bool { return slices.Equal(g, group) })
			break
		}
	}
	if chosen < 0 {
		return c, nil
	}
	c, err := c.override(c.LanguageVariations[chosen])
	if err != nil {
		return c, fmt.Errorf("%s language variation: %w", c.Token, err)
	}
	return c, nil
}
