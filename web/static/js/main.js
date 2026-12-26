// Entry point: loads the state, routes between pages, keeps the board live.
import { h, fill, ico, iconBtn, btn, modIcon, api, toast, clientId, showError } from './dom.js';
import { t, setLang, pickLang, currentLang } from './i18n.js';
import { state, Board, inkOn } from './board.js';
import { applyBackground } from './background.js';
import { Editor } from './editor.js';
import { openSettings } from './settings.js';

const app = document.getElementById('app');
const root = document.documentElement;
let board = null, editor = null, page = null, scripts = '';

const store = { get: (k) => { try { return localStorage.getItem(k); } catch { return null; } }, set: (k, v) => { try { localStorage.setItem(k, v); } catch { /* storage blocked */ } } };
const darkMedia = matchMedia('(prefers-color-scheme: dark)');

function applyTheme(settings) {
  store.set('homedash.theme.default', settings.theme);
  const mode = store.get('homedash.theme') || settings.theme;
  root.dataset.theme = mode === 'dark' || (mode === 'auto' && darkMedia.matches) ? 'dark' : 'light';
}

function applyLook(settings, bg) {
  applyTheme(settings);
  root.style.setProperty('--accent', settings.accent);
  root.style.setProperty('--accent-ink', inkOn(settings.accent));
  root.style.setProperty('--radius', `${settings.radius}px`);
  root.style.setProperty('--card-alpha', `${settings.card_opacity}%`);
  root.dataset.bg = bg.type;
  applyBackground(bg, settings.accent, state.plugins);
}

async function loadModules() {
  const m = await api('GET', `/api/widgets?lang=${currentLang()}`);
  Object.assign(state, { widgets: m.widgets, plugins: m.plugins, problems: m.problems, dir: m.dir });
}
async function loadState() {
  const s = await api('GET', '/api/state');
  // After an update of the server this page still runs the old scripts.
  if (!scripts) scripts = s.version;
  else if (scripts !== s.version && !editor && !document.querySelector('dialog[open]')) location.reload();
  Object.assign(state, { settings: s.settings, pages: s.pages, readOnly: s.read_only, languages: s.languages, version: s.version });
}

function route() {
  const path = decodeURIComponent(location.pathname);
  if (path === '/') return state.pages[0];
  const m = /^\/p\/([^/]+)$/.exec(path);
  return m ? state.pages.find((p) => p.slug === m[1]) : undefined;
}

function go(slug) {
  history.pushState(null, '', slug === state.pages[0]?.slug ? '/' : `/p/${encodeURIComponent(slug)}`);
  draw();
}

function toggleTheme() {
  const next = root.dataset.theme === 'dark' ? 'light' : 'dark';
  store.set('homedash.theme', next);
  applyTheme(state.settings);
}

function draw() {
  board?.destroy();
  board = null;
  page = route();
  document.title = page && page !== state.pages[0] ? `${page.title} · ${state.settings.title}` : state.settings.title;
  applyLook(state.settings, page?.background || state.settings.background);
  const main = h('main');
  fill(app, h('header', { class: 'top' },
    h('a', { class: 'brand', href: '/', onclick: (e) => { e.preventDefault(); go(state.pages[0].slug); } }, state.settings.title, state.version && h('small', { class: 'version', title: `HomeDash ${state.version}` }, state.version)),
    state.pages.length > 1 && h('nav', { class: 'tabs', 'aria-label': t('nav.pages') }, state.pages.map((p) => h('a', { href: `/p/${p.slug}`, 'aria-current': p === page ? 'page' : undefined, onclick: (e) => { if (e.ctrlKey || e.metaKey) return; e.preventDefault(); go(p.slug); } }, p.icon && modIcon(p.icon), h('span', {}, p.title)))),
    h('div', { class: 'spacer' }),
    iconBtn(t('nav.theme'), 'sun-moon', toggleTheme),
    !state.readOnly && iconBtn(t('nav.settings'), 'settings', () => openSettings({ reload: refresh, go, edit })),
    !state.readOnly && page && (page.locked ? h('span', { class: 'locked', title: t('nav.locked', { file: page.source }) }, ico('lock', 16), h('span', {}, page.source)) : btn(t('nav.edit'), 'pencil', edit, 'edit-btn'))), main);
  if (!page) {
    main.append(h('div', { class: 'error-page' }, h('p', { class: 'error-code' }, '404'), h('h1', {}, t('error_page.404.title')), h('p', {}, t('error_page.404.text')), btn(t('error_page.home'), 'house', () => go(state.pages[0].slug), 'primary')));
    return;
  }
  // The grid of an empty page is as tall as a full one and would push the message off the screen.
  if (!page.items.length) {
    main.append(h('div', { class: 'blank' }, h('h1', {}, t('blank.title')), h('p', {}, t('blank.text')), !state.readOnly && !page.locked && btn(t('nav.edit'), 'pencil', edit, 'primary')));
    return;
  }
  board = new Board({ pageId: page.id, draft: false });
  board.update(page);
  main.append(board.el);
}

function edit() {
  if (!page || page.locked || editor) return;
  board?.destroy();
  board = null;
  root.classList.add('is-editing');
  editor = new Editor(page, { applyLook, onExit: async () => { editor = null; root.classList.remove('is-editing'); await refresh(); } });
  fill(app, editor.el);
  editor.measure();
}

async function refresh() {
  try {
    const slug = page?.slug, id = page?.id;
    await loadState();
    const now = state.pages.find((p) => p.id === id);
    if (location.pathname !== '/' && slug && now?.slug !== slug) history.replaceState(null, '', now ? `/p/${encodeURIComponent(now.slug)}` : '/');
    if (!editor) draw();
  } catch (e) { showError(e); }
}

async function modulesChanged() {
  try { await loadModules(); } catch (e) { return showError(e); }
  if (editor) editor.refreshModules(); else draw();
}

function listen(lost = false) {
  const es = new EventSource('/api/events');
  es.onopen = () => { if (lost) { lost = false; if (!editor) refresh(); } };
  // A proxy that answers with an error page ends the retries of the browser.
  es.onerror = () => { lost = true; if (es.readyState === EventSource.CLOSED) setTimeout(listen, 5000, true); };
  es.onmessage = async (m) => {
    const e = JSON.parse(m.data);
    if (e.client === clientId) return;
    if (e.type === 'modules') return modulesChanged();
    if (!editor) return refresh();
    if (e.type === 'page' && e.page_id === editor.page.id) toast(t('editor.changed_elsewhere', { who: e.actor === 'browser' ? t('page.by_browser') : e.actor }), 'warn');
  };
}

async function start() {
  try {
    await loadState();
    await setLang(pickLang(state.languages, state.settings.language));
    await loadModules();
  } catch (e) {
    console.error(e);
    try { await setLang('en'); } catch { /* the server is down */ }
    fill(app, h('main', {}, h('div', { class: 'error-page' }, ico('triangle-alert', 40), h('h1', {}, t('error_page.503.title')), h('p', {}, e.message), btn(t('common.retry'), 'refresh-cw', () => location.reload(), 'primary'))));
    return;
  }
  draw();
  listen();
}

addEventListener('popstate', () => { if (!editor) draw(); });
addEventListener('homedash:modules', modulesChanged);
darkMedia.addEventListener('change', () => state.settings && applyTheme(state.settings));
addEventListener('keydown', (e) => { if (e.code === 'KeyE' && !e.ctrlKey && !e.metaKey && !e.altKey && !editor && !state.readOnly && !e.target.closest?.('input,textarea,select,dialog')) { e.preventDefault(); edit(); } });
start();
