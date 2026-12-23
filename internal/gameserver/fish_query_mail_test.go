package gameserver

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFishQueryMailPages(t *testing.T) {
	short := "鲤鲫\n当前地图、当前条件没有可行方案，可指定其他地图。"
	if got := fishQueryMailPages(short); len(got) != 1 || got[0] != short {
		t.Fatalf("short reply changed: %q", got)
	}
	for _, families := range [][]string{{"手杆", "底钓"}, {"路亚", "手杆", "底钓"}} {
		var blocks []string
		reply := "克马羚诺也湖 · 常见拟鲤"
		for _, family := range families {
			reply += "\n【" + family + "】"
			for i := 1; i <= 3; i++ {
				block := fmt.Sprintf("%d. 诱人的樱桃 可溶 16 · %s · 理论 64.31条/小时\n   区域 80:88～88:96（上限不含）\n   距你约 149 米（地图差 X +29.6 / Z +3.8，直线）", i, family)
				blocks = append(blocks, block)
				reply += "\n" + block
			}
		}
		reply += "\n理论速率不计搏鱼、收鱼时间。"
		pages := fishQueryMailPages(reply)
		if len(pages) < 2 {
			t.Fatal("multi-screen reply was not split")
		}
		var body []string
		for i, p := range pages {
			text, ok := strings.CutPrefix(p, fmt.Sprintf("[%d/%d] ", i+1, len(pages)))
			if !ok || strings.TrimSpace(text) == "" || strings.HasSuffix(text, "】") {
				t.Fatalf("bad page: %q", p)
			}
			if n, _ := fishMailFit(p, fishMailRows+1); n != len(p) {
				t.Fatalf("page exceeds display budget: %q", p)
			}
			body = append(body, text)
		}
		if strings.Join(body, "\n") != reply {
			t.Fatal("pagination changed the result")
		}
		for _, block := range blocks {
			if !strings.Contains(strings.Join(body, "\f"), block) {
				t.Fatalf("bait separated from its location: %s", block)
			}
		}
	}
}

func TestFishQueryMailLongLine(t *testing.T) {
	text := strings.Repeat("长饵名🐟 Ação ", 100)
	var joined strings.Builder
	for _, p := range fishQueryMailPages(text) {
		_, body, ok := strings.Cut(p, "] ")
		if !ok || !utf8.ValidString(body) || body == "" {
			t.Fatalf("bad UTF-8 page: %q", p)
		}
		joined.WriteString(body)
	}
	if joined.String() != text {
		t.Fatal("long line was truncated")
	}
}
