package admin

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTrimLogUTF8(t *testing.T) {
	const limit = 160
	ascii := strings.Repeat("a", limit)
	for _, tc := range []struct {
		name, input, want string
	}{
		{"无需截断", "鱼🐟", "鱼🐟"},
		{"恰好160字节", ascii[:157] + "鱼", ascii[:157] + "鱼"},
		{"ASCII超长", ascii + "b", ascii + "…"},
		{"保留完整汉字", ascii[:157] + "鱼竿", ascii[:157] + "鱼…"},
		{"汉字跨界", ascii[:158] + "鱼", ascii[:158] + "…"},
		{"emoji跨界", ascii[:157] + "🐟", ascii[:157] + "…"},
		{"超长中文", strings.Repeat("鱼", 4096), strings.Repeat("鱼", 53) + "…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := trimLog(tc.input, limit)
			if !utf8.ValidString(got) {
				t.Fatalf("截断结果含无效 UTF-8: %q", got)
			}
			if got != tc.want {
				t.Fatalf("截断结果为 %q，期望 %q", got, tc.want)
			}
		})
	}
}
