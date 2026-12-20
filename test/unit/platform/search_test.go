package platform_test

import (
	"testing"

	"fim/pkg/search"
)

func TestSearchParseIndexRouting(t *testing.T) {
	cases := []struct {
		name     string
		keyword  string
		fullText bool
		pattern  string
		prefix   string
	}{
		{"two han runes", "报告", true, "%报告%", "报告%"},
		{"english word", "vacation", true, "%vacation%", "vacation%"},
		{"single han rune uses prefix", "季", false, "%季%", "季%"},
		{"symbol only uses prefix", "%", false, "%\\%%", "\\%%"},
		{"escapes wildcards in fulltext", "a_b%c", true, "%a\\_b\\%c%", "a\\_b\\%c%"},
		{"escapes backslash", `a\b`, false, `%a\\b%`, `a\\b%`},
		{"punctuation separated single runes use prefix", "a.1", false, "%a.1%", "a.1%"},
		{"hyphen separated single runes use prefix", "a-b", false, "%a-b%", "a-b%"},
		{"punctuation with one alnum uses prefix", "a.", false, "%a.%", "a.%"},
		{"hyphen with a word uses fulltext", "e-mail", true, "%e-mail%", "e-mail%"},
		{"underscore bridges token run", "a_1", true, "%a\\_1%", "a\\_1%"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := search.Parse(tc.keyword)
			if got.Keyword != tc.keyword || got.FullText != tc.fullText || got.Pattern != tc.pattern || got.Prefix != tc.prefix {
				t.Fatalf("Parse(%q)=%+v", tc.keyword, got)
			}
		})
	}
}
