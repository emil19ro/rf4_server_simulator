import { t, tr } from '../i18n.js';
// 咖啡厅悬赏：按水域编辑 10 个订单槽位的鱼种、条数、最低重量、银币与周期。
// 保存写入本服数据库，游戏服下次刷单直接读取；未配置的水域沿用内置报价。
import {
  h, api, post, toast, errText, pageHead, work, ib, h2s, hint, bullets, badge, btn, empty, confirmDialog,
  navigate, render, fmt,
} from '../core.js';

const SLOT_COUNT = 10;
const MIN_PERIOD_SECONDS = 60;
const MAX_PERIOD_SECONDS = 604800;
const MAX_WEIGHT_G = 2000000;
const MAX_REWARD_CENTS = 1000000000;

const blankRows = (species) => Array.from({ length: SLOT_COUNT }, (_, i) => ({
  slot: i,
  species: species[0]?.fish_key || '',
  min_weight_g: species[0]?.min_g > 0 ? species[0].min_g : 100,
  quantity: 1,
  reward_cents: 1000,
  period_seconds: 3600,
}));

const snapshot = (rows) => JSON.stringify(rows.map((r) => ({
  slot: r.slot, species: r.species, min_weight_g: r.min_weight_g,
  quantity: r.quantity, reward_cents: r.reward_cents, period_seconds: r.period_seconds,
})));

export default async function cafe(params = [], scope) {
  const head = pageHead(t('admin.cafe.title'), t('admin.cafe.desc'));
  let data;
  try {
    data = await api('/api/cafe/bounties' + (params[0] ? '?water=' + encodeURIComponent(params[0]) : ''));
  } catch (e) {
    return [head, work([empty(t('admin.cafe.load_failed'), errText(e)), btn(t('admin.waters.t1334'), render)])];
  }
  if (!Array.isArray(data?.waters) || !Array.isArray(data?.species) || typeof data.water !== 'string') {
    return [head, work([empty(t('admin.cafe.load_failed')), btn(t('admin.waters.t1334'), render)])];
  }
  const waters = data.waters;
  if (!waters.length) return [head, work([empty(t('admin.cafe.species_empty'))])];
  const species = data.species;
  const speciesByKey = new Map(species.map((f) => [f.fish_key, f]));
  const rows = Array.isArray(data.slots) && data.slots.length === SLOT_COUNT ? data.slots.map((s) => ({ ...s })) : blankRows(species);
  for (let i = 0; i < rows.length; i++) rows[i].slot = i;
  const original = snapshot(rows);
  const isDirty = () => snapshot(rows) !== original;
  if (typeof scope?.setLeaveGuard === 'function') scope.setLeaveGuard(isDirty);

  const status = h('div', { class: 'pills', style: { margin: '0 0 10px' } });
  const refreshStatus = () => {
    status.replaceChildren(...[
      data.overridden ? badge(t('admin.cafe.overridden'), 'warn') : badge(t('admin.cafe.builtin')),
      data.overridden ? h('span', { class: 'hint', text: t('admin.cafe.version', { v0: data.version }) }) : null,
      data.refreshed_at > 0 ? h('span', { class: 'hint', text: t('admin.cafe.refreshed_at', { v0: new Date(data.refreshed_at * 1000).toLocaleString() }) }) : null,
      isDirty() ? badge(t('admin.shell.update_3'), 'warn') : null,
      species.length ? null : hint(t('admin.cafe.species_empty')),
    ].filter(Boolean));
  };

  const tbody = h('tbody');
  const numInput = (label, value, onchange, attrs = {}) => h('input', {
    class: 'input num', 'aria-label': label, value, style: { width: '100px', height: '30px' },
    onchange: (e) => { onchange(e.target.value); refreshStatus(); },
    ...attrs,
  });
  const draw = () => {
    tbody.replaceChildren(...rows.map((row) => {
      const fish = speciesByKey.get(row.species);
      const range = fish && fish.max_g > 0 ? `${fmt(fish.min_g)}–${fmt(fish.max_g)} g` : '';
      const sel = h('select', {
        class: 'select', 'aria-label': t('admin.cafe.fish'), style: { width: '220px' },
        onchange: (e) => { row.species = e.target.value; draw(); refreshStatus(); },
      }, species.map((f) => h('option', { value: f.fish_key, text: f.name_zh || f.fish_key, selected: f.fish_key === row.species })));
      return h('tr', {},
        h('td', { class: 'num', text: String(row.slot + 1) }),
        h('td', {}, sel, range ? h('div', { class: 'sub', text: range }) : null),
        h('td', { class: 'num' }, numInput(t('admin.cafe.weight'), row.min_weight_g, (v) => {
          const n = Math.round(Number(v));
          if (!Number.isFinite(n) || n < 1 || n > MAX_WEIGHT_G) { toast(t('admin.cafe.invalid'), 'bad'); draw(); return; }
          row.min_weight_g = n;
        }, { type: 'number', min: '1', step: '1' })),
        h('td', { class: 'num' }, numInput(t('admin.cafe.qty'), row.quantity, (v) => {
          const n = Math.round(Number(v));
          if (!Number.isFinite(n) || n < 1) { toast(t('admin.cafe.invalid'), 'bad'); draw(); return; }
          row.quantity = n;
        }, { type: 'number', min: '1', step: '1' })),
        h('td', { class: 'num' }, h('div', { style: { display: 'flex', alignItems: 'center', gap: '6px' } },
          numInput(t('admin.cafe.reward'), (row.reward_cents / 100).toFixed(2), (v) => {
            const n = Math.round(Number(v) * 100);
            if (!Number.isFinite(n) || n < 1 || n > MAX_REWARD_CENTS) { toast(t('admin.cafe.invalid'), 'bad'); draw(); return; }
            row.reward_cents = n;
          }, { type: 'number', min: '0.01', step: '0.01', style: { width: '120px', height: '30px' } }))),
        h('td', { class: 'num' }, numInput(t('admin.cafe.period'), Math.round(row.period_seconds / 60), (v) => {
          const n = Math.round(Number(v));
          if (!Number.isFinite(n) || n < 1 || n * 60 > MAX_PERIOD_SECONDS) { toast(t('admin.cafe.invalid'), 'bad'); draw(); return; }
          row.period_seconds = n * 60;
        }, { type: 'number', min: '1', step: '1' })));
    }));
  };
  draw();
  refreshStatus();

  const valid = () => rows.length === SLOT_COUNT && rows.every((row) => {
    const fish = speciesByKey.get(row.species);
    return fish
      && Number.isInteger(row.min_weight_g) && row.min_weight_g >= 1 && row.min_weight_g <= MAX_WEIGHT_G
      && Number.isInteger(row.quantity) && row.quantity >= 1 && row.quantity <= 1000
      && Number.isInteger(row.reward_cents) && row.reward_cents >= 1 && row.reward_cents <= MAX_REWARD_CENTS
      && Number.isInteger(row.period_seconds) && row.period_seconds >= MIN_PERIOD_SECONDS && row.period_seconds <= MAX_PERIOD_SECONDS;
  });

  const save = async () => {
    if (!data.overridden && !isDirty()) { toast(t('admin.cafe.save_builtin')); return; }
    if (!valid()) { toast(t('admin.cafe.invalid'), 'bad'); return; }
    try {
      await post('/api/cafe/bounties', { water: data.water, slots: rows.map((r) => ({ ...r })) });
      toast(t('admin.cafe.saved'));
      render();
    } catch (e) { toast(errText(e), 'bad'); }
  };
  const reset = async () => {
    if (!(await confirmDialog({ title: t('admin.cafe.reset'), desc: t('admin.cafe.default_hint'), confirm: t('admin.cafe.reset'), danger: true }))) return;
    try {
      await post('/api/cafe/bounties/reset', { water: data.water });
      toast(t('admin.cafe.reset_done'));
      render();
    } catch (e) { toast(errText(e), 'bad'); }
  };
  const refresh = async () => {
    if (isDirty()) { toast(t('admin.cafe.refresh_dirty'), 'bad'); return; }
    try {
      await post('/api/cafe/bounties/refresh', { water: data.water });
      toast(t('admin.cafe.refresh_done'));
      render();
    } catch (e) { toast(errText(e), 'bad'); }
  };
  const pickWater = async (next) => {
    if (next === data.water) return;
    if (isDirty() && !(await confirmDialog({ title: t('admin.cafe.unsaved'), confirm: t('admin.shell.ok'), danger: true }))) return;
    navigate('cafe', next);
  };

  const seg = h('div', { class: 'seg areas' }, waters.map((w) => h('button', {
    type: 'button', class: w.level === data.water ? 'on' : '', title: w.level,
    onclick: () => pickWater(w.level),
  }, tr(w.name), w.overridden ? h('small', { class: 'sub', text: ' · ' + t('admin.cafe.overridden') }) : null)));

  const aside = [
    ib(t('admin.cafe.title'), t('admin.cafe.period_help'), bullets([
      t('admin.cafe.help'),
      t('admin.cafe.refresh_help'),
    ])),
  ];

  return [
    head,
    work([
      h2s(tr(data.name || data.water)),
      seg,
      h('div', { style: { display: 'flex', gap: '8px', alignItems: 'center', flexWrap: 'wrap', margin: '0 0 10px' } },
        btn(t('admin.cafe.save'), save, 'primary'),
        btn(t('admin.cafe.refresh'), refresh, 'ghost'),
        btn(t('admin.cafe.reset'), reset, 'ghost'),
        h('span', { style: { flex: '1 1 auto' } }), status),
      h('div', { class: 'tbl', style: { maxHeight: 'calc(100vh - 330px)', overflow: 'auto' } }, h('table', {},
        h('thead', {}, h('tr', {},
          h('th', { class: 'num', text: t('admin.cafe.slot') }),
          h('th', { text: t('admin.cafe.fish') }),
          h('th', { class: 'num', text: t('admin.cafe.weight') }),
          h('th', { class: 'num', text: t('admin.cafe.qty') }),
          h('th', { class: 'num', text: t('admin.cafe.reward') }),
          h('th', { class: 'num', text: t('admin.cafe.period') }))), tbody)),
    ], aside),
  ];
}
