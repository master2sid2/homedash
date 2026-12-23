// Small DOM toolkit: elements, icons, dialogs, menus, toasts and API calls.
import { ICONS } from './icons.js';
import { t, has } from './i18n.js';

export function h(tag, props, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === 'class') el.className = v;
    else if (k === 'style') for (const [p, x] of Object.entries(v)) p.startsWith('--') ? el.style.setProperty(p, x) : (el.style[p] = x);
    else if (k === 'dataset') Object.assign(el.dataset, v);
    else if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (['value', 'checked', 'disabled', 'selected', 'htmlFor', 'indeterminate'].includes(k)) el[k] = v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  append(el, children);
  return el;
}

function append(el, children) {
  for (const c of children.flat(Infinity)) if (c !== null && c !== undefined && c !== false) el.append(c.nodeType ? c : String(c));
}

export function fill(el, ...children) { el.replaceChildren(); append(el, children); return el; }

const NS = 'http://www.w3.org/2000/svg';
export function svg(tag, attrs, ...children) {
  const el = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs || {})) el.setAttribute(k, v);
  el.append(...children);
  return el;
}

// ico draws a line icon of the interface.
export function ico(name, size = 18) {
  return svg('svg', { viewBox: '0 0 24 24', width: size, height: size, fill: 'none', stroke: 'currentColor', 'stroke-width': 1.75, 'stroke-linecap': 'round', 'stroke-linejoin': 'round', class: 'ico', 'aria-hidden': 'true' },
    ...(ICONS[name] || ICONS['square-dashed']).map(([tag, a]) => svg(tag, a)));
}

// modIcon draws an icon given by the user or a widget: "jellyfin", "mdi:nas",
// "si:github", "ui:server", an emoji or an image address.
export function modIcon(spec, fallbackName = 'square-dashed') {
  spec = (spec || '').trim();
  const wrap = (c, k = '') => h('span', { class: `micon ${k}` }, c);
  const alt = () => ico(fallbackName, 22);
  if (!spec) return wrap(alt());
  if (spec.startsWith('ui:')) return wrap(ico(spec.slice(3), 22));
  let src = '', mono = false;
  const set = /^(mdi|si):([a-z0-9-]+)$/.exec(spec);
  if (set) { src = `/icons/${set[1]}/${set[2]}`; mono = true; }
  else if (/^https?:\/\//.test(spec) || spec.startsWith('/')) src = spec;
  else if (/^[a-z0-9][a-z0-9-]*$/.test(spec)) src = `/icons/di/${spec}`;
  else return wrap(spec.slice(0, 8), 'emoji');
  const img = h('img', { src, alt: '', loading: 'lazy', draggable: 'false' });
  const el = wrap(img, mono ? 'mono' : '');
  img.addEventListener('error', () => { el.classList.remove('mono'); el.replaceChildren(alt()); }, { once: true });
  return el;
}

export function btn(label, icon, onclick, cls = '', attrs = {}) {
  return h('button', { type: 'button', class: `btn ${cls}`, onclick, ...attrs }, icon && ico(icon, 16), label && h('span', {}, label));
}
export function iconBtn(label, icon, onclick, cls = '', attrs = {}) {
  return h('button', { type: 'button', class: `icon-btn ${cls}`, title: label, 'aria-label': label, onclick, ...attrs }, ico(icon));
}

let toasts;
export function toast(message, kind = 'info', action) {
  if (!toasts?.isConnected) document.body.append(toasts = h('div', { class: 'toasts', role: 'status', 'aria-live': 'polite' }));
  // An open modal dialog makes the rest inert and covers it.
  const top = [...document.querySelectorAll('dialog[open]')].pop();
  (top || document.body).append(toasts);
  const el = h('div', { class: `toast ${kind}` }, h('span', {}, message), action && btn(action.label, null, () => { el.remove(); action.run(); }, 'small'));
  toasts.append(el);
  setTimeout(() => el.remove(), kind === 'error' || action ? 9000 : 3500);
}

export function modal({ title, body, actions = [], cls = '', onclose }) {
  const dlg = h('dialog', { class: `modal ${cls}`, 'aria-label': title });
  const close = () => dlg.close();
  dlg.append(h('header', {}, h('h2', {}, title), iconBtn(t('common.close'), 'x', close)), h('div', { class: 'modal-body' }, body), actions.length ? h('footer', {}, actions) : '');
  dlg.addEventListener('close', () => { if (toasts && dlg.contains(toasts)) document.body.append(toasts); dlg.remove(); onclose?.(); });
  document.body.append(dlg);
  dlg.showModal();
  return { el: dlg, close };
}

export function confirmBox(title, text, okLabel, danger = true) {
  return new Promise((resolve) => {
    let ok = false;
    const m = modal({
      title, body: h('p', {}, text), cls: 'narrow', onclose: () => resolve(ok),
      actions: [btn(t('common.cancel'), null, () => m.close()), btn(okLabel, null, () => { ok = true; m.close(); }, danger ? 'danger' : 'primary')],
    });
  });
}

let openPop;
export function popover(anchor, content, cls = '') {
  openPop?.close();
  const el = h('div', { class: `popover ${cls}` }, content);
  (anchor.closest('dialog') || document.body).append(el);
  const a = anchor.getBoundingClientRect(), b = el.getBoundingClientRect();
  el.style.left = `${Math.max(8, Math.min(a.left, innerWidth - b.width - 8))}px`;
  el.style.top = `${a.bottom + 6 + b.height > innerHeight ? Math.max(8, a.top - b.height - 6) : a.bottom + 6}px`;
  const outside = (e) => { if (!el.contains(e.target) && !anchor.contains(e.target)) pop.close(); };
  const esc = (e) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); pop.close(); anchor.focus?.(); } };
  const pop = { el, close() { el.remove(); document.removeEventListener('pointerdown', outside, true); document.removeEventListener('keydown', esc, true); if (openPop === pop) openPop = null; } };
  document.addEventListener('pointerdown', outside, true);
  document.addEventListener('keydown', esc, true);
  el.querySelector('input,select,button')?.focus();
  return (openPop = pop);
}

export function menu(anchor, items) {
  const pop = popover(anchor, h('div', { class: 'menu', role: 'menu' }, items.filter(Boolean).map((i) =>
    h('button', { type: 'button', role: 'menuitem', class: i.danger ? 'danger' : '', onclick: () => { pop.close(); i.run(); } }, i.icon && ico(i.icon, 16), i.label))));
  return pop;
}

export const clientId = Math.random().toString(36).slice(2, 12);

export class ApiError extends Error {
  constructor(status, body) {
    const key = `errors.${body.code}`;
    super(has(key) ? t(key) : body.error || t('errors.internal'));
    Object.assign(this, { status, code: body.code, details: body.details });
  }
}

export async function api(method, url, body, raw) {
  const headers = { 'X-HomeDash-CSRF': '1', 'X-HomeDash-Client': clientId };
  if (body !== undefined && !raw) headers['Content-Type'] = 'application/json';
  if (raw) headers['Content-Type'] = raw;
  let r;
  try {
    r = await fetch(url, { method, headers, body: raw ? body : body === undefined ? undefined : JSON.stringify(body) });
  } catch { throw new ApiError(0, { code: 'network' }); }
  if (r.status === 204) return null;
  const data = await r.json().catch(() => ({ code: 'internal' }));
  if (!r.ok) throw new ApiError(r.status, data);
  return data;
}

export const showError = (e) => { console.error(e); toast(e.details?.problems ? `${e.message}: ${e.details.problems.join('; ')}` : e.message, 'error'); };

export function debounce(fn, ms) {
  let id;
  return (...a) => { clearTimeout(id); id = setTimeout(() => fn(...a), ms); };
}
export const clone = (v) => (v === undefined ? undefined : JSON.parse(JSON.stringify(v)));
export async function copyText(s) {
  try { await navigator.clipboard.writeText(s); } catch { // http origins have no clipboard API
    const a = h('textarea', { value: s, class: 'offscreen' });
    ([...document.querySelectorAll('dialog[open]')].pop() || document.body).append(a); a.select(); document.execCommand('copy'); a.remove();
  }
  toast(t('common.copied'));
}
