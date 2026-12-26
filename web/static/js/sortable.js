// Lists whose rows can be moved: by dragging, or by buttons with glide().
export const still = () => matchMedia('(prefers-reduced-motion: reduce)').matches;
const slide = (el, from) => el.animate([{ transform: from }, { transform: 'none' }], { duration: still() ? 0 : 200, easing: 'cubic-bezier(.2, .8, .3, 1)' });

// glide changes the order of the rows and lets each one travel from where it was
// to its new place. `lead` goes above the others, `skip` is moved by the pointer.
export function glide(list, change, lead, skip) {
  const before = new Map([...list.children].map((el) => [el, el.getBoundingClientRect().top]));
  change();
  for (const el of list.children) {
    if (el === skip || !before.has(el)) continue;
    el.getAnimations().forEach((a) => a.cancel());
    const d = before.get(el) - el.getBoundingClientRect().top;
    if (!d) continue;
    const a = slide(el, `translateY(${d}px)`);
    if (el === lead) { el.classList.add('lead'); a.finished.catch(() => {}).then(() => el.classList.remove('lead')); }
  }
}

// grab starts dragging a row on pointerdown: with the mouse anywhere but on a
// button, on a touch screen by the .sort-grip. A dragged row has data-dragged
// until its click event is over.
export function grab(e, list, el, { drop, cancel }) {
  const grip = e.target.closest('.sort-grip');
  if (e.button || e.target.closest('button') || (e.pointerType !== 'mouse' && !grip)) return;
  const startY = e.clientY, startTop = el.offsetTop;
  let dragging = false;
  const move = (ev) => {
    if (!dragging) {
      if (Math.abs(ev.clientY - startY) < 5) return;
      dragging = true;
      el.classList.add('dragging');
      el.dataset.dragged = '1';
      list.setPointerCapture?.(ev.pointerId);
    }
    const top = Math.max(0, Math.min(list.scrollHeight - el.offsetHeight, startTop + ev.clientY - startY));
    const others = [...list.children].filter((x) => x !== el), mid = startTop + ev.clientY - startY + el.offsetHeight / 2;
    // Compare with where the rows belong, not with where the animation has them.
    const next = others.find((x) => mid < x.offsetTop + x.offsetHeight / 2);
    if (next !== (el.nextElementSibling || undefined)) glide(list, () => list.insertBefore(el, next || null), null, el);
    el.style.transform = `translateY(${top - el.offsetTop}px)`;
  };
  const end = (ev) => {
    for (const [n, f] of [['pointermove', move], ['pointerup', end], ['pointercancel', end], ['keydown', esc]]) removeEventListener(n, f, true);
    if (!dragging) return;
    const from = el.style.transform;
    el.style.transform = '';
    el.classList.remove('dragging');
    slide(el, from);
    setTimeout(() => { delete el.dataset.dragged; });
    if (ev.type === 'pointerup') drop(); else cancel();
  };
  const esc = (ev) => { if (ev.key === 'Escape' && dragging) { ev.preventDefault(); ev.stopPropagation(); end(ev); } };
  addEventListener('pointermove', move, true); addEventListener('pointerup', end, true); addEventListener('pointercancel', end, true); addEventListener('keydown', esc, true);
}
