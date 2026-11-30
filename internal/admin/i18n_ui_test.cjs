// 管理后台 i18n 的数据层与真实 DOM 回归：
//   1) en / ru 下公告条（.notice-bar）的可见文本零 CJK，拆出来的两个节点都能整段命中译文；
//   2) 模板正则必须以 $ 结尾，绝不把「后面还有内容」的服务器原文截断替换；
//   3) 五语言字典键集相等，ru / fr 零 CJK、ja 零简体字形、均零空值；
//   4) i18n.js 的 LANGS 与 Go 侧 langSpecs 同源（加语言漏改一处会红）。
//   5) ru 总览真实 DOM 无残留中文，zh/en/ru 下“刷新本页”都可点击。
// 载入的是仓库里真实的 locales.data.js、i18n.js 与 main.js 里的公告密文，不复刻翻译逻辑。
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

const webRoot = path.join(__dirname, 'web');
const read = (p) => fs.readFileSync(path.join(webRoot, p), 'utf8');

// locales.data.js 是 ESM（export const ...），这里去掉 export 关键字后在本地求值。
function loadDict() {
  const src = read('app/locales.data.js').replace(/^export const /gm, 'const ');
  return new Function(src + '\n;return { ZH, EN, RU, JA, FR, TEMPLATES };')();
}

// i18n.js 同理：去掉 import 行与 export 关键字，把字典作为参数注入，求值得到真实的 tr()。
function loadTr(dict, lang) {
  const src = read('app/i18n.js')
    .replace(/^import .*$/m, '')
    .replace(/^export /gm, '');
  const doc = { body: {}, createTreeWalker: undefined, title: '' };
  const win = { __LANG__: lang };
  return new Function('ZH', 'EN', 'RU', 'JA', 'FR', 'TEMPLATES', 'window', 'document',
    src + '\n;return { tr, LANGS, DEFAULT_LANG };')(
    dict.ZH, dict.EN, dict.RU, dict.JA, dict.FR, dict.TEMPLATES, win, doc,
  );
}

const CJK = /[\u3000-\u303f\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\uff00-\uffef]/;

// 公告密文与解码规则直接从 main.js 取，避免测试里再抄一份文案。
function noticeText() {
  const src = read('app/main.js');
  const k = src.match(/const K = (\[[^\]]*\]);/);
  const c = src.match(/const C = (\[[^\]]*\]);/);
  assert.ok(k && c, 'main.js 里找不到公告密文常量 K/C');
  const K = JSON.parse(k[1].replace(/'/g, '"'));
  const C = JSON.parse(c[1].replace(/'/g, '"'));
  const raw = Buffer.from(C.join(''), 'base64').toString('latin1');
  let s = '';
  for (let i = 0; i < raw.length; i++) s += String.fromCharCode(raw.charCodeAt(i) ^ K[i % K.length]);
  return Buffer.from(s, 'latin1').toString('utf8');
}

test('en / ru 公告条可见文本零 CJK，拆出的两个节点都命中译文', () => {
  const dict = loadDict();
  const txt = noticeText();
  const p = txt.lastIndexOf('：');
  assert.ok(p > 0, '公告应按最后一个「：」拆成两个节点');
  const head = txt.slice(0, p + 1);
  const tail = txt.slice(p + 1);
  const wholeKey = Object.keys(dict.ZH).find((k) => dict.ZH[k] === txt);
  assert.ok(wholeKey, '字典里没有公告整句的 zh 原文');

  for (const lang of ['en', 'ru', 'ja', 'fr']) {
    const tr = loadTr(dict, lang).tr;
    // ja 本身写汉字，判据必须是「简体字形残留」而不是「零 CJK」，
    // 否则合法日文会被判红（本用例曾因此失败：本プロジェクトは... 被当成中文）。
    const residue = lang === 'ja' ? SIMPLIFIED : CJK;
    const [headT, tailT] = [tr(head), tr(tail)];
    assert.equal(residue.test(headT), false, `${lang} 公告前半段仍是中文：${headT}`);
    assert.equal(residue.test(tailT), false, `${lang} 公告后半段仍是中文：${tailT}`);
    assert.equal(residue.test(headT + tailT), false, `${lang} 公告条可见文本仍是中文：${headT}${tailT}`);
    assert.notEqual(headT, head, `${lang} 公告前半段没有命中译文`);
    // 后半段是纯 QQ 号串（没有可翻译的字），译文与原文本来就相同：
    // 「必须变」这条断言只对含文字的部分成立，对纯号码串会把正确结果判红。
    if (residue.test(tail) || /[^\d\s、,，]/.test(tail)) {
      assert.notEqual(tailT, tail, `${lang} 公告后半段没有命中译文`);
    } else {
      assert.equal(tailT, tail, `${lang} 纯号码串不应被改写：${tailT}`);
    }
    const all = { en: dict.EN, ru: dict.RU, ja: dict.JA, fr: dict.FR }[lang];
    const polluted = lang === 'ja' ? SIMPLIFIED : CJK;
    assert.ok(all[wholeKey] && !polluted.test(all[wholeKey]), `公告整句缺 ${lang} 译文：${wholeKey}`);
  }

  const n = Object.keys(dict.ZH).length;
  console.log(`dict: zh=${n} en=${Object.keys(dict.EN).length} ru=${Object.keys(dict.RU).length} ja=${Object.keys(dict.JA).length} fr=${Object.keys(dict.FR).length} templates=${dict.TEMPLATES.length}`);
});

test('模板正则都以 $ 结尾，长中文串不会被截断替换', () => {
  const dict = loadDict();
  const bad = dict.TEMPLATES.filter(([re]) => !re.endsWith('$')).map(([re]) => re);
  assert.deepEqual(bad, [], `未锚定的模板会截断数据：${bad.join(' | ')}`);

  const tr = loadTr(dict, 'en').tr;
  const data = '服务器返回：这个水域的咬钩快慢（现在：固定 1 秒）之后还有一大段说明，不能整段被替换掉';
  assert.ok(data.length >= 40, '长串样本太短');
  assert.equal(tr(data), data, '长中文串被模板改写了');
});

// SIMPLIFIED 是「简体字形」抽样集：日文也写汉字，用 CJK 判 ja 会把合法日文判红；
// 但简体字出现在日文里就是漏翻或抄了 zh 原文。只收本仓库 UI 真实会出现的字，宁漏不误伤。
const SIMPLIFIED = /[页设开这个们时后发经过说对问题还门车头长见觉边变单显线网关选编读据库储认证权录审签图鱼捞挂罗软键盘务员应态试验检传缓冲节纪录输]/;

test('五语言字典键集相等，ru/fr 零 CJK、ja 零简体、均零空值', () => {
  const dict = loadDict();
  const zhKeys = Object.keys(dict.ZH).sort();
  assert.deepEqual(Object.keys(dict.EN).sort(), zhKeys, 'zh / en 键集不相等');
  assert.deepEqual(Object.keys(dict.RU).sort(), zhKeys, 'zh / ru 键集不相等');
  assert.deepEqual(Object.keys(dict.JA).sort(), zhKeys, 'zh / ja 键集不相等');
  assert.deepEqual(Object.keys(dict.FR).sort(), zhKeys, 'zh / fr 键集不相等');

  const cjk = [];
  const empty = [];
  for (const [k, v] of Object.entries(dict.RU)) {
    if (typeof v !== 'string') { empty.push(k); continue; }
    if (CJK.test(v)) cjk.push(`${k} → ${v}`);
    if (!v.trim() && dict.ZH[k].trim()) empty.push(k);
  }
  assert.deepEqual(cjk, [], `ru 译文仍含 CJK：${cjk.slice(0, 5).join(' | ')}`);
  assert.deepEqual(empty, [], `ru 译文为空：${empty.slice(0, 5).join(' | ')}`);

  const simp = [];
  const jaEmpty = [];
  for (const [k, v] of Object.entries(dict.JA)) {
    if (typeof v !== 'string') { jaEmpty.push(k); continue; }
    if (SIMPLIFIED.test(v)) simp.push(`${k} → ${v}`);
    if (!v.trim() && dict.ZH[k].trim()) jaEmpty.push(k);
  }
  assert.deepEqual(simp, [], `ja 译文仍含简体字形：${simp.slice(0, 5).join(' | ')}`);
  assert.deepEqual(jaEmpty, [], `ja 译文为空：${jaEmpty.slice(0, 5).join(' | ')}`);

  // fr 与 en / ru 同口径：法文用拉丁字母（含 é è ç 等变音符号），出现任何 CJK 都是残留。
  const frCjk = [];
  const frEmpty = [];
  for (const [k, v] of Object.entries(dict.FR)) {
    if (typeof v !== 'string') { frEmpty.push(k); continue; }
    if (CJK.test(v)) frCjk.push(`${k} → ${v}`);
    if (!v.trim() && dict.ZH[k].trim()) frEmpty.push(k);
  }
  assert.deepEqual(frCjk, [], `fr 译文仍含 CJK：${frCjk.slice(0, 5).join(' | ')}`);
  assert.deepEqual(frEmpty, [], `fr 译文为空：${frEmpty.slice(0, 5).join(' | ')}`);
});

test('ru 页面能把既有中文整句翻成俄文，缺 ru 的条目回退 en', () => {
  const dict = loadDict();
  const { tr } = loadTr(dict, 'ru');
  // 公告整句（字典里最长的复合文案之一）必须变成俄文。
  const txt = noticeText();
  assert.equal(CJK.test(tr(txt)), false, `ru 公告仍是中文：${tr(txt)}`);
  // 带插值的整句走模板。
  const out = tr('5 分钟前');
  assert.equal(CJK.test(out), false, `ru 模板未生效：${out}`);
  assert.notEqual(out, '5 分钟前');
  // zh 页不做任何替换。
  const zh = loadTr(dict, 'zh').tr;
  assert.equal(zh('总览'), '总览');
});

test('i18n.js 的 LANGS 与 Go 侧 langSpecs 同源', () => {
  const { LANGS, DEFAULT_LANG } = loadTr(loadDict(), 'zh');
  const go = fs.readFileSync(path.join(__dirname, 'lang_page.go'), 'utf8');
  const block = go.slice(go.indexOf('var langSpecs = []langSpec{'));
  const codes = [...block.matchAll(/\{code:\s*"([a-z]{2})"/g)].map((m) => m[1]);
  assert.deepEqual(LANGS, ['zh', ...codes.slice(1)], `前端 LANGS=${LANGS}，Go langSpecs=${codes}`);
  assert.equal(codes[0], 'zh', 'Go 侧第一门语言必须是 zh 原文');
  assert.ok(codes.includes('ru'), 'Go 侧语言表缺 ru');
  assert.ok(codes.includes('ja'), 'Go 侧语言表缺 ja');
  assert.ok(codes.includes('fr'), 'Go 侧语言表缺 fr');
  const def = go.match(/const defaultLang = "([a-z]{2})"/);
  assert.ok(def, 'lang_page.go 里找不到 defaultLang');
  assert.equal(DEFAULT_LANG, def[1], '前端 DEFAULT_LANG 与 Go defaultLang 不一致');
});

test('模板各语言列数对齐且都非空', () => {
  const { LANGS } = loadTr(loadDict(), 'zh');
  const dict = loadDict();
  const tplLangs = LANGS.filter((l) => l !== 'zh');
  const bad = [];
  for (const row of dict.TEMPLATES) {
    const [re, ...tpls] = row;
    if (tpls.length !== tplLangs.length) {
      bad.push(`${re} 列数 ${tpls.length} != ${tplLangs.length}`);
      continue;
    }
    tpls.forEach((t, i) => {
      const polluted = tplLangs[i] === 'ja' ? SIMPLIFIED : CJK;
      if (!t) bad.push(`${re} 缺 ${tplLangs[i]} 模板`);
      else if (polluted.test(t)) bad.push(`${re} 的 ${tplLangs[i]} 模板含未译文：${t}`);
    });
  }
  assert.deepEqual(bad, [], bad.slice(0, 5).join(' | '));
});

// 以下两项按 Go renderIndex 的同一口径拼页面壳，跑真实 ES 模块与字典资源。
const SHELL = {
  zh: { htmlLang: 'zh-CN', title: 'RF4 管理后台', aria: '语言 / Language', native: '中文' },
  en: { htmlLang: 'en', title: 'RF4 Admin Console', aria: 'Language', native: 'EN' },
  ru: { htmlLang: 'ru', title: 'RF4 · Панель управления', aria: 'Язык', native: 'RU' },
  ja: { htmlLang: 'ja', title: 'RF4 管理コンソール', aria: '言語', native: '日本語' },
  fr: { htmlLang: 'fr', title: "RF4 Console d'administration", aria: 'Langue', native: 'FR' },
};

function langSwitch(lang) {
  const links = ['zh', 'en', 'ru', 'ja', 'fr'].map((code) => {
    const label = code === lang ? SHELL[lang].native : code.toUpperCase();
    const current = code === lang ? ' aria-current="true"' : '';
    return `<a href="?lang=${code}" hreflang="${code}"${current}>${label}</a>`;
  }).join('');
  return `<nav id="lang-switch" class="lang-switch" aria-label="${SHELL[lang].aria}">${links}</nav>`;
}

function shellFor(lang) {
  const spec = SHELL[lang];
  return read('index.html')
    .replace('<html lang="zh-CN">', `<html lang="${spec.htmlLang}">`)
    .replace('<title>RF4 管理后台</title>', `<title>${spec.title}</title>`)
    .replace('<script type="module" src="app/main.js"></script>',
      `<script>window.__LANG__="${lang}";</script>\n<script type="module" src="app/main.js"></script>`)
    .replace('<body>', `<body>\n${langSwitch(lang)}`);
}

async function openDashboard(browser, lang) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  const page = await context.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.route('**/*', (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === '/') {
      return route.fulfill({ contentType: 'text/html; charset=utf-8', body: shellFor(lang) });
    }
    if (url.pathname.startsWith('/app/')) {
      const file = path.join(webRoot, url.pathname.replace(/^\//, ''));
      const type = file.endsWith('.css') ? 'text/css; charset=utf-8' : 'text/javascript; charset=utf-8';
      return route.fulfill({ contentType: type, body: fs.readFileSync(file) });
    }
    const data = {
      '/api/status': { admin_ready: true, procs: [] },
      '/api/dashboard': { sessions: 0, players: 0, items: 0, audits: 0 },
      '/api/tunables': {},
    };
    return route.fulfill({ contentType: 'application/json', body: JSON.stringify(data[url.pathname] ?? {}) });
  });
  await page.goto(`http://i18n-${lang}.test/#dashboard`);
  await page.locator('h1').first().waitFor();
  return { context, page, errors };
}

// 真实 DOM 扫描：ru 判「零 CJK」，ja 判「零简体字形」（日文本身写汉字）。
// 两条用例共用同一扫描函数，避免只验一种语言就宣布「国际化了」。
async function scanResidue(browser, lang, patternSource, label) {
  const { context, page, errors } = await openDashboard(browser, lang);
  await page.evaluate(() => document.fonts.ready);
  const bad = await page.evaluate((src) => {
    const re = new RegExp(src);
      const visible = (el) => {
        if (!el || !el.getClientRects || !el.getClientRects().length) return false;
        const s = getComputedStyle(el);
        return s.visibility !== 'hidden' && s.display !== 'none' && Number(s.opacity) > 0;
      };
    const found = [];
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    while (walker.nextNode()) {
      const node = walker.currentNode;
      if (!node.nodeValue || !node.nodeValue.trim()) continue;
      const parent = node.parentElement;
      if (!parent || ['SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE'].includes(parent.tagName)) continue;
      if (visible(parent) && re.test(node.nodeValue)) found.push(node.nodeValue.trim());
    }
    return found;
  }, patternSource);
  assert.deepEqual(bad, [], `${label} 总览仍有未译残留：${bad.slice(0, 5).join(' | ')}`);
  assert.deepEqual(errors, [], `${label} 页面出现 JS 错误`);
  await context.close();
}

test('ru 总览真实 DOM 可见文本零 CJK', async () => {
  const browser = await chromium.launch({ executablePath: process.env.RF4_TEST_BROWSER });
  try {
    await scanResidue(browser, 'ru', '[\u3000-\u303f\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\uff00-\uffef]', 'ru');
  } finally {
    await browser.close();
  }
});

// 审查 P2-2 的回归：ja 页曾把「ローカル管理画面 · データは…」这种已译整句
// 误判成中文残留、拆回去露出中文原文。这条用例锁住真实 DOM 里不再出现简体字。
test('ja 总览真实 DOM 可见文本零简体字形', async () => {
  const browser = await chromium.launch({ executablePath: process.env.RF4_TEST_BROWSER });
  try {
    await scanResidue(browser, 'ja', '[页设开这个们时后发经过说对问题还门车头长见觉边变单显线网关选编读据库储认证权录审签图鱼捞挂罗软键盘务员应态试验检传缓冲节纪录输]', 'ja');
  } finally {
    await browser.close();
  }
});

// fr 与 en / ru 同口径：法文用拉丁字母，总览真实 DOM 可见文本零 CJK。
test('fr 总览真实 DOM 可见文本零 CJK', async () => {
  const browser = await chromium.launch({ executablePath: process.env.RF4_TEST_BROWSER });
  try {
    await scanResidue(browser, 'fr', '[\u3000-\u303f\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\uff00-\uffef]', 'fr');
  } finally {
    await browser.close();
  }
});

test('zh / en / ru / ja / fr 总览的刷新按钮都能真实点击', async () => {
  const browser = await chromium.launch({ executablePath: process.env.RF4_TEST_BROWSER });
  try {
    for (const lang of ['zh', 'en', 'ru', 'ja', 'fr']) {
      const { context, page, errors } = await openDashboard(browser, lang);
      await page.locator('#reload').click({ timeout: 3000 });
      assert.deepEqual(errors, [], `${lang} 点击刷新时出现页面错误`);
      await context.close();
    }
  } finally {
    await browser.close();
  }
});
