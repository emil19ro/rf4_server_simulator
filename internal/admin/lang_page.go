package admin

import (
	"io/fs"
	"net/http"
	"strings"
)

// 语言口径（i18n）：?lang= 参数 > cookie lang > Accept-Language > 默认 zh。
// cookie 名 lang，取值见 langSpecs，Path=/，Max-Age=31536000（一年）。
// 只影响页面壳（<html lang>、window.__LANG__、语言切换控件）；文案本身在前端字典里。
//
// 语言是一张表而不是 if/else：加一门语言只改 langSpecs + 前端字典，
// 判定、协商、控件、页面壳四处同时生效，不会有「加了 ru 但某处仍当二元语言」的漏网。

const langCookieMaxAge = 31536000 // 一年，按简报标准 7 的口径

// defaultLang 是无法识别任何偏好时的兜底。
const defaultLang = "zh"

// langSpec 是一门受支持语言在「页面壳」上的全部可见差异。
type langSpec struct {
	code     string // 写进 cookie 与 window.__LANG__ 的值
	htmlLang string // <html lang="…">
	title    string // <title>
	native   string // 切换控件里代表「本语言」的字样
	aria     string // 切换控件 aria-label
	accept   []string
}

var langSpecs = []langSpec{
	{code: "zh", htmlLang: "zh-CN", title: "RF4 管理后台", native: "中文", aria: "语言 / Language", accept: []string{"zh"}},
	{code: "en", htmlLang: "en", title: "RF4 Admin Console", native: "EN", aria: "Language", accept: []string{"en"}},
	{code: "ru", htmlLang: "ru", title: "RF4 · Панель управления", native: "RU", aria: "Язык", accept: []string{"ru"}},
	// 日文页的 <title> 不能含中文，否则非 zh 页「零简体中文」的口径在这里破功（汉字不是 CJK 违规，简体字才是）。
	{code: "ja", htmlLang: "ja", title: "RF4 管理コンソール", native: "日本語", aria: "言語", accept: []string{"ja"}},
	// 法文页：拉丁字母加变音符号（é è ç à），判据与 en/ru 一样是「零 CJK」——
	// 变音符号不在 CJK 区间里，用 cjkRE 判 fr 不会误伤。
	{code: "fr", htmlLang: "fr", title: "RF4 Console d'administration", native: "FR", aria: "Langue", accept: []string{"fr"}},
}

// langByCode 按 code 取语言；未注册返回 nil。
func langByCode(code string) *langSpec {
	for i := range langSpecs {
		if langSpecs[i].code == code {
			return &langSpecs[i]
		}
	}
	return nil
}

func isLang(v string) bool { return langByCode(v) != nil }

// langCodes 供前端契约测试核对，与前端 i18n.js 的 LANGS 保持一致。
func langCodes() []string {
	out := make([]string, 0, len(langSpecs))
	for _, s := range langSpecs {
		out = append(out, s.code)
	}
	return out
}

// langFromRequest 返回本次请求生效的语言，以及是否来自 ?lang=（来自参数时要回写 cookie）。
//
// Accept-Language 按权重与出现顺序取第一个可识别的主语言标签；
// 例如 "ru-RU,ru;q=0.9,en;q=0.8" → ru；"de-DE,ru;q=0.5" → ru（跳过不认识的 de）。
func langFromRequest(r *http.Request) (string, bool) {
	if v := r.URL.Query().Get("lang"); isLang(v) {
		return v, true
	}
	if c, err := r.Cookie("lang"); err == nil && isLang(c.Value) {
		return c.Value, false
	}
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		if tag == "" {
			continue
		}
		primary := strings.SplitN(tag, "-", 2)[0]
		for _, s := range langSpecs {
			for _, a := range s.accept {
				if primary == a {
					return s.code, false
				}
			}
		}
	}
	return defaultLang, false
}

// 切换控件：当前语言显示本语言字样，其余显示语言代码。
// 非 zh 页不出现中文（含 aria-label）：en/ru 页要求零 CJK，ja 页要求零简体字形
// （日文本身写汉字，用零 CJK 判 ja 会误伤合法译文）。
func langSwitchHTML(lang string) string {
	cur := langByCode(lang)
	if cur == nil {
		cur = langByCode(defaultLang)
	}
	var b strings.Builder
	b.WriteString(`<nav id="lang-switch" class="lang-switch" aria-label="`)
	b.WriteString(cur.aria)
	b.WriteString(`">`)
	for _, s := range langSpecs {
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

// renderIndex 把内嵌的 index.html 按当前语言改写成页面壳。
func renderIndex(raw []byte, lang string) []byte {
	cur := langByCode(lang)
	if cur == nil {
		cur = langByCode(defaultLang)
	}
	s := string(raw)
	head := `<script>window.__LANG__=` + `"` + cur.code + `";</script>`
	// 1) <html lang="zh-CN"> → 当前语言；<title> 跟着换（tab 标题也是用户看得到的字）
	s = strings.Replace(s, `<html lang="zh-CN">`, `<html lang="`+cur.htmlLang+`">`, 1)
	s = strings.Replace(s, `<title>`+langByCode(defaultLang).title+`</title>`, `<title>`+cur.title+`</title>`, 1)
	// 2) 在模块入口前注入 window.__LANG__（必须早于 main.js 执行）
	s = strings.Replace(s, `<script type="module" src="app/main.js"></script>`, head+"\n"+`<script type="module" src="app/main.js"></script>`, 1)
	// 3) 切换控件插到 <body> 之后
	s = strings.Replace(s, "<body>", "<body>\n"+langSwitchHTML(cur.code), 1)
	return []byte(s)
}

// handleIndexPage 提供 / 与 /index.html 的页面壳；其余静态资源仍走 http.FileServer。
func (s *Server) handleIndexPage(w http.ResponseWriter, r *http.Request) {
	if s.webFS == nil {
		http.NotFound(w, r)
		return
	}
	raw, err := fs.ReadFile(s.webFS, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	lang, fromQuery := langFromRequest(r)
	if fromQuery {
		// 用 ?lang= 访问时把偏好写进 cookie，之后不带参数也是这个语言。
		http.SetCookie(w, &http.Cookie{
			Name:     "lang",
			Value:    lang,
			Path:     "/",
			MaxAge:   langCookieMaxAge,
			SameSite: http.SameSiteLaxMode,
		})
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Cookie, Accept-Language")
	w.Write(renderIndex(raw, lang))
}
