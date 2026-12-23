package gameserver

import (
	"fmt"
	"strings"
)

// 实机窄私信栏中，跨多屏的方案即使滚动看过也可能一直未读。
// 这是给折行和页码留余量的显示预算，不是协议长度限制。
const (
	fishMailColumns = 32 // 约 16 个全宽字
	fishMailRows    = 14
)

// fishMailFit 返回最多可显示 rows 行的 UTF-8 前缀字节数和实际行数。
func fishMailFit(text string, rows int) (int, int) {
	line, col := 1, 0
	for i, r := range text {
		width := 1
		if r > 127 {
			width = 2
		}
		if r == '\n' || col+width > fishMailColumns {
			if line == rows {
				return i, line
			}
			line++
			col = 0
		}
		if r != '\n' {
			col += width
		}
	}
	return len(text), line
}

func fishQueryMailPages(reply string) []string {
	if n, _ := fishMailFit(reply, fishMailRows); n == len(reply) {
		return []string{reply}
	}
	var pages []string
	var page []string
	used := 0
	flush := func() {
		if len(page) > 0 {
			pages = append(pages, strings.Join(page, "\n"))
			page, used = nil, 0
		}
	}
	lines := strings.Split(reply, "\n")
	for i := 0; i < len(lines); {
		// 钓法标题跟随首个方案，缩进的区域、距离和海图坐标跟随各自的饵。
		start := i
		i++
		if i < len(lines) && (strings.HasPrefix(lines[start], "【") || strings.HasPrefix(lines[start], "[")) {
			i++
		}
		for i < len(lines) && strings.HasPrefix(lines[i], "   ") {
			i++
		}
		block := strings.Join(lines[start:i], "\n")
		n, rows := fishMailFit(block, fishMailRows)
		if used+rows > fishMailRows {
			flush()
		}
		// 超长帮助段落或本地化名称自身超过一页时也不能截掉正文。
		for n < len(block) {
			pages = append(pages, block[:n])
			block = strings.TrimPrefix(block[n:], "\n")
			n, rows = fishMailFit(block, fishMailRows)
		}
		page = append(page, block)
		used += rows
	}
	flush()
	for i := range pages {
		pages[i] = fmt.Sprintf("[%d/%d] %s", i+1, len(pages), pages[i])
	}
	return pages
}
