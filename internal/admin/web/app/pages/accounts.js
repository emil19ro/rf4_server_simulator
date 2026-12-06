// 玩家账号管理组件与弹窗（已融合到「玩家管理」工作台）。
//
// 职责：
//   1. 导出美化后的「创建玩家账号」「重设密码」弹窗与停用/删除操作，供玩家管理页多入口复用；
//   2. 导出 accountsTab()，在玩家管理页的「玩家账号」二级页签中渲染账号列表与操作指南；
//   3. 默认导出保留 #accounts 路由兼容，自动跳转到 #players/accounts。
import { t } from '../i18n.js';
import {
  h, apiList, post, icon, toast, errText, work, ib, h2s, hint, bullets, callout,
  badge, empty, btn, searchBox, confirmDialog, dialog, relTime, replaceHash, render, navigate,
} from '../core.js';

const USERNAME_RE = /^[A-Za-z0-9_]{3,20}$/;
const STATUS_NAME = () => ({
  active: t('admin.accounts.status_active'),
  disabled: t('admin.accounts.status_disabled'),
});
const STATUS_KIND = { active: 'ok', disabled: 'bad' };

// 生成易读且强度足够的随机密码（避开易混淆字符 0/O/1/l/I）。
function generatePassword(len = 12) {
  const upper = 'ABCDEFGHJKLMNPQRSTUVWXYZ';
  const lower = 'abcdefghijkmnpqrstuvwxyz';
  const digits = '23456789';
  const all = upper + lower + digits;
  const pick = (pool) => {
    if (typeof crypto !== 'undefined' && crypto.getRandomValues) {
      const buf = new Uint32Array(1);
      crypto.getRandomValues(buf);
      return pool[buf[0] % pool.length];
    }
    return pool[Math.floor(Math.random() * pool.length)];
  };
  const chars = [pick(upper), pick(lower), pick(digits)];
  while (chars.length < len) chars.push(pick(all));
  for (let i = chars.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1));
    [chars[i], chars[j]] = [chars[j], chars[i]];
  }
  return chars.join('');
}

function passwordScore(pw) {
  if (!pw || pw.length < 6) return 0;
  let score = 1;
  if (pw.length >= 8) score++;
  if (/[A-Z]/.test(pw) && /[a-z]/.test(pw) && /\d/.test(pw)) score++;
  else if (pw.length >= 12 || /[^A-Za-z0-9]/.test(pw)) score++;
  return Math.min(score, 3);
}

function buildPasswordControl({ placeholder, autocomplete = 'new-password', onInput }) {
  const input = h('input', {
    class: 'input acct-input',
    type: 'password',
    maxlength: '64',
    placeholder,
    autocomplete,
  });
  let visible = false;
  const toggleBtn = h('button', {
    type: 'button',
    class: 'acct-icon-btn',
    title: t('admin.accounts.show_password'),
    'aria-label': t('admin.accounts.show_password'),
    'aria-pressed': 'false',
    onclick: () => {
      visible = !visible;
      input.type = visible ? 'text' : 'password';
      const label = visible ? t('admin.accounts.hide_password') : t('admin.accounts.show_password');
      toggleBtn.title = label;
      toggleBtn.setAttribute('aria-label', label);
      toggleBtn.setAttribute('aria-pressed', String(visible));
      toggleBtn.replaceChildren(icon(visible ? 'eyeOff' : 'eye', 16));
    },
  }, icon('eye', 16));

  const bars = [h('span'), h('span'), h('span')];
  const strengthText = h('span', { class: 'acct-strength-text', text: t('admin.accounts.rule_password_short') });
  const strengthWrap = h('div', { class: 'acct-strength-row' },
    h('div', { class: 'acct-strength', dataset: { level: '0' } }, ...bars),
    strengthText);

  const syncStrength = () => {
    const val = input.value;
    const score = passwordScore(val);
    const barBox = strengthWrap.firstChild;
    barBox.dataset.level = String(score);
    if (!val) {
      strengthText.textContent = t('admin.accounts.rule_password_short');
      strengthText.dataset.state = '';
    } else if (score === 0) {
      strengthText.textContent = t('admin.accounts.rule_password_short');
      strengthText.dataset.state = 'bad';
    } else if (score < 3) {
      strengthText.textContent = t('admin.accounts.rule_password_ok');
      strengthText.dataset.state = 'ok';
    } else {
      strengthText.textContent = t('admin.accounts.rule_password_strong');
      strengthText.dataset.state = 'strong';
    }
    onInput?.(val);
  };
  input.addEventListener('input', syncStrength);

  const reveal = () => {
    if (!visible) toggleBtn.click();
    syncStrength();
  };

  return {
    input,
    wrap: h('div', { class: 'acct-pass-wrap' }, input, toggleBtn),
    strengthWrap,
    syncStrength,
    reveal,
  };
}

async function copyText(text) {
  if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
    await navigator.clipboard.writeText(text);
    return;
  }
  const ta = h('textarea', {
    style: { position: 'fixed', left: '-9999px', top: '0', opacity: '0' },
  });
  ta.value = text;
  document.body.append(ta);
  ta.select();
  const ok = document.execCommand && document.execCommand('copy');
  ta.remove();
  if (!ok) throw new Error('copy failed');
}

function attachHeadIcon(box, iconName, extraClass = '') {
  const head = box?.querySelector('.dialog-head');
  if (!head) return null;
  let badgeIcon = head.querySelector('.acct-head-icon');
  if (!badgeIcon) {
    badgeIcon = h('div', { class: 'acct-head-icon ' + extraClass, 'aria-hidden': 'true' }, icon(iconName, 20));
    head.prepend(badgeIcon);
  } else {
    badgeIcon.className = 'acct-head-icon ' + extraClass;
    badgeIcon.replaceChildren(icon(iconName, 20));
  }
  return badgeIcon;
}

function bindEnterSubmit(container, fn) {
  container.addEventListener('keydown', (e) => {
    if (e.key !== 'Enter' && e.keyCode !== 13) return;
    if (e.isComposing || e.keyCode === 229) return;
    if (e.target && e.target.tagName === 'BUTTON') return;
    e.preventDefault();
    e.stopPropagation();
    fn();
  });
}

// 美化后的「创建玩家账号」弹窗：创建后自动关联新档案并展示凭证回执。
export function openCreateAccountDialog({ onCreated, onManageProfile } = {}) {
  const errBox = h('div', { class: 'acct-error', role: 'alert', hidden: true });
  const clearError = () => { errBox.hidden = true; errBox.textContent = ''; };
  const showError = (msg) => { errBox.hidden = false; errBox.textContent = msg; };

  const userStatus = h('span', { class: 'acct-status', text: t('admin.accounts.rule_username') });
  const username = h('input', {
    class: 'input acct-input',
    maxlength: '20',
    placeholder: t('admin.accounts.username_placeholder'),
    autocomplete: 'off',
  });
  username.addEventListener('input', () => {
    clearError();
    const val = username.value.trim();
    if (!val) {
      userStatus.textContent = t('admin.accounts.rule_username');
      userStatus.dataset.state = '';
      username.removeAttribute('aria-invalid');
    } else if (USERNAME_RE.test(val)) {
      userStatus.textContent = t('admin.accounts.rule_username_ok');
      userStatus.dataset.state = 'ok';
      username.setAttribute('aria-invalid', 'false');
    } else {
      userStatus.textContent = t('admin.accounts.rule_username');
      userStatus.dataset.state = 'bad';
      username.setAttribute('aria-invalid', 'true');
    }
  });

  const pwCtrl = buildPasswordControl({
    placeholder: t('admin.accounts.password_placeholder'),
    onInput: () => {
      clearError();
      pwCtrl.input.removeAttribute('aria-invalid');
    },
  });
  const genBtn = h('button', {
    type: 'button',
    class: 'acct-gen-btn',
    onclick: () => {
      pwCtrl.input.value = generatePassword(12);
      pwCtrl.reveal();
      clearError();
      pwCtrl.input.removeAttribute('aria-invalid');
    },
  }, icon('refresh', 13), h('span', { text: t('admin.accounts.generate_password') }));

  const nickname = h('input', {
    class: 'input acct-input',
    maxlength: '24',
    placeholder: t('admin.accounts.nickname_placeholder'),
    autocomplete: 'off',
  });
  const noteInput = h('input', {
    class: 'input acct-input',
    maxlength: '80',
    placeholder: t('admin.accounts.note_placeholder'),
    autocomplete: 'off',
  });

  const formEl = h('div', { class: 'acct-form' },
    errBox,
    h('div', { class: 'acct-field' },
      h('div', { class: 'acct-label-row' },
        h('span', { class: 'acct-label' }, t('admin.accounts.username'), h('span', { class: 'acct-tag', text: t('admin.accounts.required') })),
        userStatus),
      username),
    h('div', { class: 'acct-field' },
      h('div', { class: 'acct-label-row' },
        h('span', { class: 'acct-label' }, t('admin.accounts.password'), h('span', { class: 'acct-tag', text: t('admin.accounts.required') })),
        genBtn),
      pwCtrl.wrap,
      pwCtrl.strengthWrap),
    h('div', { class: 'acct-grid-2' },
      h('div', { class: 'acct-field' },
        h('div', { class: 'acct-label-row' },
          h('span', { class: 'acct-label' }, t('admin.accounts.nickname'), h('span', { class: 'acct-tag opt', text: t('admin.accounts.optional') }))),
        nickname),
      h('div', { class: 'acct-field' },
        h('div', { class: 'acct-label-row' },
          h('span', { class: 'acct-label' }, t('admin.accounts.note'), h('span', { class: 'acct-tag opt', text: t('admin.accounts.optional') }))),
        noteInput)),
    h('div', { class: 'acct-link-note' }, icon('info', 16), h('span', { text: t('admin.accounts.link_note') })));

  let ref = null;
  let busy = false;
  const submit = async () => {
    if (busy) return true;
    clearError();
    const uname = username.value.trim();
    const pw = pwCtrl.input.value;
    const nick = nickname.value.trim();
    const note = noteInput.value.trim();

    if (!USERNAME_RE.test(uname)) {
      username.setAttribute('aria-invalid', 'true');
      showError(t('admin.accounts.rule_username'));
      username.focus();
      return true;
    }
    if (pw.length < 6 || pw.length > 64) {
      pwCtrl.input.setAttribute('aria-invalid', 'true');
      showError(t('admin.accounts.rule_password_short'));
      pwCtrl.input.focus();
      return true;
    }

    busy = true;
    const footBtn = ref?.box?.querySelector('.dialog-foot .btn.primary');
    const origText = footBtn ? footBtn.textContent : t('admin.accounts.create');
    if (footBtn) {
      footBtn.disabled = true;
      footBtn.classList.add('is-loading');
      footBtn.setAttribute('aria-busy', 'true');
      footBtn.textContent = t('admin.accounts.creating');
    }
    try {
      const created = await post('/api/accounts', {
        username: uname,
        password: pw,
        nickname: nick,
        note,
      });
      toast(t('admin.accounts.created', { name: created.username, uid: created.userid }));
      onCreated?.(created);
      showSuccessReceipt(created, pw);
    } catch (e) {
      showError(errText(e));
    } finally {
      busy = false;
      if (footBtn && footBtn.isConnected) {
        footBtn.disabled = false;
        footBtn.classList.remove('is-loading');
        footBtn.removeAttribute('aria-busy');
        footBtn.textContent = origText;
      }
    }
    return true;
  };

  function showSuccessReceipt(created, plainPassword) {
    if (!ref?.box) return;
    attachHeadIcon(ref.box, 'check', 'ok');
    const h3 = ref.box.querySelector('.dialog-head h3');
    const desc = ref.box.querySelector('.dialog-head p');
    if (h3) h3.textContent = t('admin.accounts.success_title');
    if (desc) desc.textContent = t('admin.accounts.success_desc');

    let shown = false;
    const pwVal = h('code', { class: 'mono', text: '••••••••' });
    const eyeToggle = h('button', {
      type: 'button',
      class: 'acct-icon-btn inline',
      title: t('admin.accounts.show_password'),
      'aria-label': t('admin.accounts.show_password'),
      onclick: () => {
        shown = !shown;
        pwVal.textContent = shown ? plainPassword : '••••••••';
        eyeToggle.replaceChildren(icon(shown ? 'eyeOff' : 'eye', 14));
      },
    }, icon('eye', 14));

    const profileText = created.has_profile
      ? t('admin.accounts.profile_level', { name: created.profile_name || created.username, level: created.profile_level || 1 })
      : t('admin.accounts.profile_missing');

    const bodyEl = ref.box.querySelector('.dialog-body');
    if (bodyEl) {
      bodyEl.replaceChildren(h('div', { class: 'acct-success' },
        h('div', { class: 'acct-cred-card' },
          h('div', { class: 'acct-cred-row' }, h('span', { text: t('admin.accounts.uid') }), h('code', { class: 'mono', text: String(created.userid) })),
          h('div', { class: 'acct-cred-row' }, h('span', { text: t('admin.accounts.username') }), h('b', { text: created.username })),
          h('div', { class: 'acct-cred-row' }, h('span', { text: t('admin.accounts.password') }), h('span', { class: 'acct-cred-pw' }, pwVal, eyeToggle)),
          h('div', { class: 'acct-cred-row' }, h('span', { text: t('admin.accounts.profile') }), badge(profileText, created.has_profile ? 'ok' : 'warn')))));
    }

    const footEl = ref.box.querySelector('.dialog-foot');
    if (footEl) {
      const copyBtn = h('button', {
        type: 'button',
        class: 'btn ghost',
        onclick: async () => {
          const payload = `${t('admin.accounts.uid')}: ${created.userid}\n${t('admin.accounts.username')}: ${created.username}\n${t('admin.accounts.password')}: ${plainPassword}`;
          try {
            await copyText(payload);
            copyBtn.replaceChildren(icon('check', 15), t('admin.accounts.copied'));
            toast(t('admin.accounts.copied'));
          } catch (e) {
            toast(t('admin.accounts.copy_failed'), 'bad');
          }
        },
      }, icon('copy', 15), t('admin.accounts.copy_credentials'));
      const doneBtn = btn(t('admin.accounts.done'), () => ref.close(), 'ghost');
      const manageBtn = btn(t('admin.accounts.manage_profile'), () => {
        ref.close();
        if (onManageProfile) onManageProfile(created);
        else navigate('players', created.userid, 'profile');
      }, 'primary');
      footEl.replaceChildren(copyBtn, doneBtn, manageBtn);
    }
  }

  bindEnterSubmit(formEl, () => {
    const primary = ref?.box?.querySelector('.dialog-foot .btn.primary');
    if (primary && !primary.disabled) primary.click();
    else submit();
  });

  ref = dialog({
    title: t('admin.accounts.create_title'),
    desc: t('admin.accounts.create_hint'),
    size: 'account-dialog',
    body: formEl,
    actions: [
      { label: t('admin.shell.cancel'), kind: 'ghost' },
      { label: t('admin.accounts.create'), kind: 'primary', onClick: () => submit() },
    ],
  });
  attachHeadIcon(ref.box, 'userPlus');
  return ref;
}

// 美化后的「重设密码」弹窗。
export function openResetPasswordDialog(account, { onUpdated } = {}) {
  const errBox = h('div', { class: 'acct-error', role: 'alert', hidden: true });
  const clearError = () => { errBox.hidden = true; errBox.textContent = ''; };
  const showError = (msg) => { errBox.hidden = false; errBox.textContent = msg; };

  const pwCtrl = buildPasswordControl({
    placeholder: t('admin.accounts.new_password_placeholder'),
    onInput: () => {
      clearError();
      pwCtrl.input.removeAttribute('aria-invalid');
    },
  });
  const genBtn = h('button', {
    type: 'button',
    class: 'acct-gen-btn',
    onclick: () => {
      pwCtrl.input.value = generatePassword(12);
      pwCtrl.reveal();
      clearError();
      pwCtrl.input.removeAttribute('aria-invalid');
    },
  }, icon('refresh', 13), h('span', { text: t('admin.accounts.generate_password') }));

  const formEl = h('div', { class: 'acct-form' },
    errBox,
    h('div', { class: 'acct-field' },
      h('div', { class: 'acct-label-row' },
        h('span', { class: 'acct-label' }, t('admin.accounts.password'), h('span', { class: 'acct-tag', text: t('admin.accounts.required') })),
        genBtn),
      pwCtrl.wrap,
      pwCtrl.strengthWrap));

  let ref = null;
  let busy = false;
  const submit = async () => {
    if (busy) return true;
    clearError();
    const pw = pwCtrl.input.value;
    if (pw.length < 6 || pw.length > 64) {
      pwCtrl.input.setAttribute('aria-invalid', 'true');
      showError(t('admin.accounts.rule_password_short'));
      pwCtrl.input.focus();
      return true;
    }
    busy = true;
    const footBtn = ref?.box?.querySelector('.dialog-foot .btn.primary');
    const origText = footBtn ? footBtn.textContent : t('admin.accounts.save');
    if (footBtn) {
      footBtn.disabled = true;
      footBtn.classList.add('is-loading');
      footBtn.setAttribute('aria-busy', 'true');
      footBtn.textContent = t('admin.accounts.saving');
    }
    try {
      const updated = await post('/api/accounts/update', { userid: account.userid, password: pw });
      toast(t('admin.accounts.reset_done', { name: account.username }));
      onUpdated?.(updated);
      ref?.close();
    } catch (e) {
      showError(errText(e));
    } finally {
      busy = false;
      if (footBtn && footBtn.isConnected) {
        footBtn.disabled = false;
        footBtn.classList.remove('is-loading');
        footBtn.removeAttribute('aria-busy');
        footBtn.textContent = origText;
      }
    }
    return true;
  };

  bindEnterSubmit(formEl, () => {
    const primary = ref?.box?.querySelector('.dialog-foot .btn.primary');
    if (primary && !primary.disabled) primary.click();
    else submit();
  });

  ref = dialog({
    title: t('admin.accounts.reset_title', { name: account.username }),
    desc: t('admin.accounts.reset_hint'),
    size: 'account-dialog',
    body: formEl,
    actions: [
      { label: t('admin.shell.cancel'), kind: 'ghost' },
      { label: t('admin.accounts.save'), kind: 'primary', onClick: () => submit() },
    ],
  });
  attachHeadIcon(ref.box, 'key');
  return ref;
}

export async function toggleAccountStatus(account, { onUpdated } = {}) {
  const next = account.status === 'active' ? 'disabled' : 'active';
  try {
    const updated = await post('/api/accounts/update', { userid: account.userid, status: next });
    toast(next === 'disabled'
      ? t('admin.accounts.disabled_done', { name: account.username })
      : t('admin.accounts.enabled_done', { name: account.username }));
    onUpdated?.(updated);
    return updated;
  } catch (e) {
    toast(errText(e), 'bad');
    return null;
  }
}

export async function deleteAccountWithConfirm(account, { onDeleted } = {}) {
  const confirmed = await confirmDialog({
    title: t('admin.accounts.delete_title'),
    desc: t('admin.accounts.delete_message', { name: account.username, uid: account.userid }),
    confirm: t('admin.accounts.delete'),
    danger: true,
  });
  if (!confirmed) return false;
  try {
    await post('/api/accounts/delete', { userid: account.userid });
    toast(t('admin.accounts.deleted', { name: account.username }));
    onDeleted?.(account);
    return true;
  } catch (e) {
    toast(errText(e), 'bad');
    return false;
  }
}

// 玩家管理页内的「玩家账号」二级页签：返回 work([主栏], [侧栏])。
export async function accountsTab({ onOpenPlayer, onChanged } = {}) {
  let list = [];
  let error = '';
  let q = '';
  const load = async () => {
    try {
      list = await apiList('/api/accounts');
      error = '';
    } catch (e) {
      error = errText(e);
    }
  };
  await load();

  const tbody = h('tbody');
  const count = h('span', { class: 'muted small' });
  const refresh = async () => {
    await load();
    draw();
    onChanged?.();
  };

  const draw = () => {
    const rows = list.filter((a) => {
      if (!q) return true;
      return [a.username, a.note, a.profile_name, a.created_by, String(a.userid)]
        .filter(Boolean)
        .join(' ')
        .toLowerCase()
        .includes(q);
    });
    count.textContent = t('admin.accounts.count', { v0: rows.length });
    tbody.replaceChildren(...(rows.length ? rows.map((a) => {
      const profileCell = a.has_profile
        ? h('button', {
            type: 'button',
            class: 'acct-profile-link',
            onclick: () => (onOpenPlayer ? onOpenPlayer(a.userid) : navigate('players', a.userid, 'profile')),
          }, h('span', {
            text: t('admin.accounts.profile_level', {
              name: a.profile_name || a.username,
              level: a.profile_level || 1,
            }),
          }))
        : badge(t('admin.accounts.profile_missing'), 'warn');

      return h('tr', {},
        h('td', { class: 'mono small' }, String(a.userid)),
        h('td', {}, h('b', { text: a.username }), a.note ? h('span', { class: 'sub', text: a.note }) : null),
        h('td', {}, badge((STATUS_NAME()[a.status] || a.status), STATUS_KIND[a.status] || 'warn')),
        h('td', {}, profileCell),
        h('td', { class: 'muted small' },
          h('span', { text: relTime(a.created_ts) }),
          a.created_by ? h('span', { class: 'sub', text: a.created_by }) : null),
        h('td', { class: 'nowrap' },
          a.has_profile
            ? btn(t('admin.accounts.view_profile'), () => (onOpenPlayer ? onOpenPlayer(a.userid) : navigate('players', a.userid, 'profile')), 'ghost small')
            : null,
          btn(t('admin.accounts.reset_password'), () => openResetPasswordDialog(a, { onUpdated: refresh }), 'ghost small'),
          btn(a.status === 'active' ? t('admin.accounts.disable') : t('admin.accounts.enable'),
            () => toggleAccountStatus(a, { onUpdated: refresh }), 'ghost small'),
          btn(t('admin.accounts.delete'), () => deleteAccountWithConfirm(a, { onDeleted: refresh }), 'danger small')));
    }) : [h('tr', {}, h('td', { colspan: 6 }, empty(error || t('admin.accounts.none'))))]));
  };

  draw();
  const aside = [
    ib(t('admin.accounts.how_title'), null, bullets([
      t('admin.accounts.how_1'),
      t('admin.accounts.how_2'),
      t('admin.accounts.how_3'),
    ])),
    ib(t('admin.accounts.boundary_title'), null, [
      callout('info', t('admin.accounts.boundary_text')),
      hint(t('admin.accounts.boundary_hint')),
    ]),
  ];

  return work([
    h2s(t('admin.accounts.list_title')),
    hint(t('admin.accounts.list_hint')),
    h('div', { class: 'acct-toolbar' },
      btn(t('admin.accounts.create'), () => openCreateAccountDialog({
        onCreated: refresh,
        onManageProfile: (created) => (onOpenPlayer ? onOpenPlayer(created.userid) : navigate('players', created.userid, 'profile')),
      }), 'primary', { icon: 'plus' }),
      h('div', { class: 'acct-toolbar-search' },
        searchBox(t('admin.accounts.search_placeholder'), (v) => { q = v.toLowerCase(); draw(); })),
      h('span', { class: 'spacer' }),
      count),
    h('div', { class: 'tbl', style: { maxHeight: 'calc(100vh - 330px)', overflow: 'auto' } }, h('table', {},
      h('thead', {}, h('tr', {},
        h('th', { text: t('admin.accounts.uid') }),
        h('th', { text: t('admin.accounts.username') }),
        h('th', { text: t('admin.accounts.status') }),
        h('th', { text: t('admin.accounts.profile') }),
        h('th', { text: t('admin.accounts.created') }),
        h('th', { text: t('admin.accounts.actions') }))),
      tbody)),
  ], aside);
}

// 兼容旧书签 #accounts：重定向到玩家管理页的「玩家账号」页签。
export default async function accounts() {
  replaceHash('#players/accounts');
  render();
  return [];
}
