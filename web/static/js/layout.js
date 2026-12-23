// Pure grid arithmetic: no DOM, so it can be tested on its own.
export const MAX_COLS = 24, MAX_ROWS = 60;

export const overlaps = (a, b) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
export const parseTrack = (s) => (s === 'auto' ? { n: 0, u: 'auto' } : { n: parseFloat(s), u: s.endsWith('fr') ? 'fr' : 'px' });
export const track = (n, u) => (u === 'auto' ? 'auto' : `${u === 'px' ? Math.max(8, Math.round(n)) : Math.max(0.05, Math.round(n * 1000) / 1000)}${u}`);

// Items inside a container carry its id in `parent` and count x and y from its
// corner. The functions below work on the page itself; `top` lets the insides
// of the containers follow.
const kidsOf = (page, id) => page.items.filter((i) => i.parent === id);
const tops = (page) => page.items.filter((i) => !i.parent);

function top(fn, scale) {
  return (page, ...args) => {
    const kids = page.items.filter((i) => i.parent);
    if (!kids.length) return fn(page, ...args);
    const next = fn({ ...page, items: tops(page) }, ...args);
    if (!next) return next;
    const width = new Map(page.items.map((i) => [i.id, i.w]));
    return { ...next, items: next.items.flatMap((i) => [i, ...refit(kidsOf(page, i.id), width.get(i.id), i.w, scale)]) };
  };
}

// refit keeps the insides of a container valid after its width changed. With
// scale they keep their proportions, otherwise their size.
function refit(kids, from, to, scale) {
  if (from === to || !kids.length) return kids;
  const out = [];
  for (const it of [...kids].sort((a, b) => a.y - b.y || a.x - b.x)) {
    const w = Math.max(1, Math.min(to, scale ? Math.round(it.w * to / from) : it.w));
    const moved = { ...it, w, x: Math.max(0, Math.min(to - w, scale ? Math.round(it.x * to / from) : it.x)) };
    let hit;
    while ((hit = out.find((o) => overlaps(o, moved)))) moved.y = hit.y + hit.h;
    out.push(moved);
  }
  return out;
}

const bottom = (items) => Math.max(0, ...items.map((i) => i.y + i.h));

// titleRows is how many rows from `y` on a container needs for its title.
export function titleRows(page, y) {
  const { rows, gap } = page.grid;
  let n = 0, px = -gap;
  do {
    const { n: size, u } = parseTrack(rows[Math.min(y + n, rows.length - 1)]);
    px += gap + (u === 'px' ? size : 40);
    n++;
  } while (px < 40);
  return n;
}

// inside is the grid of a container as a page of its own.
export function inside(page, box) {
  const items = kidsOf(page, box.id).map((i) => ({ ...i, parent: undefined })), n = Math.max(1, bottom(items), items.length ? box.h - titleRows(page, box.y) : 1);
  return { grid: { columns: Array(box.w).fill('1fr'), rows: Array(n).fill('1fr'), gap: Math.min(page.grid.gap, 10), padding: 0 }, items };
}

// place puts `moved` on the page or into the container it names as parent.
// The container grows when its items need more rows.
export function place(page, moved) {
  const old = page.items.find((i) => i.id === moved.id);
  if (!moved.parent) {
    const kids = kidsOf(page, moved.id), next = push({ ...page, items: page.items.filter((i) => i !== old || !old.parent) }, moved);
    if (!next || !kids.length || old.w === moved.w) return next;
    return grown({ ...next, items: [...next.items.filter((i) => i.parent !== moved.id), ...refit(kids, old.w, moved.w)] }, moved.id, bottom(kids));
  }
  const rest = { ...page, items: page.items.filter((i) => i.id !== moved.id) }, box = rest.items.find((i) => i.id === moved.parent);
  if (!box) return null;
  const was = bottom(kidsOf(page, box.id));
  const w = Math.min(moved.w, box.w), it = { ...moved, w, x: Math.max(0, Math.min(box.w - w, moved.x)) };
  const next = pushItems({ ...inside(rest, box), items: kidsOf(rest, box.id) }, it);
  return next && grown({ ...rest, items: [...rest.items.filter((i) => i.parent !== box.id), ...next.items] }, box.id, was);
}

// grown gives a container room for its rows; one that was made lower than its
// contents on purpose only grows by what was added.
function grown(page, id, was) {
  const box = page.items.find((i) => i.id === id), need = bottom(kidsOf(page, id)), title = titleRows(page, box.y);
  const h = Math.max(box.h, was && box.h - title < was ? box.h + Math.max(0, need - was) : title + need);
  return h === box.h ? page : push(page, { ...box, h });
}

// release takes a container away and leaves its items on the page.
export function release(page, id) {
  const box = page.items.find((i) => i.id === id), kids = kidsOf(page, id).sort((a, b) => a.y - b.y || a.x - b.x);
  let next = { ...page, items: page.items.filter((i) => i.id !== id && i.parent !== id) };
  for (const it of kids) if (next) { const { parent, ...rest } = it; next = push(next, { ...rest, x: box.x + it.x, y: box.y + it.y }); }
  return next;
}

// push puts `moved` where it is and shifts whatever it covers down, adding
// rows when needed. Returns null when the page would get too long.
export const push = top(pushItems);
function pushItems(page, moved) {
  const items = page.items.map((i) => (i.id === moved.id ? { ...i, ...moved } : { ...i }));
  if (!items.some((i) => i.id === moved.id)) items.push({ ...moved });
  const fixed = [items.find((i) => i.id === moved.id)];
  for (const it of items.filter((i) => i.id !== moved.id).sort((a, b) => a.y - b.y || a.x - b.x)) {
    let hit;
    while ((hit = fixed.find((f) => overlaps(f, it)))) it.y = hit.y + hit.h;
    fixed.push(it);
  }
  const need = Math.max(...items.map((i) => i.y + i.h)), rows = [...page.grid.rows];
  if (need > MAX_ROWS) return null;
  while (rows.length < need) rows.push(rows.at(-1).endsWith('fr') ? '84px' : rows.at(-1));
  return { ...page, grid: { ...page.grid, rows }, items };
}

const AXES = { columns: ['x', 'w', MAX_COLS], rows: ['y', 'h', MAX_ROWS] };

// cut splits a track in two; whatever crossed it now spans both parts.
export const cut = top(cutItems);
function cutItems(page, axis, index, part, px) {
  const [p, s, max] = AXES[axis], tracks = [...page.grid[axis]];
  if (tracks.length >= max) return null;
  const { n, u } = parseTrack(tracks[index]);
  const gap = page.grid.gap;
  const pieces = u === 'fr' ? [track(n * part, 'fr'), track(n * (1 - part), 'fr')]
    : [track((px - gap) * part, 'px'), track((px - gap) * (1 - part), 'px')];
  tracks.splice(index, 1, ...pieces);
  return { ...page, grid: { ...page.grid, [axis]: tracks }, items: shift(page.items, p, s, index, true) };
}

function shift(items, p, s, index, split) {
  return items.map((i) => {
    if (i[p] > index || (!split && i[p] === index)) return { ...i, [p]: i[p] + 1 };
    if (i[p] + i[s] > index) return { ...i, [s]: i[s] + 1 };
    return i;
  });
}

export const insertTrack = top(insertTrackItems);
function insertTrackItems(page, axis, index, size) {
  const [p, s, max] = AXES[axis], tracks = [...page.grid[axis]];
  if (tracks.length >= max) return null;
  tracks.splice(index, 0, size);
  return { ...page, grid: { ...page.grid, [axis]: tracks }, items: shift(page.items, p, s, index, false) };
}

// removeTrack returns null when a widget lives only in that track.
export const removeTrack = top(removeTrackItems);
function removeTrackItems(page, axis, index) {
  const [p, s] = AXES[axis], tracks = [...page.grid[axis]];
  if (tracks.length < 2 || page.items.some((i) => i[p] === index && i[s] === 1)) return null;
  tracks.splice(index, 1);
  const items = page.items.map((i) => (i[p] > index ? { ...i, [p]: i[p] - 1 } : i[p] + i[s] > index ? { ...i, [s]: i[s] - 1 } : i));
  return { ...page, grid: { ...page.grid, [axis]: tracks }, items };
}

// setColumns applies a new set of columns and keeps every widget as close to
// its old place and width as possible.
export const setColumns = top(setColumnsItems, true);
function setColumnsItems(page, columns) {
  const edges = (cols) => {
    const w = cols.map((c) => { const { n, u } = parseTrack(c); return u === 'fr' ? n * 100 : u === 'px' ? n : 100; });
    const total = w.reduce((a, b) => a + b, 0);
    let sum = 0;
    return [0, ...w.map((v) => (sum += v) / total)];
  };
  const from = edges(page.grid.columns), to = edges(columns);
  const near = (v, lo, hi) => { let best = lo; for (let i = lo; i <= hi; i++) if (Math.abs(to[i] - v) < Math.abs(to[best] - v)) best = i; return best; };
  let next = { ...page, grid: { ...page.grid, columns }, items: [] };
  for (const it of [...page.items].sort((a, b) => a.y - b.y || a.x - b.x)) {
    const x = near(from[it.x], 0, columns.length - 1), end = near(from[it.x + it.w], x + 1, columns.length);
    const moved = { ...it, x, w: end - x };
    let hit;
    while ((hit = next.items.find((o) => overlaps(o, moved)))) moved.y = hit.y + hit.h;
    next.items.push(moved);
  }
  const need = Math.max(0, ...next.items.map((i) => i.y + i.h));
  if (need > MAX_ROWS) return null;
  const rows = [...page.grid.rows];
  while (rows.length < need) rows.push(rows.at(-1));
  return { ...next, grid: { ...next.grid, rows } };
}

export const setRowCount = top(setRowCountItems);
function setRowCountItems(page, n) {
  const used = Math.max(1, ...page.items.map((i) => i.y + i.h)), rows = [...page.grid.rows];
  n = Math.max(used, Math.min(MAX_ROWS, n));
  while (rows.length < n) rows.push(rows.at(-1));
  rows.length = n;
  return { ...page, grid: { ...page.grid, rows } };
}

export function findSpot(page, w, h) {
  page = { ...page, items: tops(page) };
  for (let y = 0; y + h <= page.grid.rows.length; y++) {
    for (let x = 0; x + w <= page.grid.columns.length; x++) if (!page.items.some((i) => overlaps(i, { x, y, w, h }))) return { x, y };
  }
  return null;
}
export const isFree = (page, r) => r.x >= 0 && r.y >= 0 && r.x + r.w <= page.grid.columns.length && r.y + r.h <= page.grid.rows.length && !tops(page).some((i) => overlaps(i, r));

// finer halves every row, so widgets can be sized in smaller steps. Everything
// stays where it is. Returns null when the rows are too many or too low.
export const finer = top(finerItems);
function finerItems(page) {
  const { rows, gap } = page.grid;
  if (rows.length * 2 > MAX_ROWS || rows.some((r) => r.endsWith('px') && parseFloat(r) - gap < 16)) return null;
  const next = rows.flatMap((r) => {
    const { n, u } = parseTrack(r);
    if (u === 'px') { const half = Math.floor((n - gap) / 2); return [track(half, 'px'), track(n - gap - half, 'px')]; }
    return u === 'fr' ? [track(n / 2, 'fr'), track(n / 2, 'fr')] : [r, r];
  });
  return { ...page, grid: { ...page.grid, rows: next }, items: page.items.map((i) => ({ ...i, y: i.y * 2, h: i.h * 2 })) };
}

// fold draws a page with some items folded: they keep one row, the insides of a
// folded container disappear, and what is below moves up, but never further
// than the space that became free. Without folded items nothing changes.
export function fold(page, folded) {
  const items = tops(page);
  if (!items.some((i) => folded.has(i.id))) return page;
  const freed = page.grid.columns.map(() => 0), last = page.grid.columns.map(() => 0), out = [];
  let end = 0;
  for (const it of items.sort((a, b) => a.y - b.y || a.x - b.x)) {
    const cols = Array.from({ length: it.w }, (_, k) => it.x + k);
    const up = Math.min(Math.max(...cols.map((c) => freed[c])), ...cols.map((c) => freed[c] + it.y - last[c]));
    const h = folded.has(it.id) ? 1 : it.h;
    out.push({ ...it, y: it.y - up, h });
    end = Math.max(end, it.y - up + h);
    for (const c of cols) { freed[c] = up + it.h - h; last[c] = it.y + it.h; }
  }
  const rows = page.grid.rows.some((r) => r.endsWith('fr')) ? page.grid.rows : page.grid.rows.slice(0, Math.max(1, page.grid.rows.length - (bottom(items) - end)));
  return { ...page, grid: { ...page.grid, rows }, items: [...out, ...page.items.filter((i) => i.parent && !folded.has(i.parent))] };
}
