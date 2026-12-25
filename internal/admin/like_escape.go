package admin

import "strings"

// likePattern 把后台搜索词包成 LIKE 模式：% 和 _ 按字面匹配。
// 使用它的 SQL 必须带 ESCAPE '\'，否则前导反斜杠没有转义含义。
func likePattern(q string) string {
	var b strings.Builder
	b.Grow(len(q) + 3)
	b.WriteByte('%')
	for i := 0; i < len(q); i++ {
		if c := q[i]; c == '\\' || c == '%' || c == '_' {
			b.WriteByte('\\')
		}
		b.WriteByte(q[i])
	}
	b.WriteByte('%')
	return b.String()
}
