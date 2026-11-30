package panelui

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// 9500 控制面板的语言口径：?lang= > cookie lang > Accept-Language > 默认 zh。
func TestLangFromRequestPrecedence(t *testing.T) {
	cases := []struct {
		name          string
		target        string
		cookie        string
		accept        string
		wantLang      string
		wantFromQuery bool
	}{
		{"query en 覆盖 cookie zh", "/?lang=en", "zh", "", "en", true},
		{"query zh 覆盖 cookie en", "/?lang=zh", "en", "", "zh", true},
		{"query ru 覆盖 cookie en", "/?lang=ru", "en", "", "ru", true},
		{"非法 query 落到 cookie", "/?lang=de", "en", "", "en", false},
		{"无 query 用 cookie", "/", "en", "", "en", false},
		{"cookie ru 生效", "/", "ru", "", "ru", false},
		{"非法 cookie 被忽略", "/", "de", "", "zh", false},
		{"cookie 与 Accept-Language 同时存在时 cookie 优先", "/", "zh", "en-US,en;q=0.9", "zh", false},
		{"Accept-Language 取 en", "/", "", "en-US,en;q=0.9,zh-CN;q=0.8", "en", false},
		{"Accept-Language 取 zh", "/", "", "zh-CN,zh;q=0.9,en;q=0.8", "zh", false},
		{"Accept-Language 取 ru", "/", "", "ru-RU,ru;q=0.9,en;q=0.8", "ru", false},
		{"Accept-Language 跳过不认识的再取 ru", "/", "", "uk-UA,ru;q=0.6", "ru", false},
		{"query fr 覆盖 cookie en", "/?lang=fr", "en", "", "fr", true},
		{"cookie fr 生效", "/", "fr", "", "fr", false},
		{"Accept-Language 取 fr", "/", "", "fr-FR,fr;q=0.9,en;q=0.8", "fr", false},
		{"无法识别时默认 zh", "/", "", "es-ES,de;q=0.8", "zh", false},
		{"什么都没带默认 zh", "/", "", "", "zh", false},
		{"带空段的 Accept-Language", "/", "", ",,en-GB;q=0.5", "en", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, c.target, nil)
			if c.cookie != "" {
				r.AddCookie(&http.Cookie{Name: "lang", Value: c.cookie})
			}
			if c.accept != "" {
				r.Header.Set("Accept-Language", c.accept)
			}
			lang, fromQuery := LangFromRequest(r)
			if lang != c.wantLang || fromQuery != c.wantFromQuery {
				t.Fatalf("lang=%q fromQuery=%v，期望 %q %v", lang, fromQuery, c.wantLang, c.wantFromQuery)
			}
		})
	}
}

// 一年 31536000 秒：cookie 参数与 8080 侧同值。
func TestCookieMaxAge(t *testing.T) {
	if CookieMaxAge != 31536000 {
		t.Fatalf("CookieMaxAge=%d，期望 31536000", CookieMaxAge)
	}
}

// 语言表是加语言的唯一真源：每门语言的页面壳字段必须齐全且自洽。
func TestLangTableComplete(t *testing.T) {
	want := []string{"zh", "en", "ru", "ja", "fr"}
	if len(langs) != len(want) {
		t.Fatalf("语言表有 %d 门，期望 %d：%+v", len(langs), len(want), langs)
	}
	for i, code := range want {
		s := langByCode(code)
		if s == nil {
			t.Fatalf("语言表缺少 %q", code)
		}
		if s.code != code || s.htmlLang == "" || s.title == "" || s.native == "" || s.aria == "" || len(s.accept) == 0 {
			t.Fatalf("语言 %q 的页面壳字段不全：%+v", code, *s)
		}
		// ja 写汉字，判据是「零简体字形」而不是「零 CJK」，见 panelui_test.go 的 simplifiedRE。
		if i > 0 && (code != "ja" && cjkRE.MatchString(s.title+s.aria+s.native) ||
			code == "ja" && simplifiedRE.MatchString(s.title+s.aria+s.native)) {
			t.Fatalf("语言 %q 的页面壳文字仍含未译文：title=%q aria=%q native=%q",
				code, s.title, s.aria, s.native)
		}
	}
}

var cjkRE = regexp.MustCompile(`[\x{3000}-\x{303f}\x{3400}-\x{4dbf}\x{4e00}-\x{9fff}\x{f900}-\x{faff}\x{ff00}-\x{ffef}]`)

// simplifiedRE 是「简体字形」的抽样集：日文也写汉字，用 cjkRE 判 ja 页会把合法日文判红；
// 但简体字（与日本新字体字形不同）出现在日文页就是漏翻或抄了 zh 原文。
// 这不是完整的简繁映射，只覆盖本仓库 UI 里真实会出现的字，宁漏不误伤。
var simplifiedRE = regexp.MustCompile(`[\x{9875}\x{8bbe}\x{5f00}\x{8fd9}\x{65f6}\x{540e}\x{53d1}\x{7ecf}\x{8bf4}\x{5bf9}\x{95ee}\x{9898}\x{8fd8}\x{95e8}\x{8f66}\x{957f}\x{89c1}\x{8fb9}\x{53d8}\x{5355}\x{663e}\x{7ebf}\x{7f51}\x{5173}\x{9009}\x{7f16}\x{8bfb}\x{5e93}\x{8ba4}\x{8bc1}\x{6743}\x{5f55}\x{5ba1}\x{7b7e}\x{56fe}\x{9c7c}\x{635e}\x{6302}\x{7f57}\x{8f6f}\x{952e}\x{76d8}\x{52a1}\x{5458}\x{5e94}\x{6001}\x{8bd5}\x{9a8c}\x{68c0}\x{4f20}\x{7f13}\x{51b2}\x{8282}\x{7eaa}\x{5f55}\x{8f93}]+`)

// 切换控件：en/ru 页 aria-label 与可见文字都不含 CJK；zh 页与抽取前逐字一致；
// 多语控件必须同时给出全部入口。
func TestLangSwitchHTML(t *testing.T) {
	en := LangSwitchHTML("en")
	if cjkRE.MatchString(en) {
		t.Fatalf("en 切换控件仍含 CJK：%s", en)
	}
	for _, want := range []string{`aria-label="Language"`, `>ZH</a>`, `>EN</a>`, `>RU</a>`, `>JA</a>`, `>FR</a>`, `aria-current="true"`} {
		if !strings.Contains(en, want) {
			t.Fatalf("en 切换控件缺少 %q：%s", want, en)
		}
	}
	zh := LangSwitchHTML("zh")
	wantZh := `<nav id="lang-switch" class="lang-switch" aria-label="语言 / Language">` +
		`<a href="?lang=zh" hreflang="zh" aria-current="true">中文</a>` +
		`<a href="?lang=en" hreflang="en">EN</a>` +
		`<a href="?lang=ru" hreflang="ru">RU</a>` +
		`<a href="?lang=ja" hreflang="ja">JA</a>` +
		`<a href="?lang=fr" hreflang="fr">FR</a></nav>`
	if zh != wantZh {
		t.Fatalf("zh 切换控件与预期不一致：\n got %s\nwant %s", zh, wantZh)
	}

	ru := LangSwitchHTML("ru")
	if cjkRE.MatchString(ru) {
		t.Fatalf("ru 切换控件仍含 CJK：%s", ru)
	}
	for _, want := range []string{`aria-label="Язык"`, `>ZH</a>`, `>EN</a>`, `aria-current="true">RU</a>`} {
		if !strings.Contains(ru, want) {
			t.Fatalf("ru 切换控件缺少 %q：%s", want, ru)
		}
	}
}

func TestIsLang(t *testing.T) {
	for _, v := range []string{"zh", "en", "ru", "ja", "fr"} {
		if !IsLang(v) {
			t.Fatalf("IsLang(%q) 应为 true", v)
		}
	}
	for _, v := range []string{"", "ZH", "en-US", "ru-RU", "de", "es"} {
		if IsLang(v) {
			t.Fatalf("IsLang(%q) 应为 false", v)
		}
	}
}

const panelFixture = "<!doctype html>\n" +
	"<html lang=\"zh-CN\">\n" +
	"<head>\n" +
	"<meta charset=\"utf-8\">\n" +
	"<title>RF4 本地服务器</title>\n" +
	"<script>window.RF4_LANG=\"zh\";</script>\n" +
	"</head>\n" +
	"<body>\n" +
	"<nav id=\"lang-switch\" class=\"lang-switch\"></nav>\n" +
	"<p>游戏逻辑</p>\n" +
	"</body>\n" +
	"</html>\n"

// extractAttrs 取 title 文本与 title/placeholder/aria-label/alt 属性值：这些是「用户看得见的字」。
func extractAttrs(t *testing.T, s string) []string {
	t.Helper()
	out := []string{}
	if m := regexp.MustCompile(`(?s)<title>(.*?)</title>`).FindStringSubmatch(s); m != nil {
		out = append(out, m[1])
	}
	attr := regexp.MustCompile(`(?:title|placeholder|aria-label|alt)="([^"]*)"`)
	for _, m := range attr.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	if i := strings.Index(s, `<nav id="lang-switch"`); i >= 0 {
		block := s[i:]
		if j := strings.Index(block, "</nav>"); j >= 0 {
			block = block[:j]
			block = regexp.MustCompile(`<[^>]*>`).ReplaceAllString(block, " ")
			out = append(out, block)
		}
	}
	return out
}

// en 页面壳：title / aria-label / 切换控件文字零 CJK，window.RF4_LANG 与 <html lang> 切到 en。
func TestRenderPanelEnglish(t *testing.T) {
	got := string(RenderPanel([]byte(panelFixture), "en"))
	for _, want := range []string{
		`<html lang="en">`,
		`<title>RF4 Local Server</title>`,
		`window.RF4_LANG="en";`,
		`aria-label="Language"`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("en 页面壳缺少 %q：%s", want, got)
		}
	}
	if strings.Contains(got, `aria-current="true">中文`) {
		t.Fatalf("en 页面壳仍把中文标成当前语言：%s", got)
	}
	for _, v := range extractAttrs(t, got) {
		if cjkRE.MatchString(v) {
			t.Fatalf("en 页面壳用户可见文字仍含 CJK：%q（整页 %s）", v, got)
		}
	}
}

// ru 页面壳：第 3 门语言同样零 CJK，且 <html lang> / title / RF4_LANG 都切到 ru。
func TestRenderPanelRussian(t *testing.T) {
	got := string(RenderPanel([]byte(panelFixture), "ru"))
	for _, want := range []string{
		`<html lang="ru">`,
		`<title>RF4 · Локальный сервер</title>`,
		`window.RF4_LANG="ru";`,
		`aria-label="Язык"`,
		`aria-current="true">RU</a>`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("ru 页面壳缺少 %q：%s", want, got)
		}
	}
	for _, v := range extractAttrs(t, got) {
		if cjkRE.MatchString(v) {
			t.Fatalf("ru 页面壳用户可见文字仍含 CJK：%q（整页 %s）", v, got)
		}
	}
}

// ja 页面壳：日文用汉字，判据是「零简体字形」而不是「零 CJK」；
// <html lang> / title / RF4_LANG / 切换控件四处都要切到日文。
func TestRenderPanelJapanese(t *testing.T) {
	got := string(RenderPanel([]byte(panelFixture), "ja"))
	for _, want := range []string{
		`<html lang="ja">`,
		`<title>RF4 ローカルサーバー</title>`,
		`window.RF4_LANG="ja";`,
		`aria-label="言語"`,
		`aria-current="true">日本語</a>`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("ja 页面壳缺少 %q：%s", want, got)
		}
	}
	for _, v := range extractAttrs(t, got) {
		if simplifiedRE.MatchString(v) {
			t.Fatalf("ja 页面壳用户可见文字仍含简体字形：%q（整页 %s）", v, got)
		}
	}
}

// fr 页面壳：法文写拉丁字母加变音符号，判据与 en/ru 相同——「零 CJK」。
func TestRenderPanelFrench(t *testing.T) {
	got := string(RenderPanel([]byte(panelFixture), "fr"))
	for _, want := range []string{
		`<html lang="fr">`,
		`<title>RF4 Serveur local</title>`,
		`window.RF4_LANG="fr";`,
		`aria-label="Langue"`,
		`aria-current="true">FR</a>`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("fr 页面壳缺少 %q：%s", want, got)
		}
	}
	for _, v := range extractAttrs(t, got) {
		if cjkRE.MatchString(v) {
			t.Fatalf("fr 页面壳用户可见文字仍含 CJK：%q（整页 %s）", v, got)
		}
	}
}

// zh 页面壳：与抽取前逐字节相同（只有原本的空 <nav> 被填成 zh 控件，控件多了 RU/JA）。
func TestRenderPanelChineseUnchanged(t *testing.T) {
	want := strings.Replace(panelFixture,
		`<nav id="lang-switch" class="lang-switch"></nav>`,
		`<nav id="lang-switch" class="lang-switch" aria-label="语言 / Language">`+
			`<a href="?lang=zh" hreflang="zh" aria-current="true">中文</a>`+
			`<a href="?lang=en" hreflang="en">EN</a>`+
			`<a href="?lang=ru" hreflang="ru">RU</a>`+
			`<a href="?lang=ja" hreflang="ja">JA</a>`+
			`<a href="?lang=fr" hreflang="fr">FR</a></nav>`, 1)
	got := string(RenderPanel([]byte(panelFixture), "zh"))
	if got != want {
		t.Fatalf("zh 页面壳与预期不一致：\n got %q\nwant %q", got, want)
	}
}

// 未注册语言码按默认语言渲染，不把非法值写进 window.RF4_LANG。
func TestRenderPanelUnknownLangFallsBack(t *testing.T) {
	got := string(RenderPanel([]byte(panelFixture), "de"))
	if !strings.Contains(got, `window.RF4_LANG="zh";`) {
		t.Fatalf("未知语言应回落到 zh：%s", got)
	}
	if strings.Contains(got, `window.RF4_LANG="de";`) {
		t.Fatal("未知语言码不应写进 window.RF4_LANG")
	}
}

// 找不到标记时原样返回，不 panic、不猜。
func TestRenderPanelMissingMarkersIsNoop(t *testing.T) {
	raw := []byte("<html><body>裸页面</body></html>")
	if got := string(RenderPanel(raw, "en")); got != string(raw) {
		t.Fatalf("缺标记时应原样返回，got %q", got)
	}
}
