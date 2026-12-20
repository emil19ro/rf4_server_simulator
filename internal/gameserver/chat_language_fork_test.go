package gameserver

import (
	"testing"

	"rf4server/internal/config"
)

// 合并后的 Game.Language（gateway.language > game.language > region 推断）显式给出时优先；
// 为空时按 region 推断（RU→ru，EN/US→en，PT/BR→pt，其余中文）。
func TestChatLanguageFollowsGameLanguage(t *testing.T) {
	for _, tc := range []struct{ region, lang, want string }{
		{"", "", "zh"},
		{"CN", "", "zh"},
		{"", config.LanguageEN, "en"},
		{"CN", config.LanguageEN, "en"},
		{"RU", config.LanguageEN, "en"},
		{"EN", config.LanguageZH, "zh"},
		{"RU", "", "ru"},
		{"BR", "", "pt"},
		{"EN", config.LanguagePT, "pt"},
	} {
		s := &Server{}
		s.cfg.Region, s.cfg.Language = tc.region, tc.lang
		if got := s.chatLanguage(); got != tc.want {
			t.Fatalf("region=%q language=%q: chatLanguage=%q, want %q", tc.region, tc.lang, got, tc.want)
		}
	}
}
