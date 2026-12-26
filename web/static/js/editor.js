// Edit mode: a drafting table over the board.
import { h, fill, ico, btn, iconBtn, api, clone, toast, showError, confirmBox, popover, menu, debounce, modIcon } from './dom.js';
import { glide, grab } from './sortable.js';
import { t, tn, currentLang } from './i18n.js';
import { Board, state, widgetInfo, isContainer } from './board.js';
import { applyBackground, gradient } from './background.js';
import { field, textInput, numberInput, range, toggle, select, segmented, colorInput, iconInput, optionForm, uploadImage } from './forms.js';
import * as L from './layout.js';
import { openStudio } from './studio.js';

const PRESETS = [
  ['even12', () => Array(12).fill('1fr')], ['even6', () => Array(6).fill('1fr')], ['even4', () => Array(4).fill('1fr')], ['even3', () => Array(3).fill('1fr')],
  ['left', () => ['280px', ...Array(6).fill('1fr')]], ['right', () => [...Array(6).fill('1fr'), '280px']],
  ['center', () => ['1fr', '1fr', '2fr', '2fr', '1fr', '1fr']], ['both', () => ['240px', '1fr', '1fr', '1fr', '1fr', '240px']],
];

export class Editor {
  constructor(page, { onExit, applyLook }) {
    this.onExit = onExit;
    this.applyLook = applyLook;
    this.base = { page: clone(page), settings: clone(state.settings) };
    this.page = clone(page);
    this.settings = clone(state.settings);
    this.undoStack = []; this.redoStack = [];
    this.tool = 'select'; this.panel = 'library'; this.sel = null; this.area = null;
    this.board = new Board({ pageId: page.id, draft: true });
    this.board.el.classList.add('editing');
    this.cells = h('div', { class: 'cells' });
    this.rulerX = h('div', { class: 'ruler x' }); this.rulerY = h('div', { class: 'ruler y' });
    this.overlay = h('div', { class: 'overlay' });
    this.cutLine = h('div', { class: 'cut-line', hidden: true }, h('span'));
    this.stage = h('div', { class: 'stage' }, this.rulerX, this.rulerY, h('div', { class: 'canvas' }, this.cells, this.board.el, this.overlay, this.cutLine));
    this.canvas = this.stage.lastElementChild;
    this.side = h('aside', { class: 'side', 'aria-label': t('editor.panel') });
    this.bar = h('header', { class: 'edit-bar' });
    this.el = h('div', { class: 'editor' }, this.bar, h('div', { class: 'edit-main' }, this.stage, this.side));
    this.ro = new ResizeObserver(() => this.measure());
    this.ro.observe(this.board.el);
    this.watched = new WeakSet();
    this.keys = (e) => this.onKey(e);
    addEventListener('keydown', this.keys);
    this.leave = (e) => { if (this.dirty()) e.preventDefault(); };
    addEventListener('beforeunload', this.leave);
    this.canvas.addEventListener('pointermove', (e) => this.onHover(e));
    this.canvas.addEventListener('pointerleave', () => { this.cutLine.hidden = true; this.cutAt = null; });
    this.canvas.addEventListener('pointerdown', (e) => this.onDown(e));
    this.render();
    this.drawSide();
  }

  // --- state ---
  dirty() { return JSON.stringify([this.page, this.settings]) !== JSON.stringify([this.base.page, this.base.settings]); }

  // commit stores a new state; calls with the same tag within a second are one
  // undo step (sliders, typing).
  commit(next, tag) {
    if (!next) return false;
    const now = Date.now();
    if (!tag || tag !== this.tag || now - this.tagAt > 1000) this.undoStack.push(clone({ page: this.page, settings: this.settings }));
    this.tag = tag; this.tagAt = now;
    if (this.undoStack.length > 100) this.undoStack.shift();
    this.redoStack = [];
    if (next.page) this.page = next.page;
    if (next.settings) this.settings = next.settings;
    this.render();
    return true;
  }
  setPage(page, tag) { return this.commit(page && { page }, tag); }
  patchItem(id, patch, tag) { return this.setPage({ ...this.page, items: this.page.items.map((i) => (i.id === id ? { ...i, ...patch } : i)) }, tag); }

  step(from, to) {
    const s = from.pop();
    if (!s) return;
    to.push(clone({ page: this.page, settings: this.settings }));
    Object.assign(this, s);
    this.tag = null;
    if (!this.page.items.some((i) => i.id === this.sel)) this.sel = null;
    this.render(); this.drawSide();
  }
  undo() { this.step(this.undoStack, this.redoStack); }
  redo() { this.step(this.redoStack, this.undoStack); }

  // --- drawing ---
  render(preview) {
    const page = this.shown = preview || this.page; // resize events must measure what is drawn
    state.settings = this.settings;
    this.applyLook(this.settings, page.background || this.settings.background);
    this.board.update(page);
    // The grid inside a container also moves when its title arrives or wraps.
    for (const { inner } of this.board.views.values()) if (inner && !this.watched.has(inner)) { this.watched.add(inner); this.ro.observe(inner); }
    const g = page.grid;
    for (const p of ['gap', 'padding', 'maxWidth']) this.cells.style[p] = this.board.el.style[p];
    const n = `${g.columns.length}x${g.rows.length}`;
    if (this.cellCount !== n) {
      this.cellCount = n;
      const out = [];
      for (let y = 0; y < g.rows.length; y++) for (let x = 0; x < g.columns.length; x++) out.push(h('div', { class: 'cell', style: { gridColumn: x + 1, gridRow: y + 1 } }));
      fill(this.cells, out);
    }
    // A cell under a widget would show around its rounded corners.
    const taken = new Set(page.items.filter((i) => !i.parent).flatMap((i) => Array.from({ length: i.w * i.h }, (_, k) => (i.y + Math.floor(k / i.w)) * g.columns.length + i.x + k % i.w)));
    [...this.cells.children].forEach((c, i) => c.classList.toggle('taken', taken.has(i)));
    this.drawBar();
    this.measure(page);
  }

  measure(page = this.shown || this.page) {
    const css = getComputedStyle(this.board.el), num = (s) => s.split(' ').map(parseFloat);
    const cols = num(css.gridTemplateColumns), rows = num(css.gridTemplateRows), gap = page.grid.gap, pad = page.grid.padding;
    // The cells take the sizes the board really has, so both always line up.
    this.cells.style.gridTemplateColumns = cols.map((v) => `${v}px`).join(' ');
    this.cells.style.gridTemplateRows = rows.map((v) => `${v}px`).join(' ');
    const left = this.board.el.offsetLeft;
    const starts = (sizes, from) => sizes.map((s) => { const v = [from, from + s]; from += s + gap; return v; });
    this.geo = { cols: starts(cols, pad + left), rows: starts(rows, pad) };
    this.boxes = new Map(page.items.filter(isContainer).map((it) => [it.id, this.boxGeo(it)]));
    this.drawRulers(page);
    this.drawOverlay(page);
  }

  // boxGeo is the grid inside a container; an empty one is a single row.
  boxGeo(it) {
    const { el, inner } = this.board.views.get(it.id), base = this.canvas.getBoundingClientRect();
    const at = (e) => { const r = e.getBoundingClientRect(); return { left: r.left - base.left, top: r.top - base.top, right: r.right - base.left, bottom: r.bottom - base.top }; };
    const card = at(el), geo = { id: it.id, card, gap: 0 };
    if (inner.hidden) {
      const w = (card.right - card.left) / it.w;
      return { ...geo, cols: Array.from({ length: it.w }, (_, i) => [card.left + i * w, card.left + (i + 1) * w]), rows: [[card.top, card.bottom]] };
    }
    const css = getComputedStyle(inner), r = at(inner);
    const tracks = (sizes, from, gap) => sizes.split(' ').map((s) => { const v = [from, from + parseFloat(s)]; from = v[1] + gap; return v; });
    geo.gap = parseFloat(css.rowGap) || 0;
    return { ...geo, cols: tracks(css.gridTemplateColumns, r.left + parseFloat(css.paddingLeft), geo.gap), rows: tracks(css.gridTemplateRows, r.top + parseFloat(css.paddingTop) - inner.scrollTop, geo.gap) };
  }
  geoOf(parent) { return (parent && this.boxes.get(parent)) || this.geo; }
  boxAt(e, boxes) {
    const [x, y] = this.point(e);
    return boxes.find(({ card }) => x >= card.left && x <= card.right && y >= card.top && y <= card.bottom);
  }

  drawRulers(page) {
    const make = (axis, geo) => geo.flatMap(([a, b], i) => {
      const size = page.grid[axis][i], x = axis === 'columns';
      const pos = x ? { left: `${a}px`, width: `${b - a}px` } : { top: `${a}px`, height: `${b - a}px` };
      const last = i === geo.length - 1;
      const grip = x && last ? null : h('div', {
        class: 'grip', style: x ? { left: `${b + page.grid.gap / 2}px` } : { top: `${b + page.grid.gap / 2}px` }, title: t('editor.drag_size'),
        onpointerdown: (e) => this.dragTrack(e, axis, i),
      });
      return [h('button', { type: 'button', class: 'track', style: pos, title: t(x ? 'editor.column_n' : 'editor.row_n', { n: i + 1, size }), onclick: (e) => this.trackMenu(e.currentTarget, axis, i) }, h('span', {}, size)), grip];
    });
    if (this.dragging === 'track') { // keep the grabbed handle alive
      for (const [el, axis, geo] of [[this.rulerX, 'columns', this.geo.cols], [this.rulerY, 'rows', this.geo.rows]]) {
        [...el.querySelectorAll('.track')].forEach((b, i) => { if (!geo[i]) return; b.firstChild.textContent = page.grid[axis][i]; const [a, z] = geo[i]; Object.assign(b.style, axis === 'columns' ? { left: `${a}px`, width: `${z - a}px` } : { top: `${a}px`, height: `${z - a}px` }); });
        [...el.querySelectorAll('.grip')].forEach((b, i) => { if (geo[i]) b.style[axis === 'columns' ? 'left' : 'top'] = `${geo[i][1] + page.grid.gap / 2}px`; });
      }
      return;
    }
    fill(this.rulerX, make('columns', this.geo.cols));
    fill(this.rulerY, make('rows', this.geo.rows), page.grid.rows.length < L.MAX_ROWS && h('button', { type: 'button', class: 'add-row', style: { top: `${(this.geo.rows.at(-1)?.[1] || 0) + 14}px` }, title: t('editor.add_row'), 'aria-label': t('editor.add_row'), onclick: () => this.setPage(L.setRowCount(this.page, this.page.grid.rows.length + 1)) }, ico('plus', 15)));
  }

  rect(r) {
    const { cols, rows } = this.geoOf(r.parent), c1 = cols[r.x], c2 = cols[r.x + r.w - 1], r1 = rows[r.y], r2 = rows[r.y + r.h - 1];
    return c1 && c2 && r1 && r2 ? { left: `${c1[0]}px`, top: `${r1[0]}px`, width: `${c2[1] - c1[0]}px`, height: `${r2[1] - r1[0]}px` } : { display: 'none' };
  }

  drawOverlay(page) {
    if (this.dragging === 'item') {
      for (const it of page.items) { const f = this.overlay.querySelector(`[data-id="${it.id}"]`); if (f) Object.assign(f.style, this.rect(it)); }
      const tag = this.overlay.querySelector('.frame.active .frame-size'), it = page.items.find((i) => i.id === this.sel);
      if (tag && it) tag.textContent = `${it.w}×${it.h}`;
      return;
    }
    fill(this.overlay, [...page.items].sort((a, b) => !!a.parent - !!b.parent).map((it) => {
      const on = it.id === this.sel, name = it.title || widgetInfo(it.widget)?.name || it.widget;
      return h('div', { class: `frame ${on ? 'active' : ''} ${it.parent ? 'inside' : ''}`, style: this.rect(it), dataset: { id: it.id }, tabindex: 0, role: 'button', 'aria-label': `${name}, ${it.w}×${it.h}`, 'aria-pressed': String(on), onfocus: () => { if (!this.pointer && this.sel !== it.id) this.pick(it.id); } },
        h('span', { class: 'frame-size' }, `${it.w}×${it.h}`),
        on && ['n', 'e', 's', 'w', 'ne', 'se', 'sw', 'nw'].map((d) => h('i', { class: `handle ${d}`, dataset: { dir: d } })));
    }), this.area && h('div', { class: 'area', style: this.rect(this.area) }, h('span', {}, `${this.area.w}×${this.area.h}`)));
  }

  drawBar() {
    const tool = (id, icon, key) => h('button', { type: 'button', class: 'tool', 'aria-pressed': String(this.tool === id), title: `${t(`editor.tool.${id}`)} (${key})`, onclick: () => this.setTool(id) }, ico(icon, 17), h('span', {}, t(`editor.tool.${id}`)));
    const tab = (id, icon) => h('button', { type: 'button', class: 'tool', 'aria-pressed': String(this.panel === id && !this.sel), onclick: () => { this.panel = id; this.sel = null; this.into = undefined; this.render(); this.drawSide(); } }, ico(icon, 17), h('span', {}, t(`editor.panel.${id}`)));
    const key = JSON.stringify([this.tool, this.panel, this.sel, this.undoStack.length > 0, this.redoStack.length > 0, this.dirty()]);
    if (key === this.barKey) return;
    this.barKey = key;
    fill(this.bar,
      h('div', { class: 'tools' }, tool('select', 'move', 'V'), tool('columns', 'scissors', 'C'), tool('rows', 'scissors', 'R')),
      h('div', { class: 'tools' }, iconBtn(`${t('editor.undo')} (Ctrl+Z)`, 'undo-2', () => this.undo(), '', { disabled: !this.undoStack.length }), iconBtn(`${t('editor.redo')} (Ctrl+Shift+Z)`, 'redo-2', () => this.redo(), '', { disabled: !this.redoStack.length })),
      h('div', { class: 'spacer' }),
      h('div', { class: 'tools' }, tab('library', 'puzzle'), tab('grid', 'grid-3x3'), tab('look', 'palette'), tab('page', 'file-code')),
      h('div', { class: 'tools end' }, btn(t('common.cancel'), null, () => this.cancel()), btn(t('common.save'), 'check', () => this.save(), 'primary', { disabled: !this.dirty() })));
  }

  setTool(id) {
    this.tool = id; this.cutLine.hidden = true; this.cutAt = null;
    this.stage.dataset.tool = id;
    if (id !== 'select') { this.sel = null; this.area = null; this.drawSide(); }
    this.render();
  }

  pick(id) {
    this.sel = id; this.area = null; this.into = undefined;
    this.render(); this.drawSide();
  }

  // --- pointer ---
  point(e) { const r = this.canvas.getBoundingClientRect(); return [e.clientX - r.left, e.clientY - r.top]; }
  cellAt(e, geo = this.geo) {
    const [px, py] = this.point(e), g = (geo.gap ?? this.page.grid.gap) / 2;
    const find = (list, v) => { const i = list.findIndex(([, b]) => v <= b + g); return i < 0 ? list.length - 1 : i; };
    const c = { x: find(geo.cols, px), y: find(geo.rows, py) };
    // A container gets another row when something is pulled below the last one.
    if (geo.card && py > geo.rows.at(-1)[1] + g) c.y++;
    return c;
  }

  onHover(e) {
    if (this.tool === 'select' || this.dragging) return;
    const axis = this.tool, x = axis === 'columns', geo = x ? this.geo.cols : this.geo.rows, v = this.point(e)[x ? 0 : 1];
    const i = geo.findIndex(([a, b]) => v >= a && v <= b);
    if (i < 0) { this.cutLine.hidden = true; this.cutAt = null; return; }
    const [a, b] = geo[i];
    let part = (v - a) / (b - a);
    const snap = [1 / 4, 1 / 3, 1 / 2, 2 / 3, 3 / 4].find((s) => Math.abs(s - part) * (b - a) < 9);
    part = Math.min(0.95, Math.max(0.05, snap ?? part));
    this.cutAt = { axis, i, part, px: b - a };
    this.cutLine.hidden = false;
    this.cutLine.className = `cut-line ${axis} ${snap ? 'snap' : ''}`;
    const at = `${a + (b - a) * part}px`;
    Object.assign(this.cutLine.style, x ? { left: at, top: '0' } : { top: at, left: '0' });
    this.cutLine.firstChild.textContent = `${Math.round(part * 100)} / ${Math.round((1 - part) * 100)}`;
  }

  onDown(e) {
    if (e.button !== 0) return;
    if (this.tool !== 'select') {
      if (!this.cutAt) return;
      const { axis, i, part, px } = this.cutAt;
      if (!this.setPage(L.cut(this.page, axis, i, part, px))) toast(t('editor.too_many'), 'error');
      this.onHover(e);
      return;
    }
    const frame = e.target.closest('.frame');
    this.pointer = true;
    addEventListener('pointerup', () => setTimeout(() => { this.pointer = false; }), { once: true });
    if (frame) this.dragItem(e, frame.dataset.id, e.target.dataset.dir);
    else this.dragArea(e);
  }

  track(e, move, done) {
    e.preventDefault();
    const stop = (ev, ok) => { removeEventListener('pointermove', move); removeEventListener('pointerup', up); removeEventListener('pointercancel', no); removeEventListener('keydown', esc, true); done(ev, ok); };
    const up = (ev) => stop(ev, true), no = (ev) => stop(ev, false);
    const esc = (ev) => { if (ev.key === 'Escape') { ev.stopPropagation(); stop(ev, false); } };
    addEventListener('pointermove', move); addEventListener('pointerup', up); addEventListener('pointercancel', no); addEventListener('keydown', esc, true);
  }

  dragItem(e, id, dir) {
    if (this.sel !== id) this.pick(id);
    const it = this.page.items.find((i) => i.id === id), from = this.cellAt(e, this.geoOf(it.parent));
    // Where the containers were before the drag: the preview moves them.
    const boxes = dir || isContainer(it) ? [] : [...this.boxes.values()], home = it.parent || undefined;
    const grab = { x: from.x - it.x, y: from.y - it.y };
    let next = null, lastKey = '';
    this.track(e, (ev) => {
      const box = this.boxAt(ev, boxes), parent = dir ? home : box?.id;
      const c = this.cellAt(ev, dir ? this.geoOf(home) : box), cols = this.colsOf(parent);
      const r = { x: it.x, y: it.y, w: Math.min(it.w, cols), h: it.h, parent };
      if (!dir) { r.x = Math.max(0, Math.min(cols - r.w, c.x - Math.min(grab.x, r.w - 1))); r.y = Math.max(0, c.y - (parent === home ? grab.y : 0)); }
      else {
        if (dir.includes('e')) r.w = Math.max(1, Math.min(cols, c.x + 1) - it.x);
        if (dir.includes('s')) r.h = Math.max(1, c.y + 1 - it.y);
        if (dir.includes('w')) { r.x = Math.min(c.x, it.x + it.w - 1); r.w = it.x + it.w - r.x; }
        if (dir.includes('n')) { r.y = Math.min(c.y, it.y + it.h - 1); r.h = it.y + it.h - r.y; }
      }
      const key = JSON.stringify(r);
      if (key === lastKey) return;
      if (!lastKey && r.x === it.x && r.y === it.y && r.w === it.w && r.h === it.h && parent === home) return;
      lastKey = key;
      next = L.place(this.page, { ...it, ...r });
      this.dragging = 'item';
      this.el.classList.add('dragging');
      if (next) this.render(next);
    }, (ev, ok) => {
      this.dragging = null;
      this.el.classList.remove('dragging');
      if (ok && next) { this.setPage(next); this.drawSide(); } else this.render();
    });
  }

  colsOf(parent) { return parent ? this.page.items.find((i) => i.id === parent).w : this.page.grid.columns.length; }

  dragArea(e) {
    const a = this.cellAt(e);
    this.sel = null;
    const set = (b) => { this.area = { x: Math.min(a.x, b.x), y: Math.min(a.y, b.y), w: Math.abs(a.x - b.x) + 1, h: Math.abs(a.y - b.y) + 1 }; this.drawOverlay(this.page); };
    set(a);
    this.track(e, (ev) => set(this.cellAt(ev)), (_, ok) => {
      if (!ok || !L.isFree(this.page, this.area)) this.area = null;
      this.panel = 'library';
      this.render(); this.drawSide();
    });
  }

  dragTrack(e, axis, i) {
    e.stopPropagation();
    const x = axis === 'columns', geo = x ? this.geo.cols : this.geo.rows, start = x ? e.clientX : e.clientY;
    const tracks = this.page.grid[axis], a = L.parseTrack(tracks[i]), b = tracks[i + 1] && L.parseTrack(tracks[i + 1]);
    const size = (k) => geo[k][1] - geo[k][0];
    const before = this.page;
    this.dragging = 'track';
    let page = null;
    this.track(e, (ev) => {
      const d = (x ? ev.clientX : ev.clientY) - start, next = [...tracks];
      if (a.u === 'fr' && b?.u === 'fr') {
        const total = size(i) + size(i + 1), px = Math.max(16, Math.min(total - 16, size(i) + d)), fr = a.n + b.n;
        next[i] = L.track(fr * px / total, 'fr'); next[i + 1] = L.track(fr * (1 - px / total), 'fr');
      } else if (a.u === 'fr' && b) next[i + 1] = L.track(Math.max(16, size(i + 1) - d), 'px');
      else next[i] = L.track(Math.max(16, size(i) + d), 'px');
      page = { ...before, grid: { ...before.grid, [axis]: next } };
      this.render(page);
    }, (_, ok) => { this.dragging = null; if (ok && page) this.setPage(page); else this.render(); });
  }

  trackMenu(anchor, axis, i) {
    const cur = L.parseTrack(this.page.grid[axis][i]), x = axis === 'columns', geo = (x ? this.geo.cols : this.geo.rows)[i];
    const set = (n, u) => { const tr = [...this.page.grid[axis]]; tr[i] = L.track(n, u); this.setPage({ ...this.page, grid: { ...this.page.grid, [axis]: tr } }, `track${axis}${i}`); };
    const num = h('input', { type: 'number', min: 0.1, step: 'any', value: cur.u === 'auto' ? '' : cur.n, disabled: cur.u === 'auto', 'aria-label': t('editor.size'), oninput: () => { if (num.value > 0) set(Number(num.value), unit.value); } });
    const unit = select(cur.u, [['fr', t('editor.unit_fr')], ['px', t('editor.unit_px')], ['auto', t('editor.unit_auto')]], (u) => {
      num.disabled = u === 'auto';
      num.value = u === 'auto' ? '' : u === 'fr' ? 1 : Math.round(geo[1] - geo[0]);
      set(Number(num.value) || 1, u);
    }, { 'aria-label': t('editor.unit') });
    const act = (fn, err) => () => { pop.close(); if (!this.setPage(fn())) toast(t(err), 'error'); };
    const size = this.page.grid[axis][i];
    const pop = popover(anchor, [h('div', { class: 'track-size' }, num, unit), h('div', { class: 'menu' },
      h('button', { type: 'button', onclick: act(() => L.insertTrack(this.page, axis, i, size), 'editor.too_many') }, ico('plus', 16), t(x ? 'editor.insert_left' : 'editor.insert_above')),
      h('button', { type: 'button', onclick: act(() => L.insertTrack(this.page, axis, i + 1, size), 'editor.too_many') }, ico('plus', 16), t(x ? 'editor.insert_right' : 'editor.insert_below')),
      h('button', { type: 'button', onclick: act(() => L.cut(this.page, axis, i, 0.5, geo[1] - geo[0]), 'editor.too_many') }, ico('scissors', 16), t('editor.halve')),
      h('button', { type: 'button', class: 'danger', onclick: act(() => L.removeTrack(this.page, axis, i), 'editor.track_used') }, ico('trash-2', 16), t(x ? 'editor.delete_column' : 'editor.delete_row')))], 'track-pop');
  }

  onKey(e) {
    if (document.querySelector('dialog[open]')) return;
    const typing = e.target.closest?.('input,textarea,select');
    const mod = e.ctrlKey || e.metaKey;
    if (mod && e.code === 'KeyS') { e.preventDefault(); if (this.dirty()) this.save(); return; }
    if (typing) return;
    if (mod && e.code === 'KeyZ') { e.preventDefault(); e.shiftKey ? this.redo() : this.undo(); return; }
    if (mod && e.code === 'KeyD' && this.sel) { e.preventDefault(); this.duplicate(); return; }
    if (mod || e.altKey) return;
    const tool = { KeyV: 'select', KeyC: 'columns', KeyR: 'rows' }[e.code];
    if (tool) { this.setTool(tool); return; }
    if (e.key === 'Escape') { if (this.tool !== 'select') this.setTool('select'); else if (this.sel || this.area) this.pick(null); return; }
    const it = this.page.items.find((i) => i.id === this.sel);
    if (!it) return;
    if (e.key === 'Delete' || e.key === 'Backspace') { e.preventDefault(); this.remove(it.id); return; }
    const d = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key];
    if (!d) return;
    e.preventDefault();
    const r = e.shiftKey ? { ...it, w: it.w + d[0], h: it.h + d[1] } : { ...it, x: it.x + d[0], y: it.y + d[1] };
    if (r.x < 0 || r.y < 0 || r.w < 1 || r.h < 1 || r.x + r.w > this.colsOf(it.parent)) return;
    this.setPage(L.place(this.page, r));
    this.drawSide();
    this.overlay.querySelector('.frame.active')?.focus();
  }

  // --- actions ---
  add(info, at) {
    const parent = info.container ? undefined : at ? at.parent : this.into, cols = this.colsOf(parent);
    // Suggested sizes are for 12 columns; keep the proportion on other grids.
    const w = Math.max(1, Math.min(cols, Math.round(info.size.w * this.page.grid.columns.length / 12))), hh = info.size.h;
    let r;
    if (parent) {
      const box = L.inside(this.page, this.page.items.find((i) => i.id === parent));
      r = { ...(at ? { x: Math.min(at.x, cols - w), y: at.y } : L.findSpot(box, w, hh) || { x: 0, y: Math.max(0, ...box.items.map((i) => i.y + i.h)) }), w, h: hh, parent };
    } else if (at) r = { x: Math.min(at.x, cols - w), y: at.y, w, h: hh };
    else if (this.area && (this.area.w > 1 || this.area.h > 1)) r = this.area;
    else if (this.area) { r = { ...this.area, w, h: hh }; if (!L.isFree(this.page, r)) r = this.area; }
    else r = { ...(L.findSpot(this.page, w, hh) || { x: 0, y: Math.max(0, ...this.page.items.filter((i) => !i.parent).map((i) => i.y + i.h)) }), w, h: hh };
    const item = { id: Math.random().toString(16).slice(2, 14), widget: info.id, title: '', icon: '', href: '', ...r, options: {}, style: { card: '', accent: '', align: '', header: '' } };
    const next = L.place(this.page, item);
    if (!next) { toast(t('editor.too_many'), 'error'); return; }
    this.area = null; this.into = undefined;
    this.sel = item.id;
    this.setPage(next);
    this.drawSide();
  }

  duplicate() {
    const it = this.page.items.find((i) => i.id === this.sel);
    const level = it.parent ? L.inside(this.page, this.page.items.find((i) => i.id === it.parent)) : this.page;
    const spot = L.findSpot(level, it.w, it.h) || { x: it.x, y: Math.max(...level.items.filter((i) => !i.parent).map((i) => i.y + i.h)) };
    const twin = (i, more) => ({ ...clone(i), ...more, id: Math.random().toString(16).slice(2, 14), copy_of: i.copy_of || i.id });
    const copy = twin(it, spot), kids = this.page.items.filter((i) => i.parent === it.id).map((i) => twin(i, { parent: copy.id }));
    const next = L.place(this.page, copy);
    if (this.setPage(next && { ...next, items: [...next.items, ...kids] })) this.sel = copy.id; else toast(t('editor.too_many'), 'error');
    this.drawSide();
  }

  // fit gives a widget exactly the rows its content needs.
  fit(id) {
    const view = this.board.views.get(id), it = this.page.items.find((i) => i.id === id);
    if (!view || !it) return;
    if (view.container && view.kids) {
      const n = L.titleRows(this.page, it.y) + Math.max(...this.page.items.filter((i) => i.parent === id).map((i) => i.y + i.h));
      this.setPage(L.place(this.page, { ...it, h: n }));
      return this.drawSide();
    }
    const s = view.el.style, before = [s.alignSelf, s.height];
    s.setProperty('--zoom', 1);
    s.alignSelf = 'start'; s.height = 'auto';
    const need = view.el.offsetHeight;
    [s.alignSelf, s.height] = before;
    const { rows, gap: pageGap } = this.page.grid, fallback = L.parseTrack(rows.at(-1)).n || 84, geo = this.geoOf(it.parent), gap = geo.gap ?? pageGap;
    let hgt = 0, n = 0;
    while (hgt < need - 1 && it.y + n < L.MAX_ROWS) { const g = geo.rows[it.y + n]; hgt += (n ? gap : 0) + (g ? g[1] - g[0] : fallback); n++; }
    if (n !== it.h) this.setPage(L.place(this.page, { ...it, h: n }));
    view.scale();
    this.drawSide();
  }

  remove(id) { this.sel = null; if (!this.setPage(L.release(this.page, id))) toast(t('editor.too_many'), 'error'); this.drawSide(); }

  async save(force) {
    try {
      const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
      if (!same(this.page, this.base.page)) {
        const saved = await api('PUT', `/api/pages/${this.page.id}`, { ...this.page, version: force || this.page.version });
        this.base.page = clone(saved); this.page = saved;
      }
      if (!same(this.settings, this.base.settings)) this.base.settings = clone(this.settings = await api('PUT', '/api/settings', this.settings));
      toast(t('editor.saved'));
      this.finish(true);
    } catch (e) {
      if (e.code !== 'conflict') return showError(e);
      if (await confirmBox(t('editor.conflict'), t('editor.conflict_text'), t('editor.overwrite'))) {
        const cur = await api('GET', `/api/pages/${this.page.id}`).catch(showError);
        if (cur) this.save(cur.version);
      }
    }
  }

  async cancel() {
    if (this.dirty() && !await confirmBox(t('editor.discard'), t('editor.discard_text'), t('editor.discard_ok'))) return;
    this.finish(false);
  }

  finish(saved) {
    state.settings = this.base.settings;
    removeEventListener('keydown', this.keys); removeEventListener('beforeunload', this.leave);
    this.ro.disconnect(); this.board.destroy(); this.el.remove();
    this.onExit(saved);
  }

  // refreshModules is called when widget files change.
  refreshModules() { this.board.reload(); this.drawSide(); }

  // --- side panels ---
  drawSide() {
    const it = this.page.items.find((i) => i.id === this.sel);
    const scroll = this.sideKey === (it?.id || this.panel) ? this.side.scrollTop : 0;
    this.sideKey = it?.id || this.panel;
    fill(this.side, it ? this.inspector(it) : this[`${this.panel}Panel`]());
    this.side.scrollTop = scroll;
  }

  section(title, ...body) { return h('section', { class: 'panel-section' }, title && h('h3', {}, title), body); }

  inspector(it) {
    const info = widgetInfo(it.widget), id = it.id;
    const cur = () => this.page.items.find((i) => i.id === id);
    const set = (k) => (v) => this.patchItem(id, { [k]: v }, k + id);
    const style = (k) => (v) => this.patchItem(id, { style: { ...cur().style, [k]: v } }, `style${k}${id}`);
    const later = debounce((v) => { if (!cur()) return; this.patchItem(id, { options: v }, `opt${id}`); this.redrawBlocks?.(); }, 350);
    this.redrawBlocks = null;
    const place = (k, min, max) => field(t(`editor.pos_${k}`), numberInput(it[k] + (k === 'x' || k === 'y' ? 1 : 0), (v) => {
      if (v === null) return;
      const r = { ...cur(), [k]: v - (k === 'x' || k === 'y' ? 1 : 0) };
      if (r.x < 0 || r.y < 0 || r.w < 1 || r.h < 1 || r.x + r.w > this.colsOf(r.parent)) return;
      this.setPage(L.place(this.page, r), `pos${id}`);
    }, { min, max, step: 1 }));
    const box = isContainer(it), name = (i) => i.title || i.options?.name || i.options?.text || widgetInfo(i.widget)?.name || i.widget;
    // Moves a widget into a container, or out of it onto the page.
    const move = (item, parent) => {
      const level = parent ? L.inside(this.page, this.page.items.find((i) => i.id === parent)) : this.page, w = Math.min(item.w, level.grid.columns.length);
      const spot = L.findSpot(level, w, item.h) || { x: 0, y: Math.max(0, ...level.items.filter((i) => !i.parent).map((i) => i.y + i.h)) };
      if (!this.setPage(L.place(this.page, { ...item, ...spot, w, parent }))) toast(t('editor.too_many'), 'error');
      this.drawSide();
    };
    const boxes = this.page.items.filter(isContainer), kids = this.page.items.filter((i) => i.parent === id), free = this.page.items.filter((i) => !i.parent && !isContainer(i));
    return [
      h('div', { class: 'panel-title' }, modIcon(info?.icon, 'puzzle'), h('div', {}, h('h2', {}, info?.name || it.widget), h('p', {}, info?.description)), iconBtn(t('common.close'), 'x', () => this.pick(null))),
      h('div', { class: 'row' }, btn(t('editor.duplicate'), 'copy', () => this.duplicate(), 'small'), btn(t('editor.fit'), 'fold-vertical', () => this.fit(id), 'small', { title: t('editor.fit_help') }), info && !info.builtin && btn(t('editor.edit_widget'), 'code', () => openStudio(info.id), 'small'), btn(t('common.delete'), 'trash-2', () => this.remove(id), 'small danger')),
      box && this.section(t('box.inside'),
        kids.length > 0 && h('div', { class: 'rows' }, kids.map((k) => h('div', { class: 'row-item' }, h('div', { class: 'row-head' }, h('button', { type: 'button', class: 'row-name', onclick: () => this.pick(k.id) }, modIcon(k.icon || widgetInfo(k.widget)?.icon, 'puzzle'), h('span', {}, name(k))), iconBtn(t('box.take_out'), 'external-link', () => move(k, undefined), 'small'))))),
        h('div', { class: 'row' }, btn(t('box.add'), 'plus', () => { this.sel = null; this.panel = 'library'; this.into = id; this.render(); this.drawSide(); }, 'small')),
        free.length > 0 && select('', [['', t('box.move_in')], ...free.map((i) => [i.id, name(i)])], (v) => { const i = free.find((f) => f.id === v); if (i) move(i, id); }, { 'aria-label': t('box.move_in') }),
        h('p', { class: 'help' }, t('box.help')),
        toggle(t('box.lock'), it.style.fold === 'locked', (v) => { style('fold')(v ? 'locked' : ''); this.drawSide(); }),
        it.style.fold !== 'locked' && toggle(t('box.closed'), it.style.fold === 'closed', (v) => style('fold')(v ? 'closed' : ''))),
      info?.options.length ? this.section(t('editor.settings'), optionForm(info.options, it.options, later)) : null,
      info?.blocks?.length > 1 || info?.blocks?.[0]?.fields?.length > 1 ? this.section(t(info.blocks.length > 1 ? 'editor.blocks' : 'editor.fields'), this.blockLists(info, it.style, style, cur)) : null,
      !box && this.section(t('editor.header'),
        field(t('editor.title'), textInput(it.title, set('title'), { placeholder: info?.name || '', maxlength: 120 })),
        field(t('editor.icon'), iconInput(it.icon, set('icon'))),
        field(t('editor.link'), textInput(it.href, set('href'), { placeholder: 'https://…', spellcheck: 'false' })),
        toggle(t('editor.hide_header'), it.style.header === 'hide', (v) => style('header')(v ? 'hide' : ''))),
      this.section(t('editor.style'),
        field(t('look.density'), segmented(it.style.density || '', [['', t('form.default')], ['normal', t('look.density_normal')], ['compact', t('look.density_compact')]], style('density'), t('look.density'))),
        !box && field(t('editor.fold'), select(it.style.fold || '', [['', t('editor.fold_no')], ['open', t('editor.fold_open')], ['closed', t('editor.fold_closed')]], style('fold')), t('editor.fold_help')),
        !box && toggle(t('editor.scale'), it.style.scale === 'fit', (v) => style('scale')(v ? 'fit' : ''), t('editor.scale_help')),
        field(t('look.card'), select(it.style.card, [['', t('form.default')], ...['glass', 'solid', 'outline', 'plain'].map((c) => [c, t(`look.card_${c}`)])], style('card'))),
        field(t('look.accent'), colorInput(it.style.accent, style('accent'), { fallback: this.settings.accent })),
        !box && field(t('editor.align'), segmented(this.board.views.get(id)?.el.dataset.align || it.style.align || 'start', [['start', t('editor.align_start')], ['center', t('editor.align_center')], ['end', t('editor.align_end')]], style('align'), t('editor.align')))),
      this.section(t('editor.position'), !box && boxes.length > 0 && field(t('box.where'), select(it.parent || '', [['', t('box.page')], ...boxes.map((b) => [b.id, name(b)])], (v) => move(it, v || undefined))), h('div', { class: 'grid4' }, place('x', 1, 24), place('y', 1, 60), place('w', 1, 24), place('h', 1, 60)), h('p', { class: 'help' }, t('editor.keys_help'))),
    ];
  }

  // blockLists lets the blocks of a widget and the values in them be hidden and
  // moved. The values of a block are folded into its row; a widget of one block
  // shows only them. A block that an option switches on follows that option.
  blockLists(info, chosen, set, cur) {
    const parts = info.blocks;
    const fields = parts.flatMap((p) => p.fields || []);
    const store = (key, all, shown) => set(key)(shown.join('\n') === all.filter((x) => !x.hidden).map((x) => x.id).join('\n') ? undefined : shown);
    const values = new Map();
    const save = () => store('fields', fields, [...values.values()].flatMap((l) => l.shown()));
    for (const p of parts) values.set(p.id, this.orderList(p.fields || [], chosen.fields || [], save));
    const inside = (p) => p.fields?.length > 1 && values.get(p.id).el;
    if (parts.length < 2) return [inside(parts[0]), h('p', { class: 'help' }, t('editor.fields_help'))];
    const switched = (p) => {
      const at = info.options.findIndex((o) => o.key === p.option), o = info.options[at];
      if (!o) return {};
      const on = () => { const v = cur()?.options?.[o.key] ?? o.default; return !!v && v !== '0'; };
      const put = (v) => { this.patchItem(cur().id, { options: { ...cur().options, [o.key]: v } }); this.drawSide(); };
      return {
        off: () => !on(),
        turnOn: () => {
          if (o.type === 'bool') put(true);
          else if (o.default) put(o.default);
          else {
            toast(t('editor.block_needs', { name: o.label }));
            this.side.querySelector('.panel-section .form')?.children[at]?.querySelector('input, select, textarea')?.focus();
          }
        },
        turnOff: o.type === 'bool' && (() => put(false)),
      };
    };
    const blocks = this.orderList(parts.map((p) => ({ ...p, label: p.label || t(`studio.b_${p.type}`), by: switched(p) })), chosen.blocks || [], () => store('blocks', parts, blocks.shown()), inside);
    this.redrawBlocks = blocks.update;
    return [blocks.el, h('p', { class: 'help' }, t('editor.blocks_help'))];
  }

  // orderList draws rows that can be hidden and moved; `body` gives what unfolds
  // under a row. shown() returns the ids of the visible rows in their order; one
  // that is off only by its option (`by`) keeps its place there.
  orderList(entries, chosen, change, body) {
    chosen = chosen.filter((id) => entries.some((e) => e.id === id));
    const el = h('div', { class: 'rows sort-list' }), off = new Set(entries.filter((e) => (chosen.length ? !chosen.includes(e.id) : e.hidden)).map((e) => e.id));
    const place = (e) => { const i = chosen.indexOf(e.id); return i < 0 ? chosen.length : i; };
    const update = () => rows.forEach((r) => r.update());
    const changed = () => { update(); change(); };
    const rows = [...entries].sort((a, b) => place(a) - place(b)).map((e) => {
      const more = body?.(e) || null;
      const move = (d) => {
        const other = d < 0 ? row.previousElementSibling : row.nextElementSibling, focus = document.activeElement;
        if (!other) return;
        glide(el, () => (d < 0 ? other.before(row) : other.after(row)), row);
        focus?.focus();
        changed();
      };
      const unfold = () => {
        const open = row.classList.toggle('open');
        inner.hidden = !open;
        fold.setAttribute('aria-expanded', String(open));
        fill(fold, ico(open ? 'chevron-down' : 'chevron-right', 15));
      };
      const fold = more && iconBtn(t('editor.block_values', { name: e.label }), 'chevron-right', unfold, 'small'), inner = more && h('div', { class: 'row-body', hidden: true }, more);
      fold?.setAttribute('aria-expanded', 'false');
      const hiddenNow = () => off.has(e.id) || !!e.by?.off?.();
      const eye = iconBtn('', 'eye', () => {
        const show = hiddenNow();
        if (show ? off.delete(e.id) : !e.by?.turnOff) { if (!show) off.add(e.id); changed(); }
        if (show && e.by?.off?.()) e.by.turnOn();
        else if (!show && e.by?.turnOff) e.by.turnOff();
      }, 'small');
      const up = iconBtn(t('form.up'), 'arrow-up', () => move(-1), 'small'), down = iconBtn(t('form.down'), 'arrow-down', () => move(1), 'small');
      const head = h('div', { class: 'row-head' }, h('span', { class: 'sort-grip', title: t('page.drag'), 'aria-hidden': 'true' }, ico('grip-vertical', 16)), h('span', { class: 'row-name' }, e.label), fold, up, down, eye);
      const row = h('div', { class: 'row-item', dataset: { id: e.id } }, head, inner);
      head.addEventListener('pointerdown', (ev) => { const kept = [...el.children]; grab(ev, el, row, { drop: changed, cancel: () => glide(el, () => el.append(...kept)) }); });
      if (more) head.addEventListener('click', (ev) => { if (!row.dataset.dragged && !ev.target.closest('button')) unfold(); });
      row.update = () => {
        const hidden = hiddenNow(), label = t(hidden ? 'field.show' : 'field.hide', { name: e.label });
        row.classList.toggle('off', hidden);
        fill(eye, ico(hidden ? 'eye-off' : 'eye'));
        eye.title = label;
        eye.setAttribute('aria-label', label);
        eye.disabled = !hidden && entries.filter((x) => !off.has(x.id) && !x.by?.off?.()).length < 2; // one always stays
        up.disabled = !row.previousElementSibling;
        down.disabled = !row.nextElementSibling;
      };
      return row;
    });
    el.append(...rows);
    update();
    return { el, update, shown: () => [...el.children].map((r) => r.dataset.id).filter((id) => !off.has(id)) };
  }

  libraryPanel() {
    const list = h('div', { class: 'library' });
    const search = h('input', { type: 'search', placeholder: t('library.search'), 'aria-label': t('library.search'), oninput: () => draw() });
    const draw = () => {
      const q = search.value.trim().toLowerCase(), groups = new Map();
      for (const w of state.widgets) {
        if (q && !`${w.name} ${w.description} ${w.id}`.toLowerCase().includes(q)) continue;
        if (!groups.has(w.category)) groups.set(w.category, []);
        groups.get(w.category).push(w);
      }
      const order = ['basics', 'information', 'monitoring'];
      const rank = (c) => { const i = order.indexOf(c); return i < 0 ? 9 : i; };
      fill(list, groups.size ? [...groups].sort((a, b) => rank(a[0]) - rank(b[0]) || a[0].localeCompare(b[0])).map(([c, ws]) => {
        const key = `library.cat.${c}`, name = t(key);
        return [h('h3', {}, name === key ? c : name), h('div', { class: 'lib-grid' }, ws.map((w) => this.libraryCard(w)))];
      }) : h('p', { class: 'empty' }, t('library.nothing')));
    };
    draw();
    return [
      h('div', { class: 'panel-title' }, h('div', {}, h('h2', {}, t('editor.panel.library')), h('p', {}, this.into ? t('box.into', { name: this.page.items.find((i) => i.id === this.into)?.options?.text || widgetInfo('heading')?.name || '' }) : this.area ? t('library.into_area', { size: `${this.area.w}×${this.area.h}` }) : t('library.hint')))),
      h('div', { class: 'row' }, search, btn(t('library.new'), 'plus', () => openStudio(), 'small')),
      list,
      state.problems.length ? this.section(t('library.broken'), state.problems.map((p) => h('details', { class: 'problem' }, h('summary', {}, ico('triangle-alert', 15), p.file), h('pre', {}, p.error)))) : null,
    ];
  }

  libraryCard(w) {
    const el = h('button', { type: 'button', class: 'lib-card', title: w.description }, modIcon(w.icon, 'puzzle'), h('span', {}, w.name));
    let moved = false;
    el.addEventListener('pointerdown', (e) => {
      if (e.button !== 0 || e.pointerType === 'touch') return;
      moved = false;
      const x0 = e.clientX, y0 = e.clientY;
      let ghost, at = null;
      const boxes = w.container ? [] : [...this.boxes.values()];
      this.track(e, (ev) => {
        if (!ghost && Math.hypot(ev.clientX - x0, ev.clientY - y0) < 6) return;
        moved = true;
        ghost ??= document.body.appendChild(h('div', { class: 'drag-ghost' }, modIcon(w.icon, 'puzzle'), w.name));
        ghost.style.transform = `translate(${ev.clientX + 10}px, ${ev.clientY + 10}px)`;
        const r = this.canvas.getBoundingClientRect(), s = this.stage.getBoundingClientRect();
        const over = ev.clientX > s.left && ev.clientX < s.right && ev.clientY > s.top && ev.clientY < s.bottom && ev.clientY > r.top;
        const box = over && this.boxAt(ev, boxes), all = this.page.grid.columns.length;
        at = over ? { ...this.cellAt(ev, box || undefined), parent: box?.id } : null;
        const cols = this.colsOf(at?.parent), width = Math.max(1, Math.min(cols, Math.round(w.size.w * all / 12)));
        this.area = at && { x: Math.min(at.x, cols - width), y: at.y, w: width, h: Math.max(1, Math.min(w.size.h, (box || this.geo).rows.length - at.y)), parent: at.parent };
        if (box) this.area.y = Math.min(at.y, box.rows.length - 1);
        this.drawOverlay(this.page);
      }, (_, ok) => {
        ghost?.remove();
        if (!moved) return;
        this.area = null;
        if (ok && at) this.add(w, at); else this.drawOverlay(this.page);
      });
    });
    el.addEventListener('click', () => { if (!moved) this.add(w); moved = false; });
    return h('div', { class: 'lib-item' }, el, !w.builtin && iconBtn(t('editor.edit_widget'), 'pencil', () => openStudio(w.id), 'small'));
  }

  gridPanel() {
    const g = this.page.grid, count = this.page.items.length;
    const put = (k) => (v) => this.setPage({ ...this.page, grid: { ...this.page.grid, [k]: v } }, `grid${k}`);
    const columns = (cols) => { if (!this.setPage(L.setColumns(this.page, cols))) toast(t('editor.too_many'), 'error'); this.drawSide(); };
    const stepper = (n, lo, hi, set) => h('div', { class: 'stepper' }, iconBtn(t('form.less'), 'minus', () => set(n - 1), 'small', { disabled: n <= lo }), h('output', {}, n), iconBtn(t('form.more'), 'plus', () => set(n + 1), 'small', { disabled: n >= hi }));
    const rowUnit = g.rows.every((r) => r.endsWith('fr')) ? 'fill' : 'fixed';
    const px = L.parseTrack(g.rows.find((r) => r.endsWith('px')) || '84px').n;
    return [
      h('div', { class: 'panel-title' }, h('div', {}, h('h2', {}, t('editor.panel.grid')), h('p', {}, tn('grid.summary', count, { size: `${g.columns.length}×${g.rows.length}` })))),
      this.section(t('grid.presets'), h('div', { class: 'presets' }, PRESETS.map(([id, make]) => h('button', { type: 'button', class: 'preset', title: t(`grid.preset.${id}`), 'aria-label': t(`grid.preset.${id}`), onclick: () => columns(make()) },
        h('span', { class: 'preset-map', style: { gridTemplateColumns: make().map((c) => (c.endsWith('px') ? '1.6fr' : c)).join(' ') } }, make().map(() => h('i')))))), h('p', { class: 'help' }, t('grid.presets_help'))),
      this.section(t('grid.count'),
        h('div', { class: 'grid2' }, field(t('grid.columns'), stepper(g.columns.length, 1, L.MAX_COLS, (n) => columns(Array(n).fill('1fr')))),
          field(t('grid.rows'), stepper(g.rows.length, 1, L.MAX_ROWS, (n) => { const p = L.setRowCount(this.page, n); if (p.grid.rows.length === g.rows.length) toast(t('editor.track_used'), 'error'); else this.setPage(p); this.drawSide(); }))),
        field(t('grid.row_height'), segmented(rowUnit, [['fixed', t('grid.fixed')], ['fill', t('grid.fill')]], (v) => { put('rows')(g.rows.map(() => (v === 'fill' ? '1fr' : `${px}px`))); this.drawSide(); }, t('grid.row_height')), t('grid.row_height_help')),
        rowUnit === 'fixed' && field(t('grid.row_px'), range(px, (v) => put('rows')(this.page.grid.rows.map(() => `${v}px`)), { min: 20, max: 240, step: 2, unit: ' px' })),
        btn(t('grid.finer'), 'scissors', () => { if (!this.setPage(L.finer(this.page))) toast(t('grid.finer_no'), 'error'); this.drawSide(); }, 'small', { title: t('grid.finer_help') }), h('p', { class: 'help' }, t('grid.finer_help'))),
      this.section(t('grid.spacing'),
        field(t('grid.gap'), range(g.gap, put('gap'), { max: 60, unit: ' px' })), field(t('grid.padding'), range(g.padding, put('padding'), { max: 160, unit: ' px' })),
        field(t('grid.max_width'), numberInput(g.max_width || null, (v) => { if (!v || v >= 320) put('max_width')(v || 0); }, { min: 320, max: 6000, step: 20, placeholder: t('grid.full_width') }))),
      h('p', { class: 'help' }, t('grid.cut_help')),
    ];
  }

  lookPanel() {
    const own = !!this.page.background, bg = this.page.background || this.settings.background;
    const setBg = (patch, redraw) => {
      const next = { ...(this.page.background || this.settings.background), ...patch };
      this.commit(this.page.background ? { page: { ...this.page, background: next } } : { settings: { ...this.settings, background: next } }, `bg${Object.keys(patch)}`);
      if (redraw) this.drawSide();
    };
    const setS = (k) => (v) => this.commit({ settings: { ...this.settings, [k]: v } }, `set${k}`);
    const effects = state.plugins.filter((p) => p.kind === 'effect'), effect = effects.find((p) => p.id === bg.effect);
    const samples = [['#0b2b33', '#13474b', '#d9764f'], ['#1b2735', '#090a0f'], ['#f6d5b8', '#e8a0a0', '#7d7fa8'], ['#d7e8dc', '#a9cfc6', '#6fa6b3'], ['#2d1e2f', '#7a3b46', '#e2915c'], ['#101418', '#2c3a2f', '#7c9a5e']];
    const colors = bg.colors || [];
    return [
      h('div', { class: 'panel-title' }, h('div', {}, h('h2', {}, t('editor.panel.look')), h('p', {}, t('look.hint')))),
      this.section(t('look.background'),
        toggle(t('look.own'), own, (v) => { this.setPage({ ...this.page, background: v ? clone(this.settings.background) : null }); this.drawSide(); }),
        field('', segmented(bg.type, [['gradient', t('look.gradient')], ['color', t('look.color')], ['image', t('look.image')]], (v) => setBg({ type: v }, true), t('look.background'))),
        bg.type === 'color' && field(t('look.color'), colorInput(bg.color, (v) => setBg({ color: v }), { fallback: '#10292f' })),
        bg.type === 'gradient' && [
          h('div', { class: 'swatches' }, h('button', { type: 'button', class: 'swatch theme', title: t('look.theme_gradient'), 'aria-label': t('look.theme_gradient'), onclick: () => setBg({ colors: [] }, true) }),
            samples.map((s) => h('button', { type: 'button', class: 'swatch', 'aria-label': s.join(', '), style: { backgroundImage: gradient({ colors: s, angle: 135 }) }, onclick: () => setBg({ colors: s }, true) }))),
          colors.map((c, i) => h('div', { class: 'with-btn' }, colorInput(c, (v) => setBg({ colors: this.bgColors().map((o, k) => (k === i ? v : o)) }), { clearable: false }), iconBtn(t('common.delete'), 'x', () => setBg({ colors: this.bgColors().filter((_, k) => k !== i) }, true), 'small'))),
          colors.length < 6 && btn(t('look.add_color'), 'plus', () => setBg({ colors: [...colors, '#2f7f86'] }, true), 'small ghost'),
          field(t('look.angle'), range(bg.angle, (v) => setBg({ angle: v }), { max: 360, step: 5, unit: '°' })),
          toggle(t('look.animate'), bg.animate, (v) => setBg({ animate: v }))],
        bg.type === 'image' && [this.imagePicker(bg, setBg), field(t('look.fit'), select(bg.fit, ['cover', 'contain', 'tile'].map((f) => [f, t(`look.fit_${f}`)]), (v) => setBg({ fit: v })))]),
      this.section(t('look.effect'),
        h('div', { class: 'effects' }, [['', t('look.no_effect'), ''], ...effects.map((p) => [p.id, p.name, p.description])].map(([id, name, d]) => h('button', { type: 'button', class: 'chip', title: d || undefined, 'aria-pressed': String((effect?.id || '') === id), onclick: () => setBg({ effect: id, params: {} }, true) }, name))),
        effect && optionForm(effect.options, bg.params || {}, (v) => setBg({ params: v }))),
      this.section(t('look.filters'), [['blur', 60, ' px'], ['brightness', 160, '%'], ['saturation', 200, '%'], ['dim', 90, '%'], ['vignette', 100, '%'], ['grain', 100, '%']].map(([k, max, unit]) => field(t(`look.${k}`), range(bg[k], (v) => setBg({ [k]: v }), { max, unit })))),
      this.section(t('look.cards'),
        field(t('look.density'), segmented(this.settings.density || '', [['', t('look.density_normal')], ['compact', t('look.density_compact')]], setS('density'), t('look.density')), t('look.density_help')),
        field(t('look.card'), segmented(this.settings.card, ['glass', 'solid', 'outline', 'plain'].map((c) => [c, t(`look.card_${c}`)]), setS('card'), t('look.card'))),
        field(t('look.card_opacity'), range(this.settings.card_opacity, setS('card_opacity'), { unit: '%' })),
        field(t('look.radius'), range(this.settings.radius, setS('radius'), { max: 40, unit: ' px' })),
        field(t('look.accent'), colorInput(this.settings.accent, setS('accent'), { clearable: false }))),
    ];
  }

  bgColors() { return (this.page.background || this.settings.background).colors; }

  imagePicker(bg, setBg) {
    const grid = h('div', { class: 'uploads' });
    const file = h('input', { type: 'file', accept: 'image/*', class: 'offscreen', onchange: async () => {
      if (!file.files[0]) return;
      try { const a = await uploadImage(file.files[0]); setBg({ image: `/uploads/${a.id}` }, true); } catch (e) { showError(e); }
    } });
    const load = async () => {
      const assets = await api('GET', '/api/assets').catch(() => []);
      fill(grid, assets.filter((a) => a.size > 20000 || bg.image === `/uploads/${a.id}`).map((a) => h('button', { type: 'button', class: 'upload', title: a.name, 'aria-pressed': String(bg.image === `/uploads/${a.id}`), onclick: () => setBg({ image: `/uploads/${a.id}` }, true), oncontextmenu: (e) => {
        e.preventDefault();
        menu(e.currentTarget, [{ label: t('common.delete'), icon: 'trash-2', danger: true, run: async () => { try { await api('DELETE', `/api/assets/${a.id}`); load(); } catch (x) { showError(x); } } }]);
      } }, h('img', { src: `/uploads/${a.id}`, alt: a.name, loading: 'lazy' }))));
    };
    load();
    return [field(t('look.image_url'), textInput(bg.image, (v) => setBg({ image: v.trim() }), { placeholder: 'https://…', spellcheck: 'false' })), btn(t('form.upload'), 'upload', () => file.click(), 'small'), file, grid];
  }

  pagePanel() {
    const set = (k) => (v) => this.setPage({ ...this.page, [k]: v }, `page${k}`);
    const revs = h('div', { class: 'revisions' });
    api('GET', `/api/pages/${this.page.id}/revisions`).then((list) => fill(revs, list.length ? list.slice(0, 20).map((r) => h('div', { class: 'revision' },
      h('div', {}, h('b', {}, new Intl.DateTimeFormat(currentLang(), { dateStyle: 'medium', timeStyle: 'short' }).format(r.created_at * 1000)), h('small', {}, `${r.columns}×${r.rows} · ${tn('page.widgets', r.items)} · ${r.actor === 'browser' ? t('page.by_browser') : r.actor}`)),
      btn(t('page.restore'), 'history', () => this.restore(r.id), 'small'))) : h('p', { class: 'empty' }, t('page.no_history')))).catch(showError);
    return [
      h('div', { class: 'panel-title' }, h('div', {}, h('h2', {}, t('editor.panel.page')), h('p', {}, `/p/${this.page.slug}`))),
      this.section('', field(t('page.title'), textInput(this.page.title, set('title'), { maxlength: 80 })), field(t('editor.icon'), iconInput(this.page.icon, set('icon'))), field(t('page.slug'), textInput(this.page.slug, set('slug'), { maxlength: 60, spellcheck: 'false' }), t('page.slug_help'))),
      this.section(t('page.history'), h('p', { class: 'help' }, t('page.history_help')), revs),
      state.pages.length > 1 && this.section('', btn(t('page.delete'), 'trash-2', async () => {
        if (!await confirmBox(t('page.delete'), t('page.delete_text', { title: this.base.page.title }), t('common.delete'))) return;
        try { await api('DELETE', `/api/pages/${this.page.id}`); this.finish(true); } catch (e) { showError(e); }
      }, 'danger')),
    ];
  }

  async restore(rev) {
    if (this.dirty() && !await confirmBox(t('page.restore'), t('editor.discard_text'), t('page.restore'))) return;
    try {
      await api('POST', `/api/pages/${this.page.id}/revisions/${rev}/restore`, {});
      toast(t('page.restored'));
      this.finish(true);
    } catch (e) { showError(e); }
  }
}
