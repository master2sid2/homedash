// One widget on the board and the grid that holds them.
import { h, fill, api, modIcon, ico, btn } from './dom.js';
import { t, currentLang } from './i18n.js';
import { drawBlocks } from './blocks.js';
import { fold, inside } from './layout.js';

export const state = { settings: null, pages: [], widgets: [], plugins: [], problems: [], dir: '', readOnly: false, languages: [], version: '' };
export const widgetInfo = (id) => state.widgets.find((w) => w.id === id);

export function inkOn(hex) {
  let s = hex.slice(1);
  if (s.length === 3) s = [...s].map((c) => c + c).join('');
  const [r, g, b] = [0, 2, 4].map((i) => { const c = parseInt(s.slice(i, i + 2), 16) / 255; return c <= 0.04 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4; });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b > 0.3 ? '#0c1a1d' : '#ffffff';
}

// What a visitor folded stays folded in this browser.
const memory = {
  get: (k) => { try { return localStorage.getItem(`homedash.fold.${k}`); } catch { return null; } },
  set: (k, v) => { try { localStorage.setItem(`homedash.fold.${k}`, v); } catch { /* storage blocked */ } },
};
export const isContainer = (it) => !it.parent && !!widgetInfo(it.widget)?.container;

// A container with something inside can be folded unless that is locked, any
// other widget only when asked for.
const canFold = (it, kids) => (isContainer(it) ? kids > 0 && it.style?.fold !== 'locked' : ['open', 'closed'].includes(it.style?.fold));

export class WidgetView {
  constructor(item, source, board) {
    this.source = source; // {pageId, draft: bool}
    this.board = board;
    this.head = h('header', { class: 'card-head' });
    this.body = h('div', { class: 'card-body' });
    this.toggle = h('button', { type: 'button', class: 'fold-btn', onclick: (e) => { e.stopPropagation(); this.board.toggle(this.item.id); } }, ico('chevron-down', 16));
    this.container = isContainer(item);
    this.el = h('section', { class: `card ${this.container ? 'box' : ''}`, dataset: { id: item.id } }, this.container ? h('div', { class: 'box-title' }, this.body, this.toggle) : [this.head, this.body, this.toggle]);
    if (this.container) this.el.append(this.inner = h('div', { class: 'inner' }));
    // The whole title bar folds the widget, except for its link.
    this.el.addEventListener('click', (e) => { if (!this.toggle.hidden && !e.target.closest('a,button') && e.target.closest(this.container ? '.box-title' : '.card-head')?.closest('.card') === this.el) this.board.toggle(this.item.id); });
    this.key = this.shown = '';
    this.seq = 0;
    this.resized = new ResizeObserver(() => this.scale());
    this.update(item);
  }

  // update takes the item and, for a container, the number of widgets inside.
  update(item, kids = this.kids || 0) {
    this.item = item;
    this.kids = kids;
    const { el } = this, info = widgetInfo(item.widget), s = item.style || {};
    Object.assign(el.style, { gridColumn: `${item.x + 1} / span ${item.w}`, gridRow: `${item.y + 1} / span ${item.h}` });
    el.dataset.card = s.card || state.settings.card;
    el.dataset.align = s.align || this.natural || 'start';
    el.dataset.density = s.density || state.settings.density || 'normal';
    const foldable = canFold(item, kids) && !!this.board, folded = foldable && this.board.isFolded(item);
    if (this.container) { this.inner.hidden = !kids || folded; el.classList.toggle('filled', !this.inner.hidden); }
    if ((s.scale === 'fit') !== el.classList.contains('scaled')) {
      el.classList.toggle('scaled', s.scale === 'fit');
      s.scale === 'fit' ? this.resized.observe(el) : (this.resized.disconnect(), el.style.removeProperty('--zoom'));
    }
    this.toggle.hidden = !foldable;
    this.toggle.setAttribute('aria-expanded', String(!folded));
    this.toggle.setAttribute('aria-label', t(folded ? 'card.unfold' : 'card.fold'));
    el.classList.toggle('foldable', foldable);
    el.classList.toggle('folded', folded && !this.container);
    if (s.accent) { el.style.setProperty('--accent', s.accent); el.style.setProperty('--accent-ink', inkOn(s.accent)); } else { el.style.removeProperty('--accent'); el.style.removeProperty('--accent-ink'); }
    const hidden = s.header === 'hide' || (info?.header === 'hide' && !item.title && !foldable);
    this.head.hidden = hidden;
    el.setAttribute('aria-label', item.title || info?.name || item.widget);
    const title = item.title || info?.name || item.widget;
    fill(this.head, modIcon(item.icon || info?.icon, 'puzzle'), item.href ? h('a', { href: item.href, target: '_blank', rel: 'noopener noreferrer' }, title) : h('span', {}, title));
    const key = JSON.stringify([item.widget, item.options, s.blocks, s.fields, currentLang()]);
    if (folded && !this.container) { this.key = ''; this.seq++; clearTimeout(this.timer); this.el.classList.remove('loading'); return; }
    if (key !== this.key) { this.key = key; this.load(); }
  }

  async load() {
    clearTimeout(this.timer);
    const seq = ++this.seq, { item } = this;
    this.el.classList.add('loading');
    try {
      const info = widgetInfo(item.widget);
      if (!info) { this.message(t('card.no_widget', { id: item.widget }), 'puzzle'); return; }
      const r = this.source.draft
        ? await api('POST', `/api/render?lang=${currentLang()}`, { page_id: this.source.pageId, item_id: item.copy_of || item.id, widget: item.widget, options: item.options || {}, blocks: item.style?.blocks || [], fields: item.style?.fields || [] })
        : await api('GET', `/api/pages/${this.source.pageId}/items/${encodeURIComponent(item.id)}/render?lang=${currentLang()}`);
      if (seq !== this.seq) return;
      this.show(r);
      this.schedule(r.refresh);
    } catch (e) {
      if (seq !== this.seq) return;
      this.message(e.message, 'triangle-alert', true);
      this.schedule(30000);
    } finally { if (seq === this.seq) this.el.classList.remove('loading'); }
  }

  show(r) {
    const json = JSON.stringify([r.blocks, r.problems, r.missing]);
    if (json === this.shown) return; // keeps inputs, frames and scroll positions
    if (r.missing?.length) return this.message(t('card.missing', { fields: r.missing.join(', ') }), 'sliders-horizontal');
    const failed = (r.problems || []).filter((p) => p.where.startsWith('data.'));
    // With nothing but failed requests the numbers would all be dashes.
    if (failed.length && failed.some((p) => !p.message.startsWith('waits for'))) {
      return this.message(failed.find((p) => !p.message.startsWith('waits for')).message, 'triangle-alert', true);
    }
    const top = this.body.scrollTop;
    // A widget that is a single line looks best in the middle until told otherwise.
    const [only, more] = r.blocks;
    this.natural = !more && (['clock', 'search'].includes(only?.type) || only?.layout === 'single') ? 'center' : 'start';
    this.el.dataset.align = this.item.style?.align || this.natural;
    fill(this.body, drawBlocks(r.blocks, { id: this.item.id, memory, reload: () => { this.shown = ''; this.load(); } }));
    if (r.problems?.length) this.body.append(h('span', { class: 'problem-mark', title: r.problems.map((p) => `${p.where}: ${p.message}`).join('\n') }, ico('triangle-alert', 14)));
    if (this.container) this.el.dataset.valign = r.blocks.find((b) => b.type === 'heading')?.valign || 'center';
    this.body.scrollTop = top;
    this.shown = json;
    this.scale();
  }

  // scale shrinks the content until it fits; the text wraps anew at every
  // size, so the factor has to be searched for.
  scale() {
    const { el, body } = this;
    if (!el.classList.contains('scaled') || el.classList.contains('folded') || !el.isConnected) return;
    const fits = (z) => { el.style.setProperty('--zoom', z); return body.scrollHeight <= body.clientHeight + 1 && body.scrollWidth <= body.clientWidth + 1; };
    if (fits(1)) return;
    let lo = 0.3, hi = 1;
    for (let i = 0; i < 6; i++) { const mid = (lo + hi) / 2; if (fits(mid)) lo = mid; else hi = mid; }
    fits(lo);
  }

  message(text, icon, retry) {
    this.shown = '';
    fill(this.body, h('div', { class: 'card-message' }, ico(icon, 22), h('p', {}, text), retry && btn(t('common.retry'), 'refresh-cw', () => this.load(), 'small')));
  }

  schedule(ms) {
    if (!ms || this.dead) return;
    this.timer = setTimeout(() => {
      if (!document.hidden) return this.load();
      document.addEventListener('visibilitychange', () => { if (!this.dead) this.load(); }, { once: true });
    }, ms);
  }

  destroy() { this.dead = true; this.resized.disconnect(); this.seq++; clearTimeout(this.timer); this.el.remove(); }
}

export class Board {
  constructor(source) {
    this.source = source;
    this.views = new Map();
    this.el = h('div', { class: 'board' });
  }

  update(page) {
    this.page = page;
    const kids = (id) => page.items.filter((i) => i.parent === id).length, count = new Map(page.items.map((i) => [i.id, kids(i.id)]));
    const closed = new Set(this.source.draft ? [] : page.items.filter((i) => canFold(i, count.get(i.id)) && this.isFolded(i)).map((i) => i.id));
    const boxes = new Map(page.items.filter((i) => count.get(i.id)).map((i) => [i.id, inside(page, i)]));
    page = fold(page, closed);
    const g = page.grid, s = this.el.style;
    // minmax(0, …) keeps long content from stretching a column.
    s.gridTemplateColumns = g.columns.map((c) => (c.endsWith('fr') ? `minmax(0, ${c})` : c)).join(' ');
    s.gridTemplateRows = g.rows.map((r) => (r.endsWith('fr') ? `minmax(40px, ${r})` : r === 'auto' ? 'minmax(24px, auto)' : r)).join(' ');
    s.gap = `${g.gap}px`;
    s.padding = `${g.padding}px`;
    s.maxWidth = g.max_width ? `${g.max_width}px` : '';
    this.el.classList.toggle('fills', g.rows.some((r) => r.endsWith('fr')));
    const keep = new Set(page.items.map((i) => i.id));
    for (const [id, v] of this.views) if (!keep.has(id)) { v.destroy(); this.views.delete(id); }
    const draw = (it, into) => {
      let v = this.views.get(it.id);
      if (v && v.container !== isContainer(it)) { v.destroy(); v = null; }
      if (v) v.update(it, count.get(it.id));
      else { v = new WidgetView(it, this.source, this.source.draft ? null : this); this.views.set(it.id, v); v.update(it, count.get(it.id)); }
      if (v.el.parentNode !== into) { into.append(v.el); v.scale(); }
      return v;
    };
    const ordered = (items) => [...items].sort((a, b) => a.y - b.y || a.x - b.x);
    for (const it of ordered(page.items.filter((i) => !i.parent))) {
      const { inner } = draw(it, this.el), box = boxes.get(it.id);
      if (!box || closed.has(it.id)) continue;
      // Only rows with something in them insist on a height: empty ones must not
      // make a container scroll whose widgets all fit.
      const rows = box.grid.rows.map((_, y) => `minmax(${box.items.some((i) => i.y <= y && y < i.y + i.h) ? 24 : 0}px, 1fr)`);
      Object.assign(inner.style, { gridTemplateColumns: `repeat(${box.grid.columns.length}, minmax(0, 1fr))`, gridTemplateRows: rows.join(' '), gap: `${box.grid.gap}px` });
      for (const kid of ordered(fold(box, closed).items)) draw({ ...kid, parent: it.id }, inner);
    }
  }

  isFolded(it) { return (memory.get(it.id) ?? it.style?.fold) === 'closed'; }
  toggle(id) {
    const it = this.page.items.find((i) => i.id === id);
    memory.set(id, this.isFolded(it) ? 'open' : 'closed');
    this.update(this.page);
    this.views.get(id)?.toggle.focus();
  }

  reload() { for (const v of this.views.values()) { v.key = ''; v.shown = ''; v.update(v.item); } }
  destroy() { for (const v of this.views.values()) v.destroy(); this.views.clear(); this.el.remove(); }
}
