// A small safe Markdown subset. It builds DOM nodes, never HTML strings.
import { h } from './dom.js';

const INLINE = /(\*\*[^*]+\*\*|\*[^*\s][^*]*\*|`[^`]+`|\[[^\]]+\]\([^)\s]+\)|https?:\/\/[^\s<>)]+)/;

function link(href, text) {
  return /^(https?:|mailto:|\/)/i.test(href) ? h('a', { href, target: '_blank', rel: 'noopener noreferrer' }, text) : text;
}

function inline(s) {
  return s.split(INLINE).map((p) => {
    if (!p) return null;
    if (p.startsWith('**') && p.length > 4) return h('strong', {}, inline(p.slice(2, -2)));
    if (p.startsWith('`') && p.length > 2) return h('code', {}, p.slice(1, -1));
    const m = /^\[([^\]]+)\]\(([^)\s]+)\)$/.exec(p);
    if (m) return link(m[2], m[1]);
    if (/^https?:/.test(p)) return link(p, p);
    if (p.length > 2 && p.startsWith('*') && p.endsWith('*')) return h('em', {}, inline(p.slice(1, -1)));
    return p;
  });
}

export function markdown(text) {
  const out = [], lines = (text || '').split('\n');
  for (let i = 0; i < lines.length; i++) {
    const l = lines[i];
    let m;
    if (l.startsWith('```')) {
      const code = [];
      while (++i < lines.length && !lines[i].startsWith('```')) code.push(lines[i]);
      out.push(h('pre', {}, code.join('\n')));
    } else if ((m = /^(#{1,4})\s+(.*)/.exec(l))) out.push(h(`h${m[1].length + 2}`, {}, inline(m[2])));
    else if ((m = /^\s*([-*]|\d+\.)\s+/.exec(l))) {
      const ordered = /\d/.test(m[1]), items = [];
      const re = ordered ? /^\s*\d+\.\s+(.*)/ : /^\s*[-*]\s+(.*)/;
      for (; i < lines.length && (m = re.exec(lines[i])); i++) {
        const c = /^\[([ x])\]\s+(.*)/.exec(m[1]);
        items.push(h('li', { class: c ? 'todo' : '' }, c && h('input', { type: 'checkbox', disabled: true, checked: c[1] === 'x' }), inline(c ? c[2] : m[1])));
      }
      i--;
      out.push(h(ordered ? 'ol' : 'ul', {}, items));
    } else if (/^---+$/.test(l)) out.push(h('hr'));
    else if (l.trim()) {
      const para = [l];
      while (i + 1 < lines.length && lines[i + 1].trim() && !/^(#|```|\s*[-*]\s|\s*\d+\.\s)/.test(lines[i + 1])) para.push(lines[++i]);
      out.push(h('p', {}, para.flatMap((x, k) => (k ? [h('br'), inline(x)] : [inline(x)]))));
    }
  }
  return out;
}
