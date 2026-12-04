package api

import (
	"encoding/json"
	"testing"
)

const languageVariations = `[
 {"languages":["en"],"default":true,"value":"en-US"},
 {"languages":["ja"],"default":false,"value":"ja-JP","url":"https://example.com/ja.dmg","version":"2.0","sha256":"aa"},
 {"languages":["zh","CN"],"default":false,"value":"zh-CN","url":"https://example.com/zh-cn.dmg"},
 {"languages":["zh","TW"],"default":false,"value":"zh-TW","url":"https://example.com/zh-tw.dmg"}
]`

func TestForLanguagesPicksTheFirstMatchingLanguage(t *testing.T) {
	var variations []json.RawMessage
	if err := json.Unmarshal([]byte(languageVariations), &variations); err != nil {
		t.Fatal(err)
	}
	base := Cask{Token: "app", URL: "https://example.com/en.dmg", Version: "1.0", SHA256: "bb", LanguageVariations: variations}
	tests := []struct {
		languages []string
		url       string
		version   string
	}{
		{[]string{"ja"}, "https://example.com/ja.dmg", "2.0"},
		{[]string{"fr", "ja"}, "https://example.com/ja.dmg", "2.0"},
		{[]string{"ja-JP"}, "https://example.com/ja.dmg", "2.0"},
		{[]string{"en"}, "https://example.com/en.dmg", "1.0"},
		{[]string{"zh-CN"}, "https://example.com/zh-cn.dmg", "1.0"},
		{[]string{"zh-Hans-CN"}, "https://example.com/zh-cn.dmg", "1.0"},
		{[]string{"fr"}, "https://example.com/en.dmg", "1.0"},
		{nil, "https://example.com/en.dmg", "1.0"},
		{[]string{"not a locale", "ja"}, "https://example.com/ja.dmg", "2.0"},
	}
	for _, tt := range tests {
		got, err := base.ForLanguages(tt.languages)
		if err != nil {
			t.Fatal(err)
		}
		if got.URL != tt.url || got.Version != tt.version {
			t.Errorf("%v: url %s version %s, want %s %s", tt.languages, got.URL, got.Version, tt.url, tt.version)
		}
	}
}

func TestForLanguagesLeavesACaskWithoutVariationsAlone(t *testing.T) {
	base := Cask{Token: "app", URL: "https://example.com/en.dmg"}
	got, err := base.ForLanguages([]string{"ja"})
	if err != nil || got.URL != base.URL {
		t.Errorf("got %+v, %v", got, err)
	}
}
