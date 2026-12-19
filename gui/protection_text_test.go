package main

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestVerifiedProtectionText(t *testing.T) {
	for _, tc := range []struct {
		countries []string
		want      string
	}{
		{nil, "Без VPN интернета нет · правила проверены ✓"},
		{[]string{"ru"}, "Без VPN открываются только российские сайты · правила проверены ✓"},
		{[]string{"ru", "by"}, "Без VPN открываются только сайты России и Беларуси · правила проверены ✓"},
		{[]string{"ru", "by", "kz"}, "Без VPN открываются только сайты России, Беларуси и Казахстана · правила проверены ✓"},
	} {
		if got := verifiedProtectionText(tc.countries); got != tc.want {
			t.Errorf("%v: got %q, want %q", tc.countries, got, tc.want)
		}
	}
}

func TestWrapSubtitleKeepsAllWords(t *testing.T) {
	text := verifiedProtectionText([]string{"ru", "by", "kz"})
	wrapped := wrapSubtitle(text, func(line string) bool { return utf8.RuneCountInString(line) <= 35 })
	if !strings.Contains(wrapped, "\n") || strings.ReplaceAll(wrapped, "\n", " ") != text {
		t.Fatalf("incorrect wrapping: %q", wrapped)
	}
}
