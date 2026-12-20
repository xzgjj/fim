// Package search 统一后台子串搜索的关键词归一化与索引路由规则。
//
// MySQL 的 ngram 全文索引按 NGramTokenSize（默认 2）切分词元，因此关键词
// 含至少一段连续 2 个及以上字母/数字/下划线时走 MATCH ... AGAINST 全文索引
// 并按原关键词 LIKE 过滤（消除误召回并保持“包含”语义）；否则无法产出可命中
// 的 ngram 词元（如单汉字或 "a-b"/"a.1" 这类标点分隔的单字符），退化为前缀
// LIKE，由 B-tree 索引承接，避免全表扫描。
package search

import (
	"strings"
	"unicode"
)

// NGramTokenSize mirrors MySQL's default ngram_token_size.
const NGramTokenSize = 2

// Term is the normalized keyword and the SQL match mode chosen for it.
type Term struct {
	Keyword  string
	Pattern  string // escaped %keyword% for exact substring post-filter
	Prefix   string // escaped keyword% for indexed prefix match
	FullText bool
}

// Parse normalizes keyword into the parameters consumed by model queries.
func Parse(keyword string) Term {
	return Term{
		Keyword:  keyword,
		Pattern:  "%" + EscapeLike(keyword) + "%",
		Prefix:   EscapeLike(keyword) + "%",
		FullText: hasSearchableRun(keyword),
	}
}

// EscapeLike escapes LIKE wildcards so user input cannot expand the match set.
func EscapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// hasSearchableRun reports whether s contains a contiguous run of at least
// NGramTokenSize token characters. MySQL's ngram tokenizer splits on
// punctuation such as '-' or '.', so counting scattered single characters
// would route keywords like "a-b" to MATCH and silently return zero hits.
// Underscore is kept inside tokens by MySQL ngram and therefore bridges a run.
func hasSearchableRun(s string) bool {
	run := 0
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			run++
			if run >= NGramTokenSize {
				return true
			}
			continue
		}
		run = 0
	}
	return false
}
