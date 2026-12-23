// Translations: t(key, params) and tn(key, n) for plurals.
let catalog = {}, fallback = {}, lang = 'en', rules = new Intl.PluralRules('en');

async function load(code) {
  const r = await fetch(`/i18n/${code}.json`);
  if (!r.ok) throw new Error(`catalog ${code}: HTTP ${r.status}`);
  return r.json();
}

export async function setLang(code) {
  fallback = Object.keys(fallback).length ? fallback : await load('en');
  catalog = code === 'en' ? fallback : await load(code);
  lang = code;
  rules = new Intl.PluralRules(code);
  document.documentElement.lang = code;
}

export const currentLang = () => lang;

// pickLang: own choice of this browser, then the board setting, then the browser.
export function pickLang(languages, setting) {
  const known = (c) => languages.some((l) => l.code === c);
  let own = '';
  try { own = localStorage.getItem('homedash.lang') || ''; } catch { /* storage blocked */ }
  for (const c of [own, setting, ...navigator.languages.map((l) => l.slice(0, 2).toLowerCase())]) if (known(c)) return c;
  return 'en';
}

const fill = (s, p) => s.replace(/\{(\w+)\}/g, (m, k) => (p && k in p ? p[k] : m));

export function has(key) { return key in catalog || key in fallback; }

export function t(key, params) {
  const v = catalog[key] ?? fallback[key];
  return typeof v === 'string' ? fill(v, params) : key;
}

export function tn(key, n, params) {
  const v = catalog[key] ?? fallback[key];
  if (!v || typeof v === 'string') return t(key, { n, ...params });
  return fill(v[rules.select(n)] ?? v.other, { n, ...params });
}
