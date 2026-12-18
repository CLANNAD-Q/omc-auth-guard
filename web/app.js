'use strict';

const base = '/v0/management/plugins/omc-auth-guard/';
const app = document.getElementById('app');
const TAB_KEY = 'omc-auth-guard.tab';
const state = {
  scan: null,
  isolated: [],
  selected: new Set(),
  showIgnored: false,
  busy: false,
  message: '',
  error: false,
  confirm: null,
  tab: readTab(),
  kindFilter: 'all',
  query: '',
  composing: false,
  focusSearch: false,
};

const kindLabel = { hidden_state: '隐藏状态文件', no_type: '缺少 type 字段', nested_dir: '子目录内的 JSON' };
const kindShort = { hidden_state: '隐藏状态', no_type: '缺少 type', nested_dir: '子目录' };
const kindTone = { hidden_state: 'warn', no_type: 'warn', nested_dir: 'neutral' };
const kindIcon = { hidden_state: 'file', no_type: 'alert', nested_dir: 'folder' };
const kindOrder = ['hidden_state', 'no_type', 'nested_dir'];
const timeFormat = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', dateStyle: 'short', timeStyle: 'short' });

function readTab() {
  try {
    const value = sessionStorage.getItem(TAB_KEY);
    return value === 'isolated' ? 'isolated' : 'findings';
  } catch {
    return 'findings';
  }
}

const ICON_PATHS = {
  refresh: '<path d="M21 12a9 9 0 0 1-15.5 6.2M3 12a9 9 0 0 1 15.5-6.2M21 3v6h-6M3 21v-6h6"/>',
  close: '<path d="M18 6 6 18M6 6l12 12"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>',
  archive: '<rect x="3" y="4" width="18" height="4" rx="1"/><path d="M5 8v11a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8M10 12h4"/>',
  file: '<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5"/>',
  folder: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
  alert: '<path d="M12 3 2 20h20L12 3z"/><path d="M12 10v4M12 17h.01"/>',
  check: '<path d="M20 6 9 17l-5-5"/>',
  spinner: '<path d="M12 3a9 9 0 1 0 9 9"/>',
};

function icon(name, className = 'size-3.5') {
  const el = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  el.setAttribute('viewBox', '0 0 24 24');
  el.setAttribute('fill', 'none');
  el.setAttribute('stroke', 'currentColor');
  el.setAttribute('stroke-width', '2');
  el.setAttribute('stroke-linecap', 'round');
  el.setAttribute('stroke-linejoin', 'round');
  el.setAttribute('aria-hidden', 'true');
  el.setAttribute('data-icon', '');
  el.setAttribute('class', className + (name === 'spinner' ? ' animate-spin' : ''));
  el.innerHTML = ICON_PATHS[name] || '';
  return el;
}

const TOKENS = [
  '--font-ui', '--font-mono', '--bg', '--surface', '--canvas', '--elevated', '--fg', '--fg-2', '--muted', '--meta',
  '--border', '--border-soft', '--primary', '--primary-hover', '--primary-active', '--primary-on',
  '--accent', '--accent-hover', '--accent-active', '--accent-on', '--success', '--warn', '--danger',
  '--hover', '--hover-inset', '--thumb-bg', '--knob-bg', '--select-surface', '--shade',
  '--edge-share', '--lift-share', '--fine-share', '--series-1', '--series-2', '--series-3',
  '--series-4', '--series-5', '--series-6', '--series-track',
];
const THEME_MODES = new Map([['light', 'light'], ['white', 'light'], ['dark', 'dark']]);

// Mirror the host console's tokens, theme mode and fonts into this iframe.
function followAppearance() {
  const root = document.documentElement;
  const parents = [];
  try {
    let frame = window;
    while (frame.parent !== frame && parents.length < 8) {
      frame = frame.parent;
      const el = frame.document.documentElement;
      if (el) parents.push(el);
    }
  } catch { /* Cross-origin host: keep defaults. */ }
  const dark = matchMedia('(prefers-color-scheme: dark)');
  const motion = matchMedia('(prefers-reduced-motion: reduce)');
  const modeOf = el => THEME_MODES.get(el.dataset.themeMode ?? '') ?? THEME_MODES.get(el.dataset.theme ?? '');
  const fonts = new Set();

  function sync() {
    try {
      const source = parents.find(el => el.ownerDocument.defaultView?.getComputedStyle(el).getPropertyValue('--font-ui').trim());
      const mode = (source && modeOf(source)) ?? parents.map(modeOf).find(Boolean) ?? (dark.matches ? 'dark' : 'light');
      root.dataset.themeMode = mode;
      root.dataset.theme = mode;
      root.dataset.reducedMotion = String(source?.dataset.reducedMotion === 'true' || motion.matches);
      if (source?.dataset.fontPlatform) root.dataset.fontPlatform = source.dataset.fontPlatform;
      else if (/Win/.test(navigator.platform)) root.dataset.fontPlatform = 'windows';
      const style = source?.ownerDocument.defaultView?.getComputedStyle(source);
      for (const name of TOKENS) {
        const value = style?.getPropertyValue(name).trim();
        if (value) root.style.setProperty(name, value);
        else root.style.removeProperty(name);
      }
      const loaded = new Set();
      source?.ownerDocument.fonts.forEach(font => {
        try {
          if (!fonts.has(font)) document.fonts.add(font);
          loaded.add(font);
        } catch { /* Ignore fonts the host refuses to share. */ }
      });
      for (const font of fonts) if (!loaded.has(font)) document.fonts.delete(font);
      fonts.clear();
      for (const font of loaded) fonts.add(font);
    } catch { /* Keep the defaults. */ }
  }

  const observer = new MutationObserver(sync);
  for (const el of parents) {
    observer.observe(el, { attributes: true, attributeFilter: ['class', 'style', 'data-theme', 'data-theme-mode', 'data-font-platform', 'data-reduced-motion'] });
  }
  dark.addEventListener('change', sync);
  motion.addEventListener('change', sync);
  sync();
}

function h(tag, props, ...kids) {
  const el = document.createElement(tag);
  for (const [key, value] of Object.entries(props || {})) {
    if (value == null || value === false) continue;
    if (key === 'class') el.className = value;
    else if (key.startsWith('on')) el.addEventListener(key.slice(2), value);
    else if (key === 'checked' || key === 'disabled') el[key] = Boolean(value);
    else if (key === 'value') el.value = value;
    else el.setAttribute(key, value === true ? '' : value);
  }
  for (const kid of kids.flat()) if (kid != null && kid !== false) el.append(kid.nodeType ? kid : String(kid));
  return el;
}

const BTN_BASE = "group/button inline-flex items-center justify-center whitespace-nowrap border-0 font-medium select-none rounded-md transition-[background-color,color,box-shadow,opacity] cursor-pointer focus-visible:outline-none focus-visible:shadow-focus disabled:not-aria-busy:not-focus-visible:shadow-none disabled:not-aria-busy:cursor-not-allowed disabled:not-aria-busy:opacity-50 aria-disabled:not-aria-busy:not-focus-visible:shadow-none aria-disabled:not-aria-busy:cursor-not-allowed aria-disabled:not-aria-busy:opacity-50 aria-busy:cursor-progress [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg[data-icon]:not([class*='size-'])]:size-3.5 [&_[data-slot=button-icon]_svg:not([class*='size-'])]:size-3.5";
const BTN_VARIANTS = {
  primary: 'bg-primary bg-(image:--primary-sheen) text-primary-foreground hover:enabled:bg-primary-hover active:enabled:bg-primary-active shadow-primary',
  secondary: 'bg-secondary text-secondary-foreground hover:enabled:bg-secondary-hover active:enabled:bg-secondary-active shadow-control',
  ghost: 'bg-transparent text-foreground hover:enabled:bg-secondary active:enabled:bg-secondary-hover shadow-none',
  destructive: 'bg-destructive text-destructive-foreground hover:enabled:opacity-90 shadow-none',
  'destructive-secondary': 'bg-secondary text-secondary-foreground shadow-control hover:enabled:bg-danger-wash hover:enabled:text-danger-ink active:enabled:bg-danger-wash-active active:enabled:text-danger-ink focus-visible:text-danger-ink data-[popup-open]:bg-danger-wash data-[popup-open]:text-danger-ink',
  'destructive-ghost': 'bg-transparent text-danger hover:enabled:bg-[color-mix(in_srgb,var(--danger)_10%,transparent)] shadow-none',
};
const BTN_SIZES = {
  default: 'h-8 px-3 text-body gap-1.5 has-data-[icon=inline-end]:pr-2.5 has-data-[icon=inline-start]:pl-2.5',
  sm: 'h-7 px-2.5 text-body gap-1.5 has-data-[icon=inline-end]:pr-2 has-data-[icon=inline-start]:pl-2',
  'icon-sm': "size-7 p-0 gap-0 text-title [&_[data-slot=button-icon]_svg:not([class*='size-'])]:size-4",
};

function button(label, { variant = 'secondary', size = 'default', iconName, loading = false, disabled = false, onclick, className = '', title, ariaLabel } = {}) {
  const hasLabel = label != null && label !== '';
  const el = h('button', {
    type: 'button',
    'data-slot': 'button',
    'data-variant': variant,
    'data-size': size,
    'data-icon-only': hasLabel ? undefined : '',
    'aria-busy': loading ? 'true' : undefined,
    'aria-label': ariaLabel,
    title,
    disabled: disabled || loading,
    class: [BTN_BASE, BTN_VARIANTS[variant] || BTN_VARIANTS.secondary, BTN_SIZES[size] || BTN_SIZES.default, className].filter(Boolean).join(' '),
    onclick,
  });
  if (loading || iconName) {
    el.append(h('span', {
      'data-slot': 'button-icon',
      'data-icon': hasLabel ? 'inline-start' : undefined,
      class: 'inline-flex items-center justify-center shrink-0',
    }, icon(loading ? 'spinner' : iconName)));
  }
  if (hasLabel) el.append(label);
  return el;
}

function statusLabel(tone, text, { chip = false, small = true } = {}) {
  return h('span', { class: `status-label is-${tone}${chip ? ' is-chip' : ''}${small ? ' is-small' : ''}` },
    h('span', { class: 'status-label-pip', 'aria-hidden': 'true' }),
    h('span', { class: 'status-label-text' }, text));
}

// The console's Checkbox: a button carrying the checked state as a data
// attribute, so the snapshot's data-checked:* utilities style it.
function checkbox({ checked, disabled = false, ariaLabel, onchange }, ...label) {
  const box = h('button', {
    type: 'button',
    role: 'checkbox',
    'aria-checked': checked ? 'true' : 'false',
    'aria-label': ariaLabel,
    'aria-disabled': disabled ? 'true' : undefined,
    'data-slot': 'checkbox',
    'data-checked': checked ? '' : undefined,
    'data-disabled': disabled ? '' : undefined,
    disabled,
    class: 'peer inline-flex size-4 shrink-0 items-center justify-center rounded-sm border-0 bg-field text-primary-foreground shadow-well cursor-pointer transition-[background-color,box-shadow,color] hover:not-data-disabled:not-data-checked:not-data-indeterminate:bg-field-hover hover:not-data-disabled:not-data-checked:not-data-indeterminate:shadow-field-hover data-checked:bg-primary data-checked:shadow-none focus-visible:outline-none focus-visible:shadow-focus data-disabled:cursor-not-allowed data-disabled:opacity-50',
    onclick: () => onchange(!checked),
  });
  if (checked) box.append(h('span', { 'data-slot': 'checkbox-indicator', class: 'omc-mark-pop inline-flex items-center justify-center text-current' }, icon('check', 'size-3 stroke-[2.5]')));
  if (!label.length) return box;
  return h('label', { 'data-slot': 'checkbox-label', class: 'inline-flex items-center gap-2 text-body text-foreground select-none cursor-pointer' }, box, h('span', null, ...label));
}

function panel({ title, extra, className = '' } = {}, ...kids) {
  const hasHead = title != null || extra != null;
  return h('section', { 'data-slot': 'panel', class: `panel flex flex-col rounded-xl bg-card text-card-foreground shadow-edge ${className}`.trim() },
    hasHead ? h('div', { 'data-slot': 'panel-head', class: 'flex min-h-12 flex-wrap items-center justify-between gap-x-3 gap-y-2 border-b-[length:var(--hairline)] border-b-border-soft px-5 py-3 max-sm:px-4' },
      title != null ? h('div', { 'data-slot': 'panel-head-title', class: 'min-w-0 flex-1 text-body font-semibold text-foreground' }, title) : h('span'),
      extra != null ? h('div', { 'data-slot': 'panel-head-extra', class: 'min-w-0 max-w-full shrink-0' }, extra) : null) : null,
    h('div', { 'data-slot': 'panel-body', class: 'p-5 max-sm:p-4' }, ...kids));
}

function emptyState(title, description) {
  return h('div', { class: 'empty-state is-compact' },
    h('p', { class: 'empty-state-title' }, title),
    description ? h('p', { class: 'empty-state-description' }, description) : null);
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

function sizeText(bytes) {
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

function ask(text, action, danger = false) {
  state.confirm = { text, action, danger };
  render();
}

function syncTabThumb() {
  const list = app.querySelector('[data-slot="tabs-list"]');
  if (!list) return;
  const active = list.querySelector('[data-active]');
  if (!active || active.offsetWidth === 0) {
    list.removeAttribute('data-thumb');
    return;
  }
  const vars = [
    ['--thumb-x', `${active.offsetLeft}px`],
    ['--thumb-y', `${active.offsetTop}px`],
    ['--thumb-w', `${active.offsetWidth}px`],
    ['--thumb-h', `${active.offsetHeight}px`],
  ];
  if (list.hasAttribute('data-thumb') && vars.every(([name, value]) => list.style.getPropertyValue(name) === value)) return;
  list.setAttribute('data-thumb-snap', '');
  for (const [name, value] of vars) list.style.setProperty(name, value);
  list.setAttribute('data-thumb', '');
  void list.offsetWidth;
  list.removeAttribute('data-thumb-snap');
}

function meter(segments, label) {
  const total = segments.reduce((sum, seg) => sum + seg.value, 0);
  const kids = [];
  if (total > 0) {
    for (const seg of segments) {
      if (seg.value <= 0) continue;
      const el = h('span', { class: `bento-meter-seg is-${seg.tone}` });
      el.style.width = `${(seg.value / total * 100).toFixed(2)}%`;
      kids.push(el);
    }
  }
  return h('div', { class: 'bento-meter', role: 'img', 'aria-label': label }, kids);
}

function legendItem(tone, label, count) {
  return h('span', { class: 'bento-legend-item' },
    h('i', { class: `bento-dot is-${tone}`, 'aria-hidden': 'true' }),
    `${label} `, h('strong', null, count));
}

function overview() {
  const scan = state.scan;
  if (!scan) {
    return h('div', { class: 'overview-stats' },
      panel({ className: 'overview-balance bento-hero-card' }, h('span', { class: 'reading-label' }, '正在读取认证目录…')));
  }
  const all = scan.findings;
  const openList = all.filter(f => !f.ignored);
  const open = openList.length;
  const isolatableOpen = openList.filter(f => f.can_isolate).length;
  const nestedOpen = openList.filter(f => f.kind === 'nested_dir').length;
  const byKind = { hidden_state: 0, no_type: 0, nested_dir: 0 };
  for (const f of openList) if (byKind[f.kind] !== undefined) byKind[f.kind]++;
  const totalEntries = scan.valid + open;
  const clean = open === 0;

  const leftMeter = open > 0
    ? meter([
      { tone: 'accent', value: byKind.hidden_state },
      { tone: 'warn', value: byKind.no_type },
      { tone: 'muted', value: byKind.nested_dir },
    ].filter(seg => seg.value > 0), `可疑条目 ${open}：隐藏状态 ${byKind.hidden_state}，缺少 type ${byKind.no_type}，子目录 ${byKind.nested_dir}`)
    : meter([{ tone: 'success', value: Math.max(scan.valid, 1) }], '目录干净，没有可疑条目');

  const left = panel({ className: 'overview-balance bento-hero-card guard-hero' },
    h('div', { class: 'balance-hero-top' },
      h('span', { class: 'reading-label' }, '可疑条目'),
      h('span', { class: 'balance-pill' }, `可隔离 ${isolatableOpen} / ${open}`)),
    h('div', { class: 'balance-main-row' },
      h('div', { class: 'bento-hero-figure' },
        h('strong', { class: 'reading-value' }, open),
        h('span', { class: 'bento-hero-unit' }, '个可疑条目')),
      h('div', { class: 'balance-metrics' },
        h('span', { class: 'reading-label balance-pill' }, h('span', null, '有效凭证'), h('strong', null, scan.valid)),
        h('span', { class: 'reading-label balance-pill' }, h('span', null, '已隔离'), h('strong', null, state.isolated.length)))),
    leftMeter,
    h('div', { class: 'bento-legend' },
      legendItem('accent', '隐藏状态', byKind.hidden_state),
      legendItem('warn', '缺少 type', byKind.no_type),
      legendItem('muted', '子目录', byKind.nested_dir)));

  const status = clean ? ['success', '目录健康'] : ['warn', '发现可疑'];
  const rightMeter = meter([
    { tone: 'success', value: scan.valid },
    { tone: 'warn', value: isolatableOpen },
    { tone: 'muted', value: nestedOpen },
  ], `有效凭证 ${scan.valid}，可隔离 ${isolatableOpen}，子目录提示 ${nestedOpen}`);

  const filters = [['all', '全部', all.length], ...kindOrder.map(k => [k, kindShort[k], all.filter(f => f.kind === k).length])];
  const right = panel({ className: 'overview-pool-card bento-hero-card guard-hero' },
    h('div', { class: 'balance-hero-top' },
      h('span', { class: 'reading-label' }, '认证目录状态'),
      statusLabel(status[0], status[1])),
    h('div', { class: 'bento-hero-figure' },
      h('strong', { class: 'bento-pool-value' }, scan.valid),
      h('span', { class: 'bento-hero-unit' }, `/ ${totalEntries} 个条目为有效凭证`)),
    rightMeter,
    h('div', { class: 'bento-pool-foot' },
      h('div', { class: 'bento-site-pills', role: 'group', 'aria-label': '类型筛选' },
        ...filters.map(([key, label, count]) => h('button', {
          type: 'button',
          'aria-pressed': state.kindFilter === key ? 'true' : 'false',
          class: `bento-site-pill${state.kindFilter === key ? ' is-active' : ''}`,
          onclick: () => {
            state.kindFilter = key;
            state.tab = 'findings';
            try { sessionStorage.setItem(TAB_KEY, 'findings'); } catch { /* Ignore storage failures. */ }
            render();
          },
        }, h('span', null, label), h('strong', null, count)))),
      h('span', { class: 'bento-pool-notes' }, scan.truncated ? '部分子目录计数已截断' : `已隔离 ${state.isolated.length}`)));

  return h('div', { class: 'overview-stats' }, left, right);
}

const INPUT_CLASS = 'w-full min-w-0 rounded-md border-0 bg-field text-foreground shadow-well transition-[background-color,box-shadow] placeholder:text-muted-foreground hover:not-focus-within:not-disabled:bg-field-hover hover:not-focus-within:not-disabled:shadow-field-hover disabled:cursor-not-allowed disabled:opacity-50 focus-visible:outline-none focus-visible:shadow-field-focus h-7 px-2 text-body';

function marker(tone, iconName) {
  return h('span', { class: `f guard-card-mark is-${tone}`, 'aria-hidden': 'true' }, icon(iconName, ''));
}

function findingCard(f) {
  const meta = `${kindLabel[f.kind] || f.kind} · ${sizeText(f.size)} · ${timeFormat.format(new Date(f.mod_time))}${f.kind === 'nested_dir' ? ` · ${f.count} 个 JSON` : ''}`;
  const actions = h('div', { class: 'm' },
    f.ignored ? button('取消忽略', {
      size: 'sm', variant: 'secondary', disabled: state.busy,
      onclick: () => run(() => api('ignore', { ids: [f.id], ignore: false }), '已取消忽略'),
    }) : null,
    f.can_isolate && !f.ignored ? button('隔离', {
      size: 'sm', variant: 'secondary', disabled: state.busy,
      onclick: () => ask(`把 ${f.name} 移出认证目录？内容不会被删除，可随时恢复。`,
        () => run(() => api('isolate', { ids: [f.id], confirm: true }), '已隔离 1 个文件')),
    }) : null);

  const footerStart = h('div', { class: 'X' },
    f.can_isolate
      ? checkbox({
        checked: state.selected.has(f.id), disabled: state.busy,
        ariaLabel: `选择 ${f.name}`,
        onchange: on => {
          if (on) state.selected.add(f.id);
          else state.selected.delete(f.id);
          render();
        },
      }, '选中隔离')
      : h('span', { class: 'text-caption text-muted-foreground' }, '仅提示，不可一键隔离'),
    f.ignored ? statusLabel('neutral', '已忽略', { chip: true }) : null);

  return h('article', { class: `l guard-card${f.ignored ? ' guard-ignored' : ''}` },
    h('div', { class: 'z' },
      marker(kindTone[f.kind] || 'neutral', kindIcon[f.kind] || 'file'),
      h('div', { class: 'j' },
        h('span', { class: '_ guard-card-name', title: f.name }, f.name),
        h('span', { class: 'c' }, meta)),
      h('div', { class: 'Y' }, statusLabel(kindTone[f.kind] || 'neutral', kindLabel[f.kind] || f.kind, { chip: true }))),
    h('div', { class: 'M' },
      h('p', { class: 'guard-card-reason' }, f.reason),
      h('p', { class: 'guard-hint' }, f.hint)),
    h('div', { class: 'S' }, footerStart, actions));
}

function isolatedCard(item) {
  return h('article', { class: 'l guard-card' },
    h('div', { class: 'z' },
      marker('success', 'archive'),
      h('div', { class: 'j' },
        h('span', { class: '_ guard-card-name', title: item.original }, item.original),
        h('span', { class: 'c' }, `${sizeText(item.size)} · 隔离于 ${timeFormat.format(new Date(item.at))}`)),
      h('div', { class: 'Y' }, statusLabel(kindTone[item.kind] || 'neutral', kindLabel[item.kind] || item.kind, { chip: true }))),
    h('div', { class: 'M' },
      h('p', { class: 'guard-card-reason' }, '文件内容原样保留在隔离区，恢复前不会被 CPA 再次扫描到。'),
      h('p', { class: 'guard-hint' }, `隔离编号 ${item.id}`)),
    h('div', { class: 'S' },
      h('div', { class: 'X' }, statusLabel('success', '可恢复', { chip: true })),
      h('div', { class: 'm' },
        button('恢复', { size: 'sm', disabled: state.busy, onclick: () => run(() => api('restore', { id: item.id }), `已恢复 ${item.original}`) }),
        button('永久删除', {
          size: 'sm', variant: 'destructive-ghost', disabled: state.busy,
          onclick: () => ask(`永久删除 ${item.original}？此操作无法撤销。`, () => run(() => api('purge', { id: item.id, confirm: true }), `已永久删除 ${item.original}`), true),
        }))));
}

function tabTrigger(id, label, iconName) {
  return h('button', {
    type: 'button',
    role: 'tab',
    id: `guard-tab-${id}`,
    'aria-selected': state.tab === id ? 'true' : 'false',
    'aria-controls': `guard-panel-${id}`,
    'data-slot': 'tabs-trigger',
    'data-active': state.tab === id ? '' : undefined,
    class: "relative inline-flex min-h-9 shrink-0 cursor-pointer items-center justify-center gap-1.5 rounded-t-md border-0 bg-transparent px-3 py-2 text-body font-medium whitespace-nowrap text-fg-2 outline-none transition-colors select-none [@media(pointer:coarse)]:min-h-10 hover:not-data-[active]:bg-surface hover:text-foreground focus-visible:rounded-sm focus-visible:shadow-focus data-[active]:font-semibold data-[active]:text-foreground data-[active]:after:absolute data-[active]:after:inset-x-0 data-[active]:after:bottom-0 data-[active]:after:h-0.5 data-[active]:after:bg-foreground in-data-thumb:data-[active]:after:hidden data-[disabled]:pointer-events-none data-[disabled]:opacity-45",
    onclick: () => {
      state.tab = id;
      try { sessionStorage.setItem(TAB_KEY, id); } catch { /* Ignore storage failures. */ }
      render();
    },
  }, icon(iconName, 'size-3.5 shrink-0'), label);
}

function render() {
  const scan = state.scan;
  const all = scan ? scan.findings : [];
  const q = state.query.trim().toLowerCase();
  const visible = all.filter(f => (state.showIgnored || !f.ignored)
    && (state.kindFilter === 'all' || f.kind === state.kindFilter)
    && (!q || f.name.toLowerCase().includes(q) || f.reason.toLowerCase().includes(q) || (kindLabel[f.kind] || '').toLowerCase().includes(q)));
  const isolatableVisible = visible.filter(f => f.can_isolate && !f.ignored);
  const picked = [...state.selected];

  const head = h('header', { class: 'terminal-page-head' },
    h('div', { class: 'terminal-page-heading' },
      h('h1', { class: 'terminal-title' }, '凭证卫士')),
    h('div', { class: 'terminal-page-actions' },
      button(state.busy ? '处理中…' : '刷新', {
        variant: 'primary',
        iconName: 'refresh',
        loading: state.busy,
        disabled: state.busy,
        onclick: () => run(async () => {}, '已重新扫描'),
      })));

  const tabsList = h('div', {
    role: 'tablist',
    'aria-label': '视图',
    'data-slot': 'tabs-list',
    class: 'omc-thumb-host omc-thumb-underline relative flex w-full items-center gap-1 overflow-x-auto border-b-[length:var(--hairline)] border-b-border [scrollbar-width:none] [&::-webkit-scrollbar]:hidden',
  }, tabTrigger('findings', '可疑条目', 'search'), tabTrigger('isolated', '隔离区', 'archive'));
  const tabs = h('div', { 'data-slot': 'tabs', class: 'page-tabs' }, tabsList);

  const confirm = state.confirm ? h('dialog', { class: 'guard-confirm-dialog', 'aria-label': '确认操作' },
    panel({},
      h('p', { class: 'guard-confirm-text' }, state.confirm.text),
      h('div', { class: 'guard-confirm-actions' },
        button('取消', { onclick: () => { state.confirm = null; render(); } }),
        button('确认', { variant: state.confirm.danger ? 'destructive' : 'primary', onclick: state.confirm.action })))) : null;

  let view;
  if (state.tab === 'isolated') {
    view = h('section', { role: 'tabpanel', id: 'guard-panel-isolated', 'aria-labelledby': 'guard-tab-isolated', class: 'guard-stack' },
      panel({
        title: `隔离区（${state.isolated.length}）`,
        extra: h('span', { class: 'text-caption text-muted-foreground' }, '内容不会被删除，可随时恢复'),
        className: 'account-workspace-panel',
      }, state.isolated.length
        ? h('div', { class: 'accounts' }, ...state.isolated.map(isolatedCard))
        : h('div', { class: 'workspace-empty' }, emptyState('隔离区是空的', '在「可疑条目」里选中的文件被隔离后会出现在这里。'))));
  } else {
    const toolbar = h('div', { class: 'workspace-toolbar' },
      h('div', { class: 'overview-command-top' },
        h('div', { class: 'toolbar account-filters' },
          h('label', { class: 'account-filter' }, '搜索 ',
            h('input', {
              id: 'guard-search', type: 'search', class: `${INPUT_CLASS} account-search`,
              placeholder: '文件名或说明', 'aria-label': '搜索可疑条目',
              value: state.query,
              oninput: e => {
                state.query = e.target.value;
                // Re-rendering replaces the input, which kills an IME composition
                // in progress; compositionend triggers the render instead.
                if (e.isComposing || state.composing) return;
                state.focusSearch = true;
                render();
              },
              oncompositionstart: () => { state.composing = true; },
              oncompositionend: e => {
                state.composing = false;
                state.query = e.target.value;
                state.focusSearch = true;
                render();
              },
            })),
          checkbox({
            checked: state.showIgnored,
            onchange: on => { state.showIgnored = on; render(); },
          }, '显示已忽略')),
        h('div', { class: 'overview-command-actions' },
          button('全选可隔离', {
            size: 'sm', variant: 'ghost', disabled: state.busy || !isolatableVisible.length,
            onclick: () => { state.selected = new Set(isolatableVisible.map(f => f.id)); render(); },
          }))),
      h('div', { class: 'overview-command-meta' },
        h('div', { class: 'overview-meta' },
          h('span', null, `显示 ${visible.length} / ${all.length} 项`),
          scan ? h('span', null, `扫描于 ${timeFormat.format(new Date(scan.scanned_at))}`) : h('span', null, '正在扫描…')),
        h('div', { class: 'overview-meta' },
          state.message
            ? h('span', { class: `text-caption ${state.error ? 'text-danger' : 'text-muted-foreground'}`, role: state.error ? 'alert' : 'status' }, state.message)
            : h('span', { class: 'text-caption text-muted-foreground' }, '隔离不会删除内容，可随时恢复'))));

    const body = visible.length
      ? h('div', { class: 'accounts' }, ...visible.map(findingCard))
      : h('div', { class: 'workspace-empty' }, all.length
        ? emptyState('没有匹配的条目', '换个筛选类型或清空搜索关键字试试。')
        : emptyState(scan ? '没有发现可疑条目' : '正在扫描…', scan ? '认证目录里目前没有会被 CPA 误当成账号的文件。' : null));

    const selection = picked.length ? h('div', { class: 'selection-bar', role: 'region', 'aria-label': '已选条目' },
      h('div', { class: 'selection-bar-start' },
        button('', {
          variant: 'ghost', size: 'icon-sm', iconName: 'close', ariaLabel: '取消选择', className: 'selection-bar-clear',
          disabled: state.busy, onclick: () => { state.selected.clear(); render(); },
        }),
        h('span', { class: 'selection-bar-count', role: 'status' }, `${picked.length} 个条目已选中`),
        h('span', { class: 'selection-bar-note' }, '隔离后内容保留，可随时恢复')),
      h('div', { class: 'selection-bar-actions' },
        button('忽略所选', {
          size: 'sm', disabled: state.busy,
          onclick: () => run(() => api('ignore', { ids: picked, ignore: true }), `已忽略 ${picked.length} 项`),
        }),
        button('隔离所选', {
          size: 'sm', variant: 'primary', disabled: state.busy,
          onclick: () => ask(`把 ${picked.length} 个文件移出认证目录？内容不会被删除，可随时恢复。`,
            () => run(() => api('isolate', { ids: picked, confirm: true }), r => r.failed && r.failed.length ? `已隔离 ${r.isolated} 个，${r.failed.length} 个失败：${r.failed[0].error}` : `已隔离 ${r.isolated} 个文件`)),
        }))) : null;

    view = h('section', { role: 'tabpanel', id: 'guard-panel-findings', 'aria-labelledby': 'guard-tab-findings', class: 'guard-stack' },
      overview(),
      panel({ className: 'account-workspace-panel' }, toolbar, body),
      selection);
  }

  app.replaceChildren(...[head, tabs, view, confirm].filter(Boolean));
  if (confirm) {
    confirm.addEventListener('cancel', e => { e.preventDefault(); state.confirm = null; render(); });
    if (typeof confirm.showModal === 'function') confirm.showModal();
  }
  if (state.focusSearch) {
    state.focusSearch = false;
    const input = document.getElementById('guard-search');
    if (input) {
      input.focus();
      const end = input.value.length;
      try { input.setSelectionRange(end, end); } catch { /* Search inputs may not support selection range. */ }
    }
  }
  syncTabThumb();
}

window.addEventListener('resize', syncTabThumb);
followAppearance();
render();
run(async () => {}, '');
