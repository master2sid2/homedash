// Draws the evaluated blocks of a widget. All data arrives as plain text.
import { h, svg, modIcon, ico } from './dom.js';
import { t, currentLang } from './i18n.js';
import { markdown } from './md.js';

const STATES = ['good', 'warn', 'bad', 'muted'];
const stateLabel = { good: 'state.good', warn: 'state.warn', bad: 'state.bad', muted: 'state.muted' };

function color(c) {
  if (!c) return undefined;
  return c === 'accent' ? 'var(--accent)' : STATES.includes(c) ? `var(--${c})` : c;
}
function dot(s) {
  return STATES.includes(s) ? h('span', { class: `dot ${s}`, role: 'img', title: t(stateLabel[s]), 'aria-label': t(stateLabel[s]) }) : null;
}
function anchor(href, cls, ...children) {
  return href ? h('a', { href, class: cls, target: /^https?:/.test(href) ? '_blank' : undefined, rel: 'noopener noreferrer' }, children) : h('div', { class: cls }, children);
}
const value = (v) => (v === undefined || v === '' ? '—' : v);
const list = (b, draw, cls) => (b.items?.length ? h('div', { class: cls }, b.items.map(draw)) : b.empty ? h('p', { class: 'empty' }, b.empty) : null);

const draw = {
  stats: (b) => list(b, (e) => anchor(e.href, 'stat',
    e.icon && modIcon(e.icon), h('span', { class: `stat-value ${(e.value || '').length > 7 ? 'long' : ''}`, title: e.value, style: { color: color(e.color), '--n': Math.max(1, (e.value || '').length) } }, value(e.value)),
    e.note && h('span', { class: 'stat-note' }, e.note), h('span', { class: 'stat-label' }, e.label)), `b-stats ${b.layout === 'compact' ? 'compact' : ''}`),

  list: (b) => list(b, (e) => anchor(e.href, 'line',
    dot(e.status), e.icon && modIcon(e.icon), e.image && h('img', { src: e.image, alt: '', loading: 'lazy', class: 'line-img' }),
    h('span', { class: 'line-text' }, h('span', { class: 'line-label', title: e.label }, e.label), e.note && h('span', { class: 'line-note', title: e.note }, e.note)),
    e.value && h('span', { class: 'line-value', style: { color: color(e.color) } }, e.value)), 'b-list'),

  links: (b, ctx) => grouped(b, ctx, (e) => {
    const el = anchor(e.href, 'link', modIcon(e.icon || '', 'link'), h('span', { class: 'line-text' }, h('span', { class: 'line-label' }, e.label), e.note && h('span', { class: 'line-note' }, e.note)),
      e.value && h('span', { class: 'line-value' }, e.value), dot(e.status));
    if (b.layout === 'icons' || b.layout === 'compact') el.title = [e.label, e.note].filter(Boolean).join(' · ');
    return el;
  }, `b-links ${['tiles', 'icons', 'single', 'compact'].includes(b.layout) ? b.layout : 'rows'}`),

  // Many small states at a glance: switch ports, disks, sensors.
  cells: (b) => list(b, (e) => anchor(e.href, `cell-state ${STATES.includes(e.status) ? e.status : 'off'}`, h('span', { title: [e.label, e.value, e.note].filter(Boolean).join(' · ') }, e.label)), 'b-cells'),

  progress: (b) => list(b, (e) => h('div', { class: 'bar' },
    h('span', { class: 'bar-label', title: e.label }, e.label), h('span', { class: 'bar-value' }, value(e.value)),
    h('span', { class: 'bar-track', role: 'progressbar', 'aria-label': e.label, 'aria-valuenow': Math.round(e.percent ?? 0), 'aria-valuemin': 0, 'aria-valuemax': 100 },
      h('span', { class: `bar-fill ${level(e)}`, style: { width: `${e.percent ?? 0}%`, background: color(e.color) } }))), 'b-progress'),

  gauge: (b) => list(b, (e) => {
    const r = 42, len = 2 * Math.PI * r * 0.75;
    const ring = (cls, part) => svg('circle', { cx: 50, cy: 50, r, class: cls, 'stroke-dasharray': `${len * part} 999`, transform: 'rotate(135 50 50)' });
    const fill = ring(`ring-fill ${level(e)}`, (e.percent ?? 0) / 100);
    if (e.color) fill.style.stroke = color(e.color);
    return h('div', { class: 'gauge' }, h('div', { class: 'ring' }, svg('svg', { viewBox: '0 0 100 92', 'aria-hidden': 'true' }, ring('ring-track', 1), fill),
      h('span', { class: 'ring-text' }, h('b', {}, value(e.value)), e.note && h('small', {}, e.note))), h('span', { class: 'stat-label' }, e.label));
  }, 'b-gauge'),

  hero: (b) => h('div', { class: 'b-hero' }, b.icon && modIcon(b.icon), h('div', {}, h('div', { class: 'hero-value' }, value(b.value)), b.label && h('div', { class: 'hero-label' }, b.label), b.note && h('div', { class: 'hero-note' }, b.note))),
  heading: (b) => h('div', { class: 'b-heading', dataset: { align: b.align || 'start' }, style: b.size ? { '--size': `${b.size}px` } : {} }, h('h2', {}, b.text), b.note && h('p', {}, b.note)),
  text: (b) => h('div', { class: 'b-text' }, b.format === 'markdown' ? markdown(b.text) : h('p', { class: 'plain' }, b.text)),
  image: (b, ctx) => ((b.src || '').startsWith('/streams/') ? camera(b, ctx) : b.src ? anchor(b.href, `b-image ${b.fit === 'contain' ? 'contain' : ''}`, h('img', { src: b.src, alt: b.label || '', loading: 'lazy' })) : null),
  iframe: (b) => (/^https?:/.test(b.src || '') ? h('iframe', { class: 'b-iframe', src: b.src, title: b.label || b.src, loading: 'lazy', sandbox: 'allow-scripts allow-same-origin allow-forms allow-popups', referrerpolicy: 'no-referrer' }) : null),

  table: (b) => (b.rows?.length ? h('div', { class: 'b-table' }, h('table', {},
    h('thead', {}, h('tr', {}, b.columns.map((c) => h('th', { class: c.align }, c.label)))),
    h('tbody', {}, b.rows.map((r) => h('tr', {}, r.map((v, i) => h('td', { class: b.columns[i].align }, value(v)))))))) : b.empty ? h('p', { class: 'empty' }, b.empty) : null),

  search: (b) => {
    const input = h('input', { type: 'search', placeholder: b.text || t('blocks.search'), 'aria-label': t('blocks.search'), autocomplete: 'off' });
    return h('form', { class: 'b-search', onsubmit: (e) => { e.preventDefault(); if (input.value.trim() && /^https?:/.test(b.src)) window.open(b.src + encodeURIComponent(input.value.trim()), '_blank', 'noopener'); } }, ico('search', 20), input);
  },

  clock: (b) => {
    const time = h('div', { class: 'clock-time' }), date = h('div', { class: 'clock-date' });
    let zone = b.timezone || undefined;
    try { new Intl.DateTimeFormat('en', { timeZone: zone }); } catch { zone = undefined; }
    const opt = { hour: '2-digit', minute: '2-digit', hour12: !!b.hour12, timeZone: zone, ...(b.seconds ? { second: '2-digit' } : {}) };
    const tf = new Intl.DateTimeFormat(currentLang(), opt);
    const df = new Intl.DateTimeFormat(currentLang(), { timeZone: zone, ...(b.date === 'short' ? { dateStyle: 'medium' } : { weekday: 'long', day: 'numeric', month: 'long' }) });
    const el = h('div', { class: `b-clock ${b.seconds ? 'long' : ''}` }, time, b.date === 'none' ? null : date, b.label && h('div', { class: 'clock-label' }, b.label));
    const tick = () => {
      if (el.dataset.seen && !el.isConnected) return;
      if (el.isConnected) el.dataset.seen = '1';
      const now = new Date();
      time.textContent = tf.format(now); date.textContent = df.format(now);
      setTimeout(tick, b.seconds ? 1000 - now.getMilliseconds() : 60000 - (now.getSeconds() * 1000 + now.getMilliseconds()) + 20);
    };
    tick();
    return el;
  },

  calendar: (b) => {
    const el = h('div', { class: 'b-calendar' }), events = b.events || [];
    const today = new Date(), first = new Date(today.getFullYear(), today.getMonth(), 1);
    const pad = (n) => String(n).padStart(2, '0');
    const show = (month) => {
      const loc = new Intl.Locale(currentLang());
      const start = ((loc.getWeekInfo?.() || loc.weekInfo)?.firstDay ?? (currentLang() === 'en' ? 7 : 1)) % 7;
      const lead = (month.getDay() - start + 7) % 7, days = new Date(month.getFullYear(), month.getMonth() + 1, 0).getDate();
      const wd = new Intl.DateTimeFormat(currentLang(), { weekday: 'short' });
      const cells = [];
      for (let i = 0; i < 7; i++) cells.push(h('span', { class: 'wd' }, wd.format(new Date(2024, 0, 7 + start + i))));
      for (let i = 0; i < lead; i++) cells.push(h('span'));
      const monthEvents = [];
      for (let d = 1; d <= days; d++) {
        const key = `${month.getFullYear()}-${pad(month.getMonth() + 1)}-${pad(d)}`, ev = events.filter((e) => e.date === key);
        ev.forEach((e) => monthEvents.push([d, e]));
        const isToday = month.getMonth() === today.getMonth() && month.getFullYear() === today.getFullYear() && d === today.getDate();
        cells.push(h('span', { class: `day ${isToday ? 'today' : ''} ${ev.length ? 'marked' : ''}`, title: ev.map((e) => e.title).join('\n') || undefined }, d));
      }
      const move = (n, name, label) => h('button', { type: 'button', class: 'icon-btn small', 'aria-label': label, onclick: () => show(new Date(month.getFullYear(), month.getMonth() + n, 1)) }, ico(name, 16));
      el.replaceChildren(h('div', { class: 'cal-head' }, move(-1, 'chevron-left', t('blocks.prev_month')), h('b', {}, new Intl.DateTimeFormat(currentLang(), { month: 'long', year: 'numeric' }).format(month)), move(1, 'chevron-right', t('blocks.next_month'))),
        h('div', { class: 'cal-grid' }, cells), ...monthEvents.map(([d, e]) => h('div', { class: 'cal-event' }, h('b', { style: { color: color(e.color) } }, d), ' ', e.title)));
    };
    show(first);
    return el;
  },

  chart: chart,
};

const level = (e) => (e.color ? '' : e.percent >= 92 ? 'bad' : e.percent >= 80 ? 'warn' : '');

// One series, one hue; the readout under the pointer gives exact values.
function chart(b) {
  const v = b.values || [], nums = v.filter((x) => x !== null);
  if (nums.length < 2) return h('div', { class: 'b-chart' }, h('p', { class: 'empty' }, t('blocks.collecting')));
  const W = 300, H = 80, bar = b.kind === 'bar';
  let lo = Math.min(...nums), hi = Math.max(...nums);
  if (bar || b.unit === '%' || lo > 0 && lo < hi * 0.5) lo = Math.min(0, lo);
  if (b.unit === '%') hi = Math.max(hi, 10);
  if (hi === lo) hi = lo + 1;
  const step = W / (bar ? v.length : v.length - 1);
  const x = (i) => (bar ? (i + 0.5) * step : i * step), y = (n) => H - 3 - (n - lo) / (hi - lo) * (H - 8);
  const s = svg('svg', { viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: 'none', 'aria-hidden': 'true' });
  if (bar) {
    v.forEach((n, i) => { if (n !== null) s.append(svg('rect', { x: i * step + step * 0.12, width: step * 0.76, y: Math.min(y(n), y(0)), height: Math.max(1, Math.abs(y(0) - y(n))), class: 'c-bar' })); });
  } else {
    const runs = [];
    v.forEach((n, i) => { if (n === null) runs.push([]); else { if (!runs.length) runs.push([]); runs.at(-1).push([x(i), y(n)]); } });
    for (const run of runs) {
      if (!run.length) continue;
      const d = `M${run.map((p) => p.map((q) => q.toFixed(1)).join(' ')).join('L')}`;
      if (b.kind !== 'line') s.append(svg('path', { d: `${d}L${run.at(-1)[0]} ${H}L${run[0][0]} ${H}Z`, class: 'c-area' }));
      s.append(svg('path', { d, class: 'c-line' }));
    }
  }
  const fmt = new Intl.NumberFormat(currentLang(), { maximumFractionDigits: hi - lo < 10 ? 2 : 1 });
  const show = (i) => `${v[i] === null ? '—' : fmt.format(v[i])}${b.unit ? (b.unit === '%' ? '%' : ` ${b.unit}`) : ''}`;
  const last = v.length - 1, readout = h('b', {}, show(last)), when = h('span', {}, b.labels?.[last] || ''), hair = h('span', { class: 'c-hair', hidden: true });
  const at = (i) => { readout.textContent = show(i); when.textContent = b.labels?.[i] || ''; hair.hidden = i === last; hair.style.left = `${x(i) / W * 100}%`; };
  const plot = h('div', {
    class: 'c-plot', tabindex: 0, role: 'img', 'aria-label': `${b.label || t('blocks.chart')}: ${show(last)}, min ${fmt.format(Math.min(...nums))}, max ${fmt.format(Math.max(...nums))}`,
    onpointermove: (e) => { const r = plot.getBoundingClientRect(); at(Math.max(0, Math.min(last, bar ? Math.floor((e.clientX - r.left) / r.width * v.length) : Math.round((e.clientX - r.left) / r.width * last)))); },
    onpointerleave: () => at(last),
  }, s, hair);
  return h('div', { class: 'b-chart' }, h('div', { class: 'c-head' }, h('span', {}, b.label), h('span', { class: 'c-read' }, when, readout)), plot);
}

// Links with subheadings; a group can be folded and stays so in this browser.
function grouped(b, ctx, draw, cls) {
  if (!b.items?.some((e) => e.group)) return list(b, draw, cls);
  const groups = [];
  for (const e of b.items) {
    let g = groups.at(-1);
    if (!g || g.name !== (e.group || '')) groups.push(g = { name: e.group || '', items: [] });
    g.items.push(e);
  }
  return h('div', { class: 'link-groups' }, groups.map((g) => {
    const items = h('div', { class: cls }, g.items.map(draw));
    if (!g.name) return items;
    if (!b.fold) return h('section', {}, h('h4', { class: 'group-name' }, g.name), items);
    const key = `${ctx?.id}/${g.name}`;
    const el = h('details', { open: (ctx?.memory?.get(key) ?? b.fold) !== 'closed' }, h('summary', { class: 'group-name' }, ico('chevron-right', 14), h('span', {}, g.name), h('small', {}, g.items.length)), items);
    el.addEventListener('toggle', () => ctx?.memory?.set(key, el.open ? 'open' : 'closed'));
    return el;
  }));
}

// A camera is polled picture by picture, see internal/source/camera.go.
function camera(b, ctx) {
  const img = h('img', { alt: b.label || '', hidden: true }), note = h('div', { class: 'card-message' }, ico('cctv', 22), h('p', {}, t('blocks.camera_wait')));
  const el = h('div', { class: `b-image camera ${b.fit === 'contain' ? 'contain' : ''}` }, img, note, b.label && h('span', { class: 'camera-name' }, b.label));
  let seq = '', url = '', born = Date.now();
  const say = (text) => { note.lastChild.textContent = text; note.hidden = false; };
  const next = async () => {
    if (!el.isConnected && Date.now() - born > 3000) { URL.revokeObjectURL(url); return; }
    let wait = 400;
    const began = performance.now();
    if (document.hidden) wait = 1000; // the server stops the camera by itself
    else {
      try {
        const r = await fetch(`${b.src}?after=${seq}`, { cache: 'no-store' });
        const frame = 1000 / (Number(r.headers.get('X-Frame-FPS')) || 5);
        if (r.status === 200) {
          const fresh = URL.createObjectURL(await r.blob()), old = url;
          img.src = url = fresh;
          await img.decode().catch(() => {});
          URL.revokeObjectURL(old);
          img.hidden = false; note.hidden = true;
          seq = r.headers.get('X-Frame');
          wait = Math.max(10, frame * 0.9 - (performance.now() - began));
        } else if (r.status === 404) { setTimeout(() => ctx?.reload?.(), 2000); return; } // the server was restarted
        else if (r.status === 204) wait = seq ? frame / 3 : 300;
        else { img.hidden = true; seq = ''; say((await r.json().catch(() => ({}))).error || t('errors.internal')); wait = 5000; }
      } catch { say(t('errors.network')); wait = 5000; }
    }
    setTimeout(next, wait);
  };
  next();
  return el;
}

export function drawBlocks(blocks, ctx) {
  return blocks.map((b) => draw[b.type]?.(b, ctx)).filter(Boolean);
}
