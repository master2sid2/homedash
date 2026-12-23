// Forms generated from option definitions, plus the shared input controls.
import { h, fill, ico, iconBtn, btn, modIcon, popover, api, showError, debounce } from './dom.js';
import { t } from './i18n.js';
import { ICONS } from './icons.js';

let uid = 0;
export function field(label, control, help, cls = '') {
  const id = `f${++uid}`;
  const target = control.matches?.('input,select,textarea') ? control : control.querySelector?.('input,select,textarea');
  if (target && !target.id) target.id = id;
  return h('div', { class: `field ${cls}` }, label && h('label', { htmlFor: target?.id }, label), control, help && h('p', { class: 'help' }, help));
}

export const textInput = (value, oninput, attrs = {}) => h('input', { type: 'text', value: value ?? '', oninput: (e) => oninput(e.target.value), ...attrs });
export const area = (value, oninput, attrs = {}) => h('textarea', { rows: 4, value: value ?? '', oninput: (e) => oninput(e.target.value), ...attrs });

export function numberInput(value, onchange, attrs = {}) {
  return h('input', { type: 'number', value: value ?? '', oninput: (e) => { if (e.target.value === '') onchange(null); else if (e.target.validity.valid || !e.target.validity.rangeOverflow && !e.target.validity.rangeUnderflow) onchange(Number(e.target.value)); }, ...attrs });
}

export function range(value, onchange, { min = 0, max = 100, step = 1, unit = '' } = {}) {
  const out = h('output', {}, `${value ?? min}${unit}`);
  return h('div', { class: 'range' }, h('input', { type: 'range', min, max, step, value: value ?? min, oninput: (e) => { out.textContent = `${e.target.value}${unit}`; onchange(Number(e.target.value)); } }), out);
}

export function toggle(label, checked, onchange, help) {
  return h('div', { class: 'field' }, h('label', { class: 'switch' }, h('input', { type: 'checkbox', role: 'switch', checked: !!checked, onchange: (e) => onchange(e.target.checked) }), h('span', { class: 'knob' }), h('span', {}, label)), help && h('p', { class: 'help' }, help));
}

export function select(value, choices, onchange, attrs = {}) {
  return h('select', { onchange: (e) => onchange(e.target.value), ...attrs }, choices.map(([v, l]) => h('option', { value: v, selected: v === value }, l)));
}

export function segmented(value, choices, onchange, label) {
  const el = h('div', { class: 'segmented', role: 'radiogroup', 'aria-label': label });
  const draw = (cur) => fill(el, choices.map(([v, l, icon]) => h('button', { type: 'button', role: 'radio', 'aria-checked': String(v === cur), title: icon ? l : undefined, 'aria-label': l, onclick: () => { if (v !== cur) { draw(v); onchange(v); } } }, icon ? ico(icon, 16) : l)));
  draw(value);
  return el;
}

// A colour with an optional "default" state.
export function colorInput(value, onchange, { fallback = '#ff7a4d', clearable = true } = {}) {
  const pick = h('input', { type: 'color', value: value || fallback, 'aria-label': t('form.color'), oninput: () => { text.value = pick.value; set(pick.value); } });
  const text = h('input', { type: 'text', value: value || '', placeholder: t('form.default'), maxlength: 9, spellcheck: 'false', oninput: () => { const v = text.value.trim(); if (/^#([0-9a-f]{3}|[0-9a-f]{6})$/i.test(v)) { if (v.length === 7) pick.value = v; set(v); } else if (!v && clearable) set(''); } });
  const el = h('div', { class: 'color' }, pick, text, clearable && iconBtn(t('form.clear'), 'x', () => { text.value = ''; pick.value = fallback; set(''); }, 'small'));
  const set = (v) => { el.classList.toggle('unset', !v); onchange(v); };
  el.classList.toggle('unset', !value);
  return el;
}

const POPULAR = ['home-assistant', 'proxmox', 'docker', 'portainer', 'pi-hole', 'adguard-home', 'traefik', 'nginx', 'grafana', 'prometheus', 'jellyfin', 'plex', 'immich', 'nextcloud', 'sonarr', 'radarr', 'prowlarr', 'qbittorrent', 'transmission', 'gitea', 'gitlab', 'github', 'synology', 'truenas', 'unifi', 'mikrotik', 'opnsense', 'pfsense', 'vaultwarden', 'paperless-ngx', 'uptime-kuma', 'frigate', 'n8n', 'node-red', 'kubernetes', 'syncthing'];
const LINES = Object.keys(ICONS).filter((n) => !/^(chevron|arrow|undo|redo|x$|check$|plus$|minus$|grip|menu$|square)/.test(n));

export function iconInput(value, onchange) {
  const preview = h('button', { type: 'button', class: 'icon-preview', 'aria-label': t('form.choose_icon') });
  const text = h('input', { type: 'text', value: value || '', placeholder: 'jellyfin, mdi:nas, 🏠, https://…', spellcheck: 'false' });
  const show = () => fill(preview, modIcon(text.value, 'plus'));
  const set = (v) => { text.value = v; show(); onchange(v); };
  text.addEventListener('input', debounce(() => { show(); onchange(text.value.trim()); }, 350));
  preview.onclick = () => {
    const grid = h('div', { class: 'icon-grid' });
    const search = h('input', { type: 'search', placeholder: t('form.icon_search'), 'aria-label': t('form.icon_search') });
    const draw = () => {
      const q = search.value.trim().toLowerCase().replace(/\s+/g, '-');
      const names = [...POPULAR.filter((n) => n.includes(q)), ...LINES.filter((n) => n.includes(q)).map((n) => `ui:${n}`)];
      if (/^[a-z0-9-]{2,}$/.test(q)) names.unshift(...[q, `mdi:${q}`, `si:${q}`].filter((n) => !names.includes(n)));
      fill(grid, names.map((n) => h('button', { type: 'button', title: n, 'aria-label': n, onclick: () => { set(n); pop.close(); } }, modIcon(n))));
    };
    search.addEventListener('input', debounce(draw, 300));
    const upload = h('input', { type: 'file', accept: 'image/*', class: 'offscreen', onchange: async () => { try { const a = await uploadImage(upload.files[0]); set(`/uploads/${a.id}`); pop.close(); } catch (e) { showError(e); } } });
    const pop = popover(preview, [search, grid, h('p', { class: 'help' }, t('form.icon_help')), btn(t('form.upload'), 'upload', () => upload.click(), 'small'), upload], 'icon-pop');
    draw();
  };
  show();
  return h('div', { class: 'icon-input' }, preview, text);
}

export function uploadImage(file) {
  return api('POST', `/api/assets?name=${encodeURIComponent(file.name)}`, file, file.type || 'application/octet-stream');
}

const isMasked = (v) => v && typeof v === 'object' && v.$secret === true;

function secretInput(value, onchange, o) {
  const input = h(o.multiline ? 'textarea' : 'input', { ...(o.multiline ? { rows: 3, class: 'code', spellcheck: 'false' } : { type: 'password' }), autocomplete: 'new-password', value: typeof value === 'string' ? value : '', placeholder: isMasked(value) ? t('form.secret_saved') : o.placeholder || '', oninput: () => onchange(input.value || (isMasked(value) ? value : '')) });
  return h('div', { class: 'with-btn' }, input, !o.multiline && iconBtn(t('form.show'), 'eye', () => { input.type = input.type === 'password' ? 'text' : 'password'; }, 'small'),
    isMasked(value) && iconBtn(t('form.clear'), 'x', () => { input.value = ''; input.placeholder = ''; value = ''; onchange(''); }, 'small'));
}

function control(o, value, set) {
  const v = value ?? o.default;
  switch (o.type) {
    case 'textarea': return area(v, set, { placeholder: o.placeholder || '', rows: 6, spellcheck: 'false' });
    case 'number': return numberInput(v, set, { min: o.min, max: o.max, step: o.step ?? 'any', placeholder: o.placeholder || '' });
    case 'range': return range(v, set, o);
    case 'select': return select(v, o.choices.map((c) => [c.value, c.label]), set);
    case 'secret': return secretInput(value, set, o);
    case 'color': return colorInput(v, set);
    case 'icon': return iconInput(v, set);
    case 'list': return listInput(o, Array.isArray(v) ? v : [], set);
    default: return textInput(v, set, { placeholder: o.placeholder || '', spellcheck: 'false', inputmode: o.type === 'url' ? 'url' : undefined });
  }
}

function listInput(o, rows, set) {
  const el = h('div', { class: 'rows' });
  let open = -1;
  rows = rows.map((r) => ({ ...r }));
  const change = () => set(rows.map((r) => ({ ...r })));
  const move = (i, d) => { const [r] = rows.splice(i, 1); rows.splice(i + d, 0, r); open = -1; change(); draw(); };
  const draw = () => fill(el, rows.map((r, i) => {
    const name = () => o.fields.map((f) => r[f.key]).find((v) => typeof v === 'string' && v && !v.startsWith('ui:')) || t('form.new_row');
    const label = h('span', {}, name());
    const iconKey = o.fields.find((f) => f.type === 'icon')?.key;
    return h('div', { class: `row-item ${open === i ? 'open' : ''}` },
      h('div', { class: 'row-head' }, h('button', { type: 'button', class: 'row-name', 'aria-expanded': String(open === i), onclick: () => { open = open === i ? -1 : i; draw(); } }, ico(open === i ? 'chevron-down' : 'chevron-right', 15), iconKey && r[iconKey] && modIcon(r[iconKey]), label),
        i > 0 && iconBtn(t('form.up'), 'arrow-up', () => move(i, -1), 'small'), i < rows.length - 1 && iconBtn(t('form.down'), 'arrow-down', () => move(i, 1), 'small'),
        iconBtn(t('common.delete'), 'trash-2', () => { rows.splice(i, 1); open = -1; change(); draw(); }, 'small')),
      open === i && h('div', { class: 'row-body' }, optionForm(o.fields, r, (next) => { rows[i] = r = next; label.textContent = name(); change(); })));
  }), btn(t('form.add'), 'plus', () => { rows.push({}); open = rows.length - 1; change(); draw(); el.querySelector('.row-item.open input')?.focus(); }, 'small ghost'));
  draw();
  return el;
}

// optionForm edits an object described by option definitions.
export function optionForm(options, values, onchange) {
  let cur = { ...values };
  return h('div', { class: 'form' }, options.map((o) => {
    const set = (v) => { cur = { ...cur, [o.key]: v }; onchange(cur); };
    if (o.type === 'bool') return toggle(o.label, cur[o.key] ?? o.default, set, o.help);
    return field(o.label + (o.required ? ' *' : ''), control(o, cur[o.key], set), o.help);
  }));
}
