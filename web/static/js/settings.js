// The settings dialog: board name, pages, AI access and modules.
import { h, fill, ico, btn, iconBtn, api, modal, toast, showError, confirmBox, copyText, modIcon } from './dom.js';
import { t, currentLang } from './i18n.js';
import { state } from './board.js';
import { field, textInput, select, segmented } from './forms.js';
import { openStudio } from './studio.js';

export function openSettings(actions) {
  const body = h('div', { class: 'settings' });
  const tabs = ['general', 'pages', 'backup', 'ai', 'modules'];
  let tab = 'general';
  const nav = h('nav', { class: 'settings-nav' }), pane = h('div', { class: 'settings-pane' });
  const draw = () => {
    fill(nav, tabs.map((id) => h('button', { type: 'button', 'aria-current': id === tab ? 'page' : undefined, onclick: () => { tab = id; draw(); } }, t(`settings.${id}`))));
    fill(pane, { general, pages, backup, ai, modules }[tab]());
  };

  function general() {
    const s = { ...state.settings };
    const own = (() => { try { return localStorage.getItem('homedash.lang') || ''; } catch { return ''; } })();
    return [
      field(t('settings.title'), textInput(s.title, (v) => { s.title = v; }, { maxlength: 60 })),
      field(t('settings.theme'), segmented(s.theme, ['auto', 'light', 'dark'].map((m) => [m, t(`theme.${m}`)]), (v) => { s.theme = v; }, t('settings.theme')), t('settings.theme_help')),
      field(t('settings.language'), select(s.language, [['', t('settings.language_auto')], ...state.languages.map((l) => [l.code, l.name])], (v) => { s.language = v; })),
      state.languages.length > 1 && field(t('settings.language_own'), select(own, [['', t('settings.language_board')], ...state.languages.map((l) => [l.code, l.name])], (v) => {
        try { v ? localStorage.setItem('homedash.lang', v) : localStorage.removeItem('homedash.lang'); } catch { /* storage blocked */ }
        location.reload();
      })),
      h('p', { class: 'row' }, btn(t('common.save'), 'check', async () => { try { await api('PUT', '/api/settings', s); toast(t('editor.saved')); m.close(); await actions.reload(); } catch (e) { showError(e); } }, 'primary')),
      h('p', { class: 'help' }, t('settings.look_help'), ' ', `HomeDash ${state.version}`),
    ];
  }

  function pages() {
    const order = async (i, d) => {
      const ids = state.pages.map((p) => p.id);
      const [x] = ids.splice(i, 1);
      ids.splice(i + d, 0, x);
      try { await api('PUT', '/api/pages/order', { ids }); await actions.reload(); draw(); } catch (e) { showError(e); }
    };
    const remove = async (p) => {
      if (!await confirmBox(t('page.delete'), t('page.delete_text', { title: p.title }), t('common.delete'))) return;
      try { await api('DELETE', `/api/pages/${p.id}`); await actions.reload(); draw(); } catch (e) { showError(e); }
    };
    let title = '';
    return [
      h('div', { class: 'rows' }, state.pages.map((p, i) => h('div', { class: 'row-item' }, h('div', { class: 'row-head' }, h('a', { class: 'row-name', href: `/p/${p.slug}`, onclick: (e) => { e.preventDefault(); m.close(); actions.go(p.slug); } }, modIcon(p.icon, 'layers'), p.title),
        i > 0 && iconBtn(t('form.up'), 'arrow-up', () => order(i, -1), 'small'), i < state.pages.length - 1 && iconBtn(t('form.down'), 'arrow-down', () => order(i, 1), 'small'),
        p.locked ? h('span', { class: 'locked', title: t('nav.locked', { file: p.source }) }, ico('lock', 15)) : state.pages.length > 1 && iconBtn(t('page.delete'), 'trash-2', () => remove(p), 'small'))))),
      h('form', { class: 'with-btn', onsubmit: async (e) => {
        e.preventDefault();
        if (!title.trim()) return;
        try { const p = await api('POST', '/api/pages', { title: title.trim() }); m.close(); await actions.reload(); actions.go(p.slug); actions.edit(); } catch (x) { showError(x); }
      } }, textInput('', (v) => { title = v; }, { placeholder: t('page.new_title'), 'aria-label': t('page.new_title'), maxlength: 80 }), h('button', { type: 'submit', class: 'btn' }, ico('plus', 16), t('page.add'))),
      h('p', { class: 'help' }, t('settings.pages_help')),
    ];
  }

  function backup() {
    const out = h('div', { class: 'import-report' }), files = h('div', { class: 'rows' });
    let text = '', mode = 'merge';
    const send = (dry) => api('POST', `/api/import?mode=${mode}${dry ? '&dry=1' : ''}`, text, 'application/yaml');
    const names = (key, list) => list.length > 0 && h('li', {}, h('b', {}, t(`backup.${key}`)), ' ', list.join(', '));
    const report = (r) => h('ul', {}, names('created', r.created), names('updated', r.updated), names('deleted', r.deleted), names('widgets', r.widgets),
      r.settings && h('li', {}, h('b', {}, t('backup.settings'))), r.assets > 0 && h('li', {}, h('b', {}, t('backup.assets')), ' ', r.assets), names('missing', r.missing_secrets));
    const fail = (e) => fill(out, h('p', { class: 'bad-note' }, [e.message, ...(e.details?.problems || [])].join('\n')));
    const check = async () => {
      if (!text) return;
      try {
        const r = await send(true);
        fill(out, h('h3', {}, t('backup.will')), report(r), h('p', { class: 'help' }, t('backup.before')),
          btn(t('backup.import'), 'upload', async () => {
            try { const done = await send(false); fill(out, h('h3', {}, t('backup.done')), report(done)); await actions.reload(); } catch (e) { fail(e); }
          }, r.deleted.length ? 'danger' : 'primary'));
      } catch (e) { fail(e); }
    };
    const file = h('input', { type: 'file', accept: '.yaml,.yml,.json', class: 'offscreen', onchange: async () => { if (file.files[0]) { text = await file.files[0].text(); file.value = ''; check(); } } });
    api('GET', '/api/provisioning').then((list) => list.length && fill(files, h('h3', {}, t('backup.files')), list.map((f) => h('div', { class: 'row-item' }, h('div', { class: 'row-head' }, h('div', { class: 'row-name' }, ico(f.error ? 'triangle-alert' : 'file-code', 16), h('span', {}, f.file, h('small', {}, f.error || f.pages.join(', '))))))))).catch(showError);
    return [
      h('h3', {}, t('backup.export')), h('p', { class: 'help' }, t('backup.export_help')),
      h('p', { class: 'row' }, h('a', { class: 'btn', href: '/api/export', download: '' }, ico('download', 16), t('backup.download'))),
      h('h3', {}, t('backup.import')),
      segmented(mode, [['merge', t('backup.merge')], ['replace', t('backup.replace')]], (v) => { mode = v; check(); }, t('backup.import')), h('p', { class: 'help' }, t('backup.mode_help')),
      h('p', { class: 'row' }, btn(t('backup.choose'), 'upload', () => file.click()), file), out, files,
    ];
  }

  function ai() {
    const list = h('div', { class: 'rows' }), out = h('div');
    let name = '', scope = 'write';
    const url = `${location.origin}/mcp`;
    const load = async () => {
      try {
        const tokens = await api('GET', '/api/tokens');
        const fmt = new Intl.DateTimeFormat(currentLang(), { dateStyle: 'medium', timeStyle: 'short' });
        fill(list, tokens.map((x) => h('div', { class: 'row-item' }, h('div', { class: 'row-head' }, h('div', { class: 'row-name' }, ico('key', 16), h('span', {}, x.name, h('small', {}, `${x.prefix}… · ${t(`token.${x.scope}`)} · ${x.last_used_at ? t('token.used', { at: fmt.format(x.last_used_at * 1000) }) : t('token.unused')}`))),
          iconBtn(t('token.revoke'), 'trash-2', async () => { if (await confirmBox(t('token.revoke'), t('token.revoke_text', { name: x.name }), t('token.revoke'))) { try { await api('DELETE', `/api/tokens/${x.id}`); load(); } catch (e) { showError(e); } } }, 'small')))));
      } catch (e) { showError(e); }
    };
    load();
    const code = (s) => h('div', { class: 'code-line' }, h('code', {}, s), iconBtn(t('common.copy'), 'copy', () => copyText(s), 'small'));
    return [
      h('p', {}, t('token.intro')),
      h('form', { class: 'token-form', onsubmit: async (e) => {
        e.preventDefault();
        try {
          const r = await api('POST', '/api/tokens', { name: name.trim() || 'AI', scope });
          fill(out, h('div', { class: 'secret-box' }, h('p', {}, h('b', {}, t('token.once'))), code(r.secret), h('p', { class: 'help' }, 'Claude Code'), code(`claude mcp add --transport http homedash ${url} --header "Authorization: Bearer ${r.secret}"`),
            h('p', { class: 'help' }, t('token.other')), code(JSON.stringify({ mcpServers: { homedash: { type: 'http', url, headers: { Authorization: `Bearer ${r.secret}` } } } }))));
          load();
        } catch (x) { showError(x); }
      } }, textInput('', (v) => { name = v; }, { placeholder: t('token.name'), 'aria-label': t('token.name'), maxlength: 80 }), select(scope, [['write', t('token.write')], ['read', t('token.read')]], (v) => { scope = v; }, { 'aria-label': t('token.scope') }), h('button', { type: 'submit', class: 'btn primary' }, ico('plus', 16), t('token.create'))),
      out, list, h('p', { class: 'help' }, t('token.api_help')),
    ];
  }

  function modules() {
    const own = state.widgets.filter((w) => !w.builtin);
    return [
      h('p', {}, t('modules.intro')), h('div', { class: 'code-line' }, h('code', {}, `${state.dir}/widgets  ·  ${state.dir}/plugins`)),
      h('p', { class: 'row' }, btn(t('library.new'), 'plus', () => { m.close(); openStudio(); }, 'primary'), h('a', { class: 'btn', href: '/api/docs/modules', target: '_blank' }, ico('info', 16), t('studio.docs'))),
      own.length > 0 && [h('h3', {}, t('modules.own')), h('div', { class: 'rows' }, own.map((w) => h('div', { class: 'row-item' }, h('div', { class: 'row-head' }, h('button', { type: 'button', class: 'row-name', onclick: () => { m.close(); openStudio(w.id); } }, modIcon(w.icon, 'puzzle'), w.name, h('small', {}, w.id))))))],
      state.problems.length > 0 && [h('h3', {}, t('library.broken')), state.problems.map((p) => h('details', { class: 'problem' }, h('summary', {}, ico('triangle-alert', 15), p.file), h('pre', {}, p.error)))],
      h('h3', {}, t('modules.plugins')), h('div', { class: 'effects' }, state.plugins.map((p) => h('span', { class: 'chip', title: p.description }, p.name, h('small', {}, t(`modules.kind_${p.kind}`))))),
    ];
  }

  body.append(nav, pane);
  const m = modal({ title: t('settings.heading'), body, cls: 'wide' });
  draw();
}
