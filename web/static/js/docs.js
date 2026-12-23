// The module guide works without this file; it adds colours, copy buttons and
// the current place in the contents.
import { copyText } from './dom.js';

const YAML = [['com', /(?:^|(?<=\s))#.*/], ['expr', /\{\{.*?\}\}/], ['str', /"(?:[^"\\]|\\.)*"|'[^']*'/], ['key', /[\w$-]+(?=:(?:\s|$))/], ['num', /\b(?:true|false|null|\d[\d.]*(?:ms|s|m|h)?)\b/]];
const JS = [['com', /\/\/.*/], ['str', /"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'/], ['key', /\b(?:export|default|function|return|const|let|if|else|for|new)\b/], ['num', /\b\d[\d.]*\b/]];

const span = (type, text) => { const s = document.createElement('span'); s.className = `t-${type}`; s.textContent = text; return s; };

function paint(text, rules) {
  const re = new RegExp(rules.map(([, r]) => `(${r.source})`).join('|'), 'gm'), out = [];
  let from = 0;
  for (const m of text.matchAll(re)) {
    const type = rules[m.slice(1).findIndex((g) => g !== undefined)][0];
    out.push(text.slice(from, m.index));
    // Expressions are mostly inside quoted values and matter more than the quotes.
    if (type === 'str' && rules === YAML) out.push(...m[0].split(/(\{\{.*?\}\})/).filter(Boolean).map((p) => span(p.startsWith('{{') ? 'expr' : 'str', p)));
    else out.push(span(type, m[0]));
    from = m.index + m[0].length;
  }
  return [...out, text.slice(from)];
}

const { copy, copied } = document.body.dataset;
for (const pre of document.querySelectorAll('.prose pre')) {
  const code = pre.firstElementChild, text = code.textContent, box = document.createElement('div'), button = document.createElement('button');
  const rules = { 'language-yaml': YAML, 'language-js': JS }[code.className];
  if (rules) code.replaceChildren(...paint(text, rules));
  box.className = 'code';
  button.type = 'button';
  button.textContent = copy;
  button.onclick = async () => { await copyText(text); button.textContent = copied; setTimeout(() => { button.textContent = copy; }, 1500); };
  pre.tabIndex = 0;
  pre.replaceWith(box);
  box.append(pre, button);
}
for (const table of document.querySelectorAll('.prose table')) {
  const box = document.createElement('div');
  box.className = 'table';
  table.replaceWith(box);
  box.append(table);
}

const heads = [...document.querySelectorAll('.prose :is(h2, h3)')], links = new Map([...document.querySelectorAll('.docs-nav a')].map((a) => [decodeURIComponent(a.hash.slice(1)), a]));
for (const h of heads) {
  const a = document.createElement('a');
  a.className = 'anchor';
  a.href = `#${h.id}`;
  a.textContent = '#';
  a.setAttribute('aria-label', h.textContent);
  h.append(a);
}
let current;
function follow() {
  const end = innerHeight + scrollY >= document.documentElement.scrollHeight - 2;
  const link = links.get((end ? heads.at(-1) : heads.findLast((h) => h.getBoundingClientRect().top < 120))?.id);
  if (link === current) return;
  current?.removeAttribute('aria-current');
  link?.setAttribute('aria-current', 'true');
  const nav = link?.closest('.docs-nav');
  if (nav && nav.scrollHeight > nav.clientHeight) nav.scrollTop = link.offsetTop - nav.clientHeight / 2;
  current = link;
}
addEventListener('scroll', follow, { passive: true });
follow();
if (matchMedia('(max-width: 900px)').matches) document.querySelector('.docs-nav details').open = false;

document.getElementById('theme').onclick = () => {
  const mode = document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark';
  document.documentElement.dataset.theme = mode;
  try { localStorage.setItem('homedash.theme', mode); } catch { /* storage blocked */ }
};
