package panelui

import (
	"net/http"
	"strings"
)

// 语言口径（9500 控制面板的 i18n）：?lang= 参数 > cookie lang > Accept-Language > 默认 zh。
// 与 8080 管理后台（internal/admin/lang_page.go）同一口径、同一个 cookie 名与参数，
// 所以同一台机器上两个端口的语言偏好是共用的（cookie Path=/，同源）。
//
// 这里只改「页面壳」：<html lang>、<title>、window.RF4_LANG、顶栏语言切换控件。
// 文案本身在 panel.html 的内嵌字典（生成物，源文件 tools/panel_ru.py / tools/panel_en.py）。
//
// 为什么单独成包：cmd/launcher 整包 import golang.org/x/sys/windows，Linux 上编译不了，
// 于是包内的语言判定与页面壳渲染没有可跑的测试。这里不依赖 windows、不碰启动器其它逻辑，
// 只把「语言判定 + 页面壳渲染」抽出来，调用方（cmd/launcher/panel_lang.go）保留同名薄封装。
//
// 语言是一张表而不是 if/else：加一门语言只改 langs + 面板字典，
// 判定、协商、控件、页面壳四处同时生效。

// CookieMaxAge 是一年，与简报标准 7 的口径一致。
const CookieMaxAge = 31536000

// DefaultLang 是无法识别任何偏好时的兜底。
const DefaultLang = "zh"

// langSpec 是一门受支持语言在「页面壳」上的全部可见差异。
type langSpec struct {
	code     string   // 写进 cookie 与 window.RF4_LANG 的值
	htmlLang string   // <html lang="…">
	title    string   // <title>
	native   string   // 切换控件里代表「本语言」的字样
	aria     string   // 切换控件 aria-label
	accept   []string // Accept-Language 主语言标签
}

var langs = []langSpec{
	{code: "zh", htmlLang: "zh-CN", title: "RF4 本地服务器", native: "中文", aria: "语言 / Language", accept: []string{"zh"}},
	{code: "en", htmlLang: "en", title: "RF4 Local Server", native: "EN", aria: "Language", accept: []string{"en"}},
	// 俄文页的 <title> 不能含中文，否则 en/ru 页「零 CJK」的口径在这里破功；
	// ja 页同理，但判据是「零简体字形」（日文本身写汉字）。
	{code: "ru", htmlLang: "ru", title: "RF4 · Локальный сервер", native: "RU", aria: "Язык", accept: []string{"ru"}},
	// 日文页：汉字合法，但简体字不合法（口径见 panelui_test.go 的 jaPageOnly）。
	{code: "ja", htmlLang: "ja", title: "RF4 ローカルサーバー", native: "日本語", aria: "言語", accept: []string{"ja"}},
	// 法文页：拉丁字母加变音符号，判据与 en/ru 一样是「零 CJK」（变音符号不在 CJK 区间）。
	{code: "fr", htmlLang: "fr", title: "RF4 Serveur local", native: "FR", aria: "Langue", accept: []string{"fr"}},
}

func langByCode(code string) *langSpec {
	for i := range langs {
		if langs[i].code == code {
			return &langs[i]
		}
	}
	return nil
}

// IsLang 判断取值是否为受支持的语言。
func IsLang(v string) bool { return langByCode(v) != nil }

// LangFromRequest 返回本次请求生效的语言，以及是否来自 ?lang=（来自参数时要回写 cookie）。
func LangFromRequest(r *http.Request) (string, bool) {
	if v := r.URL.Query().Get("lang"); IsLang(v) {
		return v, true
	}
	if c, err := r.Cookie("lang"); err == nil && IsLang(c.Value) {
		return c.Value, false
	}
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		if tag == "" {
			continue
		}
		primary := strings.SplitN(tag, "-", 2)[0]
		for _, s := range langs {
			for _, a := range s.accept {
				if primary == a {
					return s.code, false
				}
			}
		}
	}
	return DefaultLang, false
}

// LangSwitchHTML 生成语言切换控件。当前语言显示本语言字样，其余显示语言代码，
// 保证「en/ru 页文本节点零 CJK、ja 页零简体字形（均含 aria-label）」与「中文页仍是中文」同时成立。
func LangSwitchHTML(lang string) string {
	cur := langByCode(lang)
	if cur == nil {
		cur = langByCode(DefaultLang)
	}
	var b strings.Builder
	b.WriteString(`<nav id="lang-switch" class="lang-switch" aria-label="`)
	b.WriteString(cur.aria)
	b.WriteString(`">`)
	for _, s := range langs {
		label := s.native
		if s.code != cur.code {
			label = strings.ToUpper(s.code)
		}
		b.WriteString(`<a href="?lang=` + s.code + `" hreflang="` + s.code + `"`)
		if s.code == cur.code {
			b.WriteString(` aria-current="true"`)
		}
		b.WriteString(">" + label + "</a>")
	}
	b.WriteString("</nav>")
	return b.String()
}

// RenderPanel 把内嵌的 panel.html 按当前语言改写成页面壳。改的都是静态标记，
// 找不到标记时原样返回（不 panic、不猜）。
func RenderPanel(raw []byte, lang string) []byte {
	cur := langByCode(lang)
	if cur == nil {
		cur = langByCode(DefaultLang)
	}
	s := string(raw)
	def := langByCode(DefaultLang)
	// 页面壳静态标记里写的是默认语言的字样，先按默认语言定位、再换成目标语言。
	s = strings.Replace(s, `<title>`+def.title+`</title>`, `<title>`+cur.title+`</title>`, 1)
	if cur.code != DefaultLang {
		s = strings.Replace(s, `window.RF4_LANG="`+DefaultLang+`";`, `window.RF4_LANG="`+cur.code+`";`, 1)
	}
	s = strings.Replace(s, `<html lang=`+strconvQuote(def.htmlLang)+`>`, `<html lang=`+strconvQuote(cur.htmlLang)+`>`, 1)
	s = strings.Replace(s, `<nav id="lang-switch" class="lang-switch"></nav>`, LangSwitchHTML(cur.code), 1)
	return []byte(s)
}

// strconvQuote 只处理这里出现的裸属性值（zh-CN / en / ru），无需引入 strconv。
func strconvQuote(s string) string { return `"` + s + `"` }
