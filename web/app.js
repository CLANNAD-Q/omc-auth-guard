'use strict';

const base = '/v0/management/plugins/omc-auth-guard/';
const app = document.getElementById('app');
const state = { scan: null, isolated: [], selected: new Set(), showIgnored: false, busy: false, message: '', error: false, confirm: null };

const kindLabel = { hidden_state: '隐藏状态文件', no_type: '缺少 type 字段', nested_dir: '子目录内的 JSON' };
const timeFormat = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', dateStyle: 'short', timeStyle: 'short' });

// Follow the host console's theme when it is reachable; otherwise use the system scheme.
function followAppearance() {
  const root = document.documentElement;
  const parents = [];
  try {
    let frame = window;
    while (frame.parent !== frame && parents.length < 8) {
      frame = frame.parent;
      if (frame.document.documentElement) parents.push(frame.document.documentElement);
    }
  } catch { /* Cross-origin host: keep the defaults. */ }
  const names = ['--font-ui', '--font-mono', '--bg', '--surface', '--fg', '--fg-2', '--muted', '--border-soft', '--accent', '--warn', '--danger', '--success', '--hover'];
  const media = matchMedia('(prefers-color-scheme: dark)');
  const modeOf = el => ({ light: 'light', white: 'light', dark: 'dark' })[el.dataset.themeMode || el.dataset.theme || ''];
  function sync() {
    const mode = parents.map(modeOf).find(Boolean) || (media.matches ? 'dark' : 'light');
    root.dataset.theme = mode;
    const source = parents.find(el => el.ownerDocument.defaultView?.getComputedStyle(el).getPropertyValue('--bg').trim());
    const style = source?.ownerDocument.defaultView?.getComputedStyle(source);
    for (const name of names) {
      const value = style?.getPropertyValue(name).trim();
      if (value) root.style.setProperty(name, value);
      else root.style.removeProperty(name);
    }
  }
  const observer = new MutationObserver(sync);
  for (const el of parents) observer.observe(el, { attributes: true, attributeFilter: ['class', 'style', 'data-theme', 'data-theme-mode'] });
  media.addEventListener('change', sync);
  sync();
}

function h(tag, props, ...kids) {
  const el = document.createElement(tag);
  for (const [key, value] of Object.entries(props || {})) {
    if (value == null || value === false) continue;
    if (key === 'class') el.className = value;
    else if (key.startsWith('on')) el.addEventListener(key.slice(2), value);
    else if (key === 'checked' || key === 'disabled') el[key] = Boolean(value);
    else el.setAttribute(key, value === true ? '' : value);
  }
  for (const kid of kids.flat()) if (kid != null && kid !== false) el.append(kid.nodeType ? kid : String(kid));
  return el;
}

async function api(path, body) {
  const res = await fetch(base + path, {
    method: body ? 'POST' : 'GET',
    headers: body ? { 'Content-Type': 'application/json' } : {},
    body: body ? JSON.stringify(body) : undefined,
    credentials: 'same-origin',
    cache: 'no-store',
  });
  if (res.status === 401 || res.status === 403) throw new Error('请先登录 Oh My CPA，再从侧栏打开凭证卫士。');
  const data = await res.json().catch(() => null);
  if (!res.ok || !data) throw new Error((data && data.error) || `请求失败（HTTP ${res.status}）`);
  return data;
}

function size(bytes) {
  if (!bytes) return '—';
  return bytes < 1024 ? `${bytes} B` : `${(bytes / 1024).toFixed(1)} KiB`;
}

function say(message, error = false) {
  state.message = message;
  state.error = error;
}

async function refresh() {
  const [scan, list] = await Promise.all([api('scan'), api('isolated')]);
  state.scan = scan;
  state.isolated = list.items;
  const live = new Set(scan.findings.filter(f => f.can_isolate).map(f => f.id));
  state.selected = new Set([...state.selected].filter(id => live.has(id)));
}

async function run(task, success) {
  state.busy = true;
  state.confirm = null;
  render();
  try {
    const result = await task();
    await refresh();
    say(typeof success === 'function' ? success(result) : success);
  } catch (e) {
    say(e instanceof Error ? e.message : '操作失败', true);
  } finally {
    state.busy = false;
    render();
  }
}

function ask(text, action) {
  state.confirm = { text, action };
  render();
}

function render() {
  const scan = state.scan;
  const findings = scan ? scan.findings.filter(f => state.showIgnored || !f.ignored) : [];
  const open = scan ? scan.findings.filter(f => !f.ignored).length : 0;
  const isolatable = findings.filter(f => f.can_isolate);
  const picked = [...state.selected];

  const head = h('div', { class: 'head' },
    h('div', null, h('h1', null, '凭证卫士'), h('div', { class: 'sub' }, '找出认证目录里被 CPA 误当成账号的文件，安全地隔离出去')),
    h('button', { class: 'primary', disabled: state.busy, onclick: () => run(async () => {}, '已重新扫描') }, state.busy ? '处理中…' : '重新扫描'));

  const cards = scan ? h('div', { class: 'cards' },
    h('div', { class: 'card' }, h('span', { class: 'label' }, '认证目录'), h('strong', { class: 'value' }, `${scan.valid} 个有效凭证`), h('span', { class: 'note' }, scan.auth_dir)),
    h('div', { class: `card ${open ? 'warn' : 'ok'}` }, h('span', { class: 'label' }, '可疑条目'), h('strong', { class: 'value' }, open), h('span', { class: 'note' }, open ? '会在「OAuth 管理」里显示成 Unknown 等分类' : '目录很干净')),
    h('div', { class: 'card' }, h('span', { class: 'label' }, '已隔离'), h('strong', { class: 'value' }, state.isolated.length), h('span', { class: 'note' }, scan.data_dir))) : null;

  const confirm = state.confirm ? h('div', { class: 'confirm', role: 'alertdialog' },
    h('span', null, state.confirm.text),
    h('button', { class: 'primary', onclick: state.confirm.action }, '确认'),
    h('button', { onclick: () => { state.confirm = null; render(); } }, '取消')) : null;

  const findingRows = findings.map(f => h('tr', { class: f.ignored ? 'ignored' : '' },
    h('td', null, f.can_isolate ? h('input', {
      type: 'checkbox', 'aria-label': `选择 ${f.name}`, checked: state.selected.has(f.id), disabled: state.busy,
      onchange: e => { if (e.target.checked) state.selected.add(f.id); else state.selected.delete(f.id); render(); },
    }) : null),
    h('td', { class: 'name' }, f.name, f.kind === 'nested_dir' ? ` （${f.count} 个 JSON）` : ''),
    h('td', null, h('span', { class: `tag ${f.kind === 'nested_dir' ? 'warn' : ''}` }, kindLabel[f.kind] || f.kind)),
    h('td', { class: 'num' }, size(f.size)),
    h('td', { class: 'num' }, timeFormat.format(new Date(f.mod_time))),
    h('td', null, f.reason, h('div', { class: 'hint' }, f.hint)),
    h('td', null, f.ignored ? h('button', { disabled: state.busy, onclick: () => run(() => api('ignore', { ids: [f.id], ignore: false }), '已取消忽略') }, '取消忽略') : null)));

  const findingsPanel = h('section', { class: 'panel' },
    h('div', { class: 'panel-head' }, h('h2', null, `可疑条目（${findings.length}）`),
      h('div', { class: 'actions' },
        h('label', { class: 'check' }, h('input', { type: 'checkbox', checked: state.showIgnored, onchange: e => { state.showIgnored = e.target.checked; render(); } }), '显示已忽略'),
        h('button', { disabled: state.busy || !isolatable.length, onclick: () => { state.selected = new Set(isolatable.map(f => f.id)); render(); } }, '全选可隔离'),
        h('button', { disabled: state.busy || !picked.length, onclick: () => run(() => api('ignore', { ids: picked, ignore: true }), `已忽略 ${picked.length} 项`) }, '忽略所选'),
        h('button', { class: 'primary', disabled: state.busy || !picked.length, onclick: () => ask(`把 ${picked.length} 个文件移出认证目录？内容不会被删除，可随时恢复。`,
          () => run(() => api('isolate', { ids: picked, confirm: true }), r => r.failed && r.failed.length ? `已隔离 ${r.isolated} 个，${r.failed.length} 个失败：${r.failed[0].error}` : `已隔离 ${r.isolated} 个文件`)) }, '隔离所选'))),
    confirm,
    findings.length ? h('div', { style: 'overflow-x:auto' }, h('table', null,
      h('thead', null, h('tr', null, h('th'), h('th', null, '名称'), h('th', null, '类型'), h('th', null, '大小'), h('th', null, '修改时间'), h('th', null, '说明'), h('th'))),
      h('tbody', null, findingRows))) : h('div', { class: 'empty' }, scan ? '没有发现可疑条目 🎉' : '正在扫描…'),
    scan && scan.truncated ? h('div', { class: 'hint' }, '部分子目录文件过多，计数已截断。') : null);

  const isolatedRows = state.isolated.map(item => h('tr', null,
    h('td', { class: 'name' }, item.original),
    h('td', null, h('span', { class: 'tag' }, kindLabel[item.kind] || item.kind)),
    h('td', { class: 'num' }, size(item.size)),
    h('td', { class: 'num' }, timeFormat.format(new Date(item.at))),
    h('td', null, h('span', { class: 'actions' },
      h('button', { disabled: state.busy, onclick: () => run(() => api('restore', { id: item.id }), `已恢复 ${item.original}`) }, '恢复'),
      h('button', { class: 'danger', disabled: state.busy, onclick: () => ask(`永久删除 ${item.original}？此操作无法撤销。`,
        () => run(() => api('purge', { id: item.id, confirm: true }), `已永久删除 ${item.original}`)) }, '永久删除')))));

  const isolatedPanel = h('section', { class: 'panel' },
    h('h2', null, `隔离区（${state.isolated.length}）`),
    state.isolated.length ? h('div', { style: 'overflow-x:auto' }, h('table', null,
      h('thead', null, h('tr', null, h('th', null, '原文件名'), h('th', null, '类型'), h('th', null, '大小'), h('th', null, '隔离时间'), h('th'))),
      h('tbody', null, isolatedRows))) : h('div', { class: 'empty' }, '隔离区是空的'));

  app.replaceChildren(...[head, state.message ? h('div', { class: `msg ${state.error ? 'error' : ''}`, role: 'status' }, state.message) : null, cards, findingsPanel, isolatedPanel].filter(Boolean));
}

followAppearance();
render();
run(async () => {}, '');
