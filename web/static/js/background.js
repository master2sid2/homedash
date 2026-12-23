// The page background: fill, image filters, grain and an animated effect.
import { h } from './dom.js';

const canvasSafe = (c) => (/^#[0-9a-f]{3,8}$/i.test(c || '') ? c : '#ffffff');
export function rgba(hex, a) {
  let s = canvasSafe(hex).slice(1);
  if (s.length === 3) s = [...s].map((c) => c + c).join('');
  const n = parseInt(s.slice(0, 6), 16);
  return `rgba(${n >> 16},${(n >> 8) & 255},${n & 255},${Math.max(0, Math.min(1, a))})`;
}

const root = document.getElementById('bg');
const fillEl = h('div', { class: 'bg-fill' }), canvas = h('canvas'), blur = h('div', { class: 'bg-blur' }), shade = h('div', { class: 'bg-shade' }), grain = h('div', { class: 'bg-grain' });
root.append(fillEl, blur, canvas, shade, grain);
const pointer = { x: -9999, y: -9999 };
addEventListener('pointermove', (e) => { pointer.x = e.clientX; pointer.y = e.clientY; }, { passive: true });

const calm = matchMedia('(prefers-reduced-motion: reduce)');
let effect = null, wanted = '', raf = 0, last = 0;

export const gradient = (bg) => {
  const c = (bg.colors || []).filter(Boolean);
  if (!c.length) return '';
  return `linear-gradient(${bg.angle}deg, ${(c.length === 1 ? [c[0], c[0]] : c).join(', ')})`;
};

export function applyBackground(bg, accent, plugins) {
  fillEl.className = `bg-fill ${bg.type}`;
  const s = fillEl.style;
  s.background = ''; s.backgroundImage = ''; s.backgroundSize = ''; s.backgroundRepeat = '';
  if (bg.type === 'color') s.background = bg.color || '';
  if (bg.type === 'gradient') {
    const g = gradient(bg);
    if (g) s.backgroundImage = g;
    fillEl.classList.toggle('default', !g);
    fillEl.classList.toggle('animate', !!bg.animate);
  }
  if (bg.type === 'image' && bg.image) {
    s.backgroundImage = `url("${encodeURI(decodeURI(bg.image)).replace(/["\\()]/g, encodeURIComponent)}")`;
    s.backgroundSize = bg.fit === 'tile' ? 'auto' : bg.fit;
    s.backgroundRepeat = bg.fit === 'tile' ? 'repeat' : 'no-repeat';
  }
  s.filter = [bg.brightness !== 100 ? `brightness(${bg.brightness}%)` : '', bg.saturation !== 100 ? `saturate(${bg.saturation}%)` : ''].join(' ').trim();
  // A layer above blurs what is under it. Blurring the picture itself would
  // fade its edges, and hiding those means enlarging it.
  blur.hidden = !bg.blur;
  for (const p of ['backdrop-filter', '-webkit-backdrop-filter']) blur.style.setProperty(p, bg.blur ? `blur(${bg.blur}px)` : '');
  shade.style.setProperty('--dim', bg.dim / 100);
  shade.style.setProperty('--vignette', bg.vignette / 100);
  grain.style.opacity = bg.grain / 100 * 0.5;
  startEffect(bg, accent, plugins);
}

async function startEffect(bg, accent, plugins) {
  const plugin = plugins.find((p) => p.id === bg.effect && p.kind === 'effect');
  const params = Object.fromEntries((plugin?.options || []).map((o) => [o.key, bg.params?.[o.key] ?? o.default ?? '']));
  const key = plugin ? JSON.stringify([plugin.id, plugin.rev, params, accent]) : '';
  if (key === wanted) return;
  wanted = key;
  cancelAnimationFrame(raf);
  effect = null;
  canvas.getContext('2d').clearRect(0, 0, canvas.width, canvas.height);
  if (!plugin) return;
  try {
    const mod = await import(`/plugins/${plugin.id}/${plugin.script}?v=${plugin.rev}`);
    if (wanted !== key) return;
    effect = mod.default({ ctx: canvas.getContext('2d'), params, rgba, pointer, color: (a) => rgba(params.color || accent, a) });
    size();
    last = 0;
    raf = requestAnimationFrame(loop);
  } catch (e) { console.error(`effect ${plugin.id}`, e); }
}

function size() {
  if (!effect) return;
  const k = effect.scale || Math.min(devicePixelRatio, 1.5);
  canvas.width = Math.max(1, Math.round(innerWidth * k)); canvas.height = Math.max(1, Math.round(innerHeight * k));
  const soft = !!effect.scale;
  canvas.getContext('2d').setTransform(soft ? 1 : k, 0, 0, soft ? 1 : k, 0, 0);
  effect.resize(soft ? canvas.width : innerWidth, soft ? canvas.height : innerHeight);
}

function loop(now) {
  const dt = last ? Math.min(0.05, (now - last) / 1000) : 0.016;
  last = now;
  try { effect.frame(now / 1000, dt); } catch (e) { console.error('effect', e); effect = null; return; }
  if (!calm.matches) raf = requestAnimationFrame(loop); // reduced motion: one still frame
}

addEventListener('resize', () => { size(); if (effect && calm.matches) loop(performance.now()); });
document.addEventListener('visibilitychange', () => {
  cancelAnimationFrame(raf);
  last = 0;
  if (!document.hidden && effect) raf = requestAnimationFrame(loop);
});
