// Run with: node --test web/layout.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import * as L from './static/js/layout.js';

const page = (cols, rows, items) => ({ grid: { columns: Array(cols).fill('1fr'), rows: Array(rows).fill('80px'), gap: 10 }, items: items.map(([id, x, y, w, h]) => ({ id, x, y, w, h })) });
const at = (p, id) => { const i = p.items.find((o) => o.id === id); return [i.x, i.y, i.w, i.h]; };
const valid = (p) => p.items.every((a, i) => a.x >= 0 && a.x + a.w <= p.grid.columns.length && a.y + a.h <= p.grid.rows.length && p.items.slice(0, i).every((b) => !L.overlaps(a, b)));

test('cut keeps everything in place', () => {
  const p = L.cut(page(3, 2, [['a', 0, 0, 2, 1], ['b', 2, 0, 1, 1], ['c', 1, 1, 1, 1]]), 'columns', 1, 0.25, 100);
  assert.deepEqual(p.grid.columns, ['1fr', '0.25fr', '0.75fr', '1fr']);
  assert.deepEqual([at(p, 'a'), at(p, 'b'), at(p, 'c')], [[0, 0, 3, 1], [3, 0, 1, 1], [1, 1, 2, 1]]);
});
test('remove undoes insert and refuses used tracks', () => {
  const p = page(3, 2, [['a', 1, 0, 2, 1]]);
  assert.deepEqual(L.removeTrack(L.insertTrack(p, 'columns', 2, '1fr'), 'columns', 2), p);
  assert.equal(L.removeTrack(p, 'rows', 0), null);
});
test('push moves covered widgets down and adds rows', () => {
  const p = L.push(page(2, 2, [['a', 0, 0, 1, 1], ['b', 0, 1, 1, 1], ['c', 1, 0, 1, 2]]), { id: 'n', x: 0, y: 0, w: 2, h: 1 });
  assert.ok(valid(p));
  assert.deepEqual(at(p, 'n'), [0, 0, 2, 1]);
  assert.ok(p.grid.rows.length > 2);
});
test('new columns keep a valid page', () => {
  const p = page(12, 4, [['a', 0, 0, 4, 2], ['b', 4, 0, 8, 1], ['c', 11, 1, 1, 1], ['d', 0, 2, 6, 2]]);
  for (const n of [1, 3, 4, 6, 24]) assert.ok(valid(L.setColumns(p, Array(n).fill('1fr'))), `${n} columns`);
  assert.deepEqual(at(L.setColumns(p, Array(6).fill('1fr')), 'a'), [0, 0, 2, 2]);
});

test('folding one widget moves up only what it freed', () => {
  const p = page(4, 9, [['a', 0, 0, 2, 4], ['b', 2, 0, 2, 2], ['c', 0, 4, 2, 2], ['d', 0, 6, 4, 1]]);
  assert.equal(L.fold(p, new Set()), p);
  const f = L.fold(p, new Set(['a']));
  assert.ok(valid(f));
  assert.deepEqual([at(f, 'a'), at(f, 'c'), at(f, 'd')], [[0, 0, 2, 1], [0, 1, 2, 2], [0, 3, 4, 1]]);
  assert.equal(f.grid.rows.length, 6);
  const tall = L.fold(page(4, 6, [['a', 0, 0, 2, 4], ['b', 2, 0, 2, 4], ['d', 0, 4, 4, 1]]), new Set(['a']));
  assert.deepEqual(at(tall, 'd'), [0, 4, 4, 1], 'an open neighbour keeps its room');
});
test('random pages stay valid in any folded state', () => {
  let seed = 7;
  const rnd = (n) => (seed = (seed * 16807) % 2147483647) % n;
  for (let k = 0; k < 300; k++) {
    let p = page(12, 8, []);
    for (let i = 0; i < 9; i++) p = L.push(p, { id: `${rnd(4) ? 'w' : 's'}${i}`, x: rnd(8), y: rnd(10), w: 1 + rnd(4), h: 1 + rnd(4) });
    const closed = new Set(p.items.filter(() => rnd(2)).map((i) => i.id)), f = L.fold(p, closed);
    assert.ok(valid(f), JSON.stringify(p.items));
    for (const i of f.items) assert.ok(i.y <= p.items.find((o) => o.id === i.id).y);
  }
});
test('finer rows keep the heights', () => {
  const p = L.finer(page(2, 2, [['a', 0, 1, 1, 1]]));
  assert.deepEqual(p.grid.rows, ['35px', '35px', '35px', '35px']);
  assert.deepEqual(at(p, 'a'), [0, 2, 1, 2]);
  assert.equal(L.finer({ ...p, grid: { ...p.grid, rows: ['20px'] } }), null);
});

const kid = (id, parent, x, y, w, h) => ({ id, parent, x, y, w, h });
const box = (p, id) => p.items.filter((i) => i.parent === id);
const allValid = (p) => valid({ ...p, items: p.items.filter((i) => !i.parent) }) && p.items.filter((i) => !i.parent).every((b) => {
  const kids = box(p, b.id);
  return kids.every((k) => k.x >= 0 && k.y >= 0 && k.w > 0 && k.x + k.w <= b.w && !kids.some((o) => o !== k && L.overlaps(o, k)));
}) && p.items.every((i) => !i.parent || p.items.some((o) => o.id === i.parent && !o.parent));

test('a widget put into a container leaves the page and the container grows', () => {
  let p = page(12, 6, [['s1', 0, 0, 6, 1], ['a', 0, 1, 4, 2], ['b', 6, 0, 2, 3]]);
  p = L.place(p, { ...p.items[1], parent: 's1', x: 9, y: 0 });
  assert.deepEqual([at(p, 'a'), at(p, 's1'), at(p, 'b')], [[2, 0, 4, 2], [0, 0, 6, 3], [6, 0, 2, 3]]);
  p = L.place(p, { ...p.items.find((i) => i.id === 'b'), parent: 's1', x: 0, y: 0 });
  assert.ok(allValid(p));
  assert.equal(p.items.filter((i) => !i.parent).length, 1);
  p = L.place(p, { ...p.items.find((i) => i.id === 's1'), w: 3 });
  assert.ok(allValid(p), 'a narrower container keeps its widgets inside');
  p = L.place(p, { ...p.items.find((i) => i.id === 'b'), parent: undefined, x: 8, y: 0 });
  assert.ok(allValid(p));
  assert.equal(box(p, 's1').length, 1);
  p = L.release(p, 's1');
  assert.ok(allValid(p));
  assert.deepEqual(p.items.map((i) => i.id).sort(), ['a', 'b']);
});
test('containers fold with their insides and move as one', () => {
  let p = page(4, 9, [['s1', 0, 0, 4, 4], ['c', 0, 4, 4, 1]]);
  p.items.push(kid('a', 's1', 0, 0, 2, 3));
  const f = L.fold(p, new Set(['s1']));
  assert.deepEqual(f.items.map((i) => i.id), ['s1', 'c']);
  assert.deepEqual([at(f, 's1'), at(f, 'c')], [[0, 0, 4, 1], [0, 1, 4, 1]]);
  assert.equal(L.fold(p, new Set()), p);
  p = L.place(p, { ...p.items[0], y: 2 });
  assert.deepEqual(at(p, 'a'), [0, 0, 2, 3]);
  assert.equal(L.inside(p, p.items.find((i) => i.id === 's1')).grid.rows.length, 3);
  assert.equal(L.titleRows({ grid: { rows: ['20px', '20px', '84px'], gap: 14 } }, 0), 2);
});
test('grid changes keep what lies in containers valid', () => {
  let seed = 11;
  const rnd = (n) => (seed = (seed * 16807) % 2147483647) % n;
  for (let k = 0; k < 400; k++) {
    let p = page(12, 8, []);
    for (let i = 0; i < 4; i++) p = L.push(p, { id: `s${i}`, x: rnd(7), y: rnd(8), w: 2 + rnd(4), h: 1 + rnd(3) });
    for (let i = 0; i < 9; i++) p = L.place(p, { id: `w${i}`, x: rnd(8), y: rnd(6), w: 1 + rnd(4), h: 1 + rnd(3), parent: rnd(3) ? `s${rnd(4)}` : undefined });
    assert.ok(allValid(p));
    const count = p.items.length, pick = `w${rnd(9)}`;
    for (const next of [L.setColumns(p, Array(1 + rnd(24)).fill('1fr')), L.cut(p, 'columns', rnd(12), 0.5, 100), L.insertTrack(p, 'columns', rnd(12), '1fr'), L.removeTrack(p, 'columns', rnd(12)), L.finer(p), L.release(p, 's1'), L.fold(p, new Set(['s0', 'w1', 's2'])),
      L.place(p, { ...p.items.find((i) => i.id === pick), parent: `s${rnd(4)}`, x: rnd(4), y: rnd(4) })]) {
      if (!next) continue;
      assert.ok(allValid(next), JSON.stringify(next.items));
      assert.ok(next.items.length <= count);
    }
  }
});
