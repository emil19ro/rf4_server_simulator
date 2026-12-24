package logging

import (
	"log/slog"
	"testing"
)

func TestNewLogFormat(t *testing.T) {
	for _, tc := range []struct {
		format   string
		wantJSON bool
	}{
		{"json", true},
		{"JsOn", true},
		{" JSON ", true},
		{"\tjson\r\n", true},
		{"text", false},
		{"unknown", false},
		{"", false},
	} {
		logger := New(" WARN ", tc.format)
		_, isJSON := logger.Handler().(*slog.JSONHandler)
		_, isText := logger.Handler().(*slog.TextHandler)
		if isJSON != tc.wantJSON || isText == tc.wantJSON {
			t.Errorf("format=%q handler=%T, wantJSON=%t", tc.format, logger.Handler(), tc.wantJSON)
		}
		if logger.Enabled(t.Context(), slog.LevelInfo) || !logger.Enabled(t.Context(), slog.LevelWarn) {
			t.Errorf("format=%q 未保留 warn 日志级别", tc.format)
		}
	}
}
