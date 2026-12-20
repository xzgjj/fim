// Package search 统一后台子串搜索的关键词归一化与索引路由规则。
//
// MySQL 的 ngram 全文索引按 NGramTokenSize（默认 2）切分词元，因此关键词
// 含至少两个字母或数字时走 MATCH ... AGAINST 全文索引并按原关键词 LIKE
// 过滤（消除误召回并保持“包含”语义）；更短或以符号为主的关键词无法产出
// ngram 词元，退化为前缀 LIKE，由 B-tree 索引承接，避免全表扫描。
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
		FullText: searchableRunes(keyword) >= NGramTokenSize,
	}
}

// EscapeLike escapes LIKE wildcards so user input cannot expand the match set.
func EscapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func searchableRunes(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			n++
		}
	}
	return n
}
