// RF4 管理后台 · 轻量 i18n：字典 + 取文案 + 回退，不引任何依赖。
// 口径：zh 原文是「用户看得到的字」，其余语言按 key 对齐；缺值时按 LANGS 顺序往前回退
// （ru → en → zh 原文），永远不空白、不露 key。
// 资源文件：locales/zh.json（原文）、locales/en.json、locales/ru.json（校验用），
// locales.data.js（生成物，浏览器加载用，源 tools/gen_admin_i18n.py）。
import { ZH, EN, RU, TEMPLATES } from './locales.data.js';

// 受支持语言，顺序即回退顺序（前面的缺值得往后借）。必须与 Go 侧 langSpecs 一致：
// internal/admin/lang_page.go 与 internal/admin/lang_page_test.go 会核对这张表。
export const LANGS = ['zh', 'en', 'ru'];

// 前端默认语言与未知取值的兜底，与 Go 侧 defaultLang 同值。
export const DEFAULT_LANG = 'zh';

export const LANG = LANGS.includes(window.__LANG__) ? window.__LANG__ : DEFAULT_LANG;

// 每种语言一份 key → 值。zh 是原文（值为中文），其余是译文。
const BY_LANG = { zh: ZH, en: EN, ru: RU };

// 当前语言的回退链：自己 → 更靠前的语言（含 zh 原文）。
const CHAIN = LANGS.slice(0, LANGS.indexOf(LANG) + 1).reverse();

// 取某个 key 在当前语言下的值；沿回退链找不到返回 undefined。
function pick(key) {
  for (const l of CHAIN) {
    const d = BY_LANG[l];
    if (d && Object.prototype.hasOwnProperty.call(d, key)) {
      const v = d[key];
      if (v !== undefined && v !== null && String(v) !== '') return v;
    }
  }
  return undefined;
}

// zh 原文 → key（用于「源码里写的是中文」的既有页面按文本替换；同一原文取第一个有译文的 key）。
// 同一句中文可能对应多个 key（例如「总览」同时是导航项和页面标题）；
// 一个 key 缺译文时不该拖着别的 key 一起回退，所以存列表，取第一个「有译文」的 key。
const KEYS_BY_ZH = new Map();
for (const [k, v] of Object.entries(ZH)) {
  for (const key of [v, String(v).trim()]) {
    if (!key) continue;
    const list = KEYS_BY_ZH.get(key);
    if (list) { if (!list.includes(k)) list.push(k); } else KEYS_BY_ZH.set(key, [k]);
  }
}

// t('admin.shell.save') → 当前语言的值；缺值沿回退链借；全都没有 → key 本身（便于发现漏配）。
export function t(key, vars) {
  const v = pick(key);
  if (v === undefined || v === null) return key;
  return vars ? fill(v, vars) : v;
}
function fill(s, vars) {
  return String(s).replace(/\{(\w+)\}/g, (m, n) => (vars[n] === undefined ? m : String(vars[n])));
}

// 带插值的文案：zh 正则 → 各语言模板（en/ru）。整句匹配才替换，避免把数据（玩家名、日志正文）误翻。
// TEMPLATES 元素形如 [regex, en, ru]，按 LANGS 中 languages（除 zh 外）的顺序对齐。
const TEMPLATE_LANGS = LANGS.filter((l) => l !== 'zh');
const TEMPLATE_RULES = TEMPLATES.map((row) => {
  const [re, ...tpls] = row;
  const byLang = {};
  TEMPLATE_LANGS.forEach((l, i) => { byLang[l] = tpls[i]; });
  // 为当前语言挑一条：自己缺就沿回退链借。
  let tpl;
  for (const l of CHAIN) { if (l !== 'zh' && byLang[l]) { tpl = byLang[l]; break; } }
  return [new RegExp(re), tpl];
}).filter(([, tpl]) => !!tpl);

// 纯标点片段（模板里 "。" / "、" 单独成节点）：按目标语言标点输出，避免非中文页出现 CJK 标点
const PUNCT = { '。': '.', '、': ', ', '，': ', ', '：': ': ', '；': '; ', '！': '!', '？': '?',
  '（': ' (', '）': ')', '「': '"', '」': '"' };

const CJK_RE = /[\u3000-\u303f\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\uff00-\uffef]/;

// 是否处于「需要翻译」的语言（非 zh）。
const NEEDS_TR = LANG !== 'zh';

function leadTail(s) { return [s.match(/^\s*/)[0], s.match(/\s*$/)[0]]; }

// 单个「段」的翻译：整段命中字典 → 整段命中模板 → 纯标点。不做分段、不改数据。
function trPart(text, depth) {
  const s = String(text);
  const trimmed = s.trim();
  if (!trimmed) return null;
  const [lead, tail] = leadTail(s);
  const keys = KEYS_BY_ZH.get(trimmed) || [];
  for (const key of keys) {
    const v = pick(key);
    if (v !== undefined) return lead + v + tail;
  }
  for (const [re, tpl] of TEMPLATE_RULES) {
    const m = re.exec(trimmed);
    if (m) {
      // 捕获组里也可能是中文片段（「默认 1 倍」「吃 A 等 6 种」），深度 2 以内再翻一层。
      const vars = {};
      for (const [k, v] of Object.entries(m.groups || {})) {
        vars[k] = v === undefined ? '' : (depth < 3 ? (trPart(v, depth + 1) ?? v) : v);
      }
      return lead + fill(tpl, vars) + tail;
    }
  }
  if (Object.prototype.hasOwnProperty.call(PUNCT, trimmed)) return lead + PUNCT[trimmed] + tail;
  return null;
}

// 页面上很多整句是 JS 拼出来的：「说明 · 范围 0 – 1 · 默认 1」。
// 这种按 " · " 分段各翻一次再拼回去；分段翻译只作用于整段命中，所以玩家名、ID 不受影响。
export function tr(text) {
  if (!NEEDS_TR || !text) return text;
  const s = String(text);
  const trimmed = s.trim();
  if (!trimmed) return s;
  // 先按整句找（字典里的复合文案、整句模板都在这层），命中就结束；
  // 整句不认识再按 " · " 分段各翻一次拼回去。
  const whole = trPart(s, 0);
  // 整句命中了模板，但如果模板的贪婪捕获把 " · " 后面的段一起吞进去、结果里还留着中文，
  // 就退回分段翻译（典型：「范围 0 – 0.01 %/秒 · 默认 0.0004 %/秒」）。
  if (whole !== null && !(CJK_RE.test(whole) && whole.includes(' · '))) return whole;
  if (trimmed.includes(' · ')) {
    const [lead, tail] = leadTail(s);
    return lead + trimmed.split(' · ').map((p) => trPart(p, 0) ?? p).join(' · ') + tail;
  }
  return s;
}

const ATTRS = ['title', 'placeholder', 'aria-label', 'alt'];
const SKIP = new Set(['SCRIPT', 'STYLE', 'TEXTAREA', 'CODE', 'PRE']);

// translateDom：把一棵子树上「用户看得见的字」换成当前语言。
// 只对整段文本做字典命中，幂等（第二次跑已译文本不再命中中文）。
export function translateDom(root) {
  if (!NEEDS_TR || !root) return;
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
    acceptNode(node) {
      if (!node.nodeValue || !node.nodeValue.trim()) return NodeFilter.FILTER_REJECT;
      const p = node.parentElement;
      if (!p || SKIP.has(p.tagName)) return NodeFilter.FILTER_REJECT;
      return NodeFilter.FILTER_ACCEPT;
    },
  });
  const nodes = [];
  while (walker.nextNode()) nodes.push(walker.currentNode);
  for (const n of nodes) {
    const next = tr(n.nodeValue);
    if (next !== n.nodeValue) n.nodeValue = next;
  }
  for (const el of root.querySelectorAll ? root.querySelectorAll('*') : []) {
    for (const a of ATTRS) {
      if (el.hasAttribute(a)) {
        const v = el.getAttribute(a);
        const next = tr(v);
        if (next !== v) el.setAttribute(a, next);
      }
    }
  }
}

// 动态内容（日志行、提示、弹窗）插入后也要翻；用一个节流的 observer 兜住。
let started = false;
export function startLangObserver() {
  if (started || !NEEDS_TR || typeof MutationObserver !== 'function') return;
  started = true;
  let queued = false;
  const obs = new MutationObserver(() => {
    if (queued) return;
    queued = true;
    requestAnimationFrame(() => { queued = false; translateDom(document.body); });
  });
  obs.observe(document.body, { childList: true, subtree: true, characterData: true });
  window.__rf4LangObserver = obs;
}
