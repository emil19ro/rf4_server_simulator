package gameserver

import (
	"testing"

	"rf4server/internal/config"
)

// 本仓：game.language=en 时聊天走英文；gateway.region 显式指定俄/英时以 region 为准。
func TestChatLanguageFollowsGameLanguage(t *testing.T) {
	for _, tc := range []struct{ region, lang, want string }{
		{"", "", "zh"},
		{"CN", "", "zh"},
		{"", config.LanguageEN, "en"},
		{"CN", config.LanguageEN, "en"},
		{"RU", config.LanguageEN, "ru"},
		{"EN", config.LanguageZH, "en"},
	} {
		s := &Server{}
		s.cfg.Region, s.cfg.Language = tc.region, tc.lang
		if got := s.chatLanguage(); got != tc.want {
			t.Fatalf("region=%q language=%q: chatLanguage=%q, want %q", tc.region, tc.lang, got, tc.want)
		}
	}
}
