// Widget studio: build a widget for your own API. Request it, click the values
// in the answer, arrange the blocks. Visual editor and YAML edit one definition.
import { h, fill, ico, btn, iconBtn, api, toast, showError, confirmBox, menu, copyText, debounce } from './dom.js';
import { t, currentLang } from './i18n.js';
import { state } from './board.js';
import { drawBlocks } from './blocks.js';
import { field, textInput, area, numberInput, toggle, select, segmented, iconInput, optionForm } from './forms.js';

const FRESH = () => ({
  id: '', name: '', description: '', icon: 'ui:puzzle', category: 'custom', size: { w: 3, h: 2 }, refresh: '1m', options: [],
  data: { api: { url: '' } }, view: [],
});
const ENTRY_BLOCKS = ['stats', 'list', 'links', 'cells', 'progress', 'gauge'];
const BLOCK_FIELDS = {
  hero: ['value', 'label', 'note', 'icon'], chart: ['values', 'labels', 'label', 'unit'], text: ['text'], heading: ['text', 'note'], image: ['src', 'href'],
  iframe: ['src'], clock: ['timezone', 'label'], search: ['src', 'text'], calendar: ['events'], table: ['each', 'limit', 'empty'],
};
const ENTRY_FIELDS = ['label', 'value', 'note', 'icon', 'href', 'status', 'color', 'percent', 'group'];
const BARE = ['when', 'each', 'values', 'labels', 'events', 'percent'];
const access = (path, key) => (typeof key === 'number' ? `${path}[${key}]` : /^[A-Za-z_]\w*$/.test(key) ? `${path}.${key}` : `${path}[${JSON.stringify(key)}]`);
const show = (path, sample) => `{{ ${typeof sample === 'number' ? `number(${path})` : path} }}`;
const nice = (k) => String(k).replace(/[_-]+/g, ' ').replace(/^./, (c) => c.toUpperCase());

export async function openStudio(id) {
  let def = FRESH(), yaml = '', isNew = !id, mode = 'visual', test = {}, run = null, tab = 'data', openBlock = -1, seq = 0;
  if (id) {
    try { const r = await api('GET', `/api/widgets/${id}`); def = r.definition; yaml = r.yaml; } catch (e) { return showError(e); }
  }
  for (const o of def.options || []) if (o.default !== undefined) test[o.key] = o.default;
  try { test = { ...test, ...JSON.parse(sessionStorage.getItem(`homedash.test.${id}`) || '{}') }; } catch { /* no saved test values */ }
  const original = JSON.stringify(def);
  let yamlEdited = false;

  const left = h('div', { class: 'st-left' }), middle = h('div', { class: 'st-mid' }), right = h('div', { class: 'st-right' }), head = h('header', { class: 'st-head' });
  const body = h('div', { class: 'st-body' }, left, middle, right);
  const dlg = h('dialog', { class: 'studio', 'aria-label': t('studio.title') }, head, body);
  dlg.addEventListener('cancel', (e) => { e.preventDefault(); close(); });
  dlg.addEventListener('close', () => dlg.remove());
  dlg.addEventListener('keydown', (e) => {
    if (!(e.ctrlKey || e.metaKey)) return;
    if (e.key === 'Enter') { e.preventDefault(); execute(); }
    if (e.code === 'KeyS') { e.preventDefault(); save(); }
  });

  const dirty = () => (mode === 'yaml' ? yamlEdited : JSON.stringify(def) !== original || yamlEdited);
  async function close() {
    if (dirty() && !await confirmBox(t('editor.discard'), t('editor.discard_text'), t('editor.discard_ok'))) return;
    dlg.close();
  }
  const draft = () => (mode === 'yaml' ? { yaml } : { definition: { ...def, id: def.id || 'draft', name: def.name || 'Draft', view: def.view?.length ? def.view : [{ type: 'text', text: '' }] } });

  async function execute() {
    const n = ++seq;
    dlg.classList.add('running');
    try {
      const r = await api('POST', `/api/widgets/preview?lang=${currentLang()}`, { ...draft(), options: test });
      if (n !== seq) return;
      run = r;
    } catch (e) { if (n === seq) run = { error: e.message }; } finally { if (n === seq) dlg.classList.remove('running'); }
    if (n !== seq) return;
    try { sessionStorage.setItem(`homedash.test.${def.id}`, JSON.stringify(test)); } catch { /* storage blocked */ }
    drawMiddle(); drawPreview();
  }
  const auto = debounce(execute, 700);
  // touch redraws only the preview; the data of unchanged requests is cached on the server.
  const touch = () => { auto(); };

  async function save() {
    try {
      let src = yaml;
      if (mode !== 'yaml') {
        if (!def.name.trim()) { tab = 'about'; drawLeft(); return toast(t('studio.need_name'), 'error'); }
        if (!def.view?.length) return toast(t('studio.need_view'), 'error');
        const r = await api('POST', '/api/widgets/convert', { definition: def });
        if (r.error) return toast(r.error, 'error');
        src = r.yaml;
      }
      const r = await api(isNew ? 'POST' : 'PUT', isNew ? '/api/widgets' : `/api/widgets/${def.id}`, { yaml: src });
      toast(t('studio.saved', { file: `widgets/${r.definition.id}.yaml` }));
      dlg.close();
      dispatchEvent(new CustomEvent('homedash:modules'));
    } catch (e) { showError(e); }
  }

  async function setMode(next) {
    if (next === mode) return;
    const r = await api('POST', '/api/widgets/convert', mode === 'yaml' ? { yaml } : { definition: { ...def, id: def.id || 'my-widget', name: def.name || 'My widget' } }).catch(showError);
    if (!r) return drawHead();
    if (mode === 'yaml') {
      if (r.error) { toast(t('studio.fix_yaml'), 'error'); run = { error: r.error }; drawPreview(); return drawHead(); }
      def = r.definition;
    } else if (!yaml || JSON.stringify(def) !== original || yamlEdited) yaml = r.yaml; // an untouched file keeps its comments
    mode = next;
    drawAll();
  }

  function drawHead() {
    fill(head, h('h2', {}, ico('puzzle', 20), isNew ? t('studio.new') : def.name),
      segmented(mode, [['visual', t('studio.visual')], ['yaml', 'YAML']], setMode, t('studio.mode')),
      h('a', { class: 'btn', href: '/api/docs/modules', target: '_blank' }, ico('info', 16), t('studio.docs')),
      h('div', { class: 'spacer' }),
      !isNew && btn(t('common.delete'), 'trash-2', async () => {
        const used = state.pages.reduce((n, p) => n + p.items.filter((i) => i.widget === def.id).length, 0);
        if (!await confirmBox(t('studio.delete'), t(used ? 'studio.delete_used' : 'studio.delete_text', { name: def.name, n: used }), t('common.delete'))) return;
        try { await api('DELETE', `/api/widgets/${def.id}`); dlg.close(); dispatchEvent(new CustomEvent('homedash:modules')); } catch (e) { showError(e); }
      }, 'danger'),
      btn(t('common.cancel'), null, close), btn(t('common.save'), 'check', save, 'primary'));
  }

  // --- left: request, settings, about ---
  function drawLeft() {
    dlg.classList.toggle('yaml', mode === 'yaml');
    if (mode === 'yaml') {
      const ta = area(yaml, (v) => { yaml = v; yamlEdited = true; auto(); }, { class: 'code', spellcheck: 'false', 'aria-label': 'YAML', rows: 30 });
      ta.addEventListener('keydown', (e) => {
        if (e.key !== 'Tab' || e.shiftKey || e.ctrlKey) return;
        e.preventDefault();
        ta.setRangeText('  ', ta.selectionStart, ta.selectionEnd, 'end');
        ta.dispatchEvent(new Event('input'));
      });
      return fill(left, ta);
    }
    fill(left, segmented(tab, [['data', t('studio.data')], ['options', t('studio.options')], ['about', t('studio.about')]], (v) => { tab = v; drawLeft(); }, t('studio.section')),
      { data: dataTab, options: optionsTab, about: aboutTab }[tab]());
  }

  function pairs(obj, set, keyHint) {
    let rows = Object.entries(obj || {});
    const el = h('div', { class: 'pairs' });
    const push = () => set(Object.fromEntries(rows.filter(([k]) => k)));
    const draw = () => fill(el, rows.map((r, i) => h('div', { class: 'pair' },
      textInput(r[0], (v) => { r[0] = v; push(); }, { placeholder: keyHint, 'aria-label': t('studio.name'), spellcheck: 'false' }), textInput(r[1], (v) => { r[1] = v; push(); }, { 'aria-label': t('studio.value'), spellcheck: 'false' }),
      iconBtn(t('common.delete'), 'x', () => { rows.splice(i, 1); push(); draw(); }, 'small'))), btn(t('form.add'), 'plus', () => { rows.push(['', '']); draw(); el.querySelector('.pair:last-of-type input')?.focus(); }, 'small ghost'));
    draw();
    return el;
  }

  function dataTab() {
    const names = Object.keys(def.data || {});
    return h('div', {}, names.map((name) => {
      const r = def.data[name];
      const set = (k) => (v) => { if (v === '' || v === null || v === false || (typeof v === 'object' && !Object.keys(v).length)) delete r[k]; else r[k] = v; touch(); };
      const src = r.source || 'http';
      const args = (k, ph, help) => field(t(`studio.arg_${k}`), textInput(r.args?.[k], (v) => { r.args = { ...r.args, [k]: v }; touch(); }, { placeholder: ph, spellcheck: 'false' }), help);
      const urlField = h('div', { class: 'url-row' }, select(r.method || (r.json || r.body || r.form ? 'POST' : 'GET'), ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'].map((m) => [m, m]), (v) => { r.method = v; touch(); }, { 'aria-label': t('studio.method') }),
        textInput(r.url, set('url'), { placeholder: 'https://api.example/v1/status', spellcheck: 'false', 'aria-label': t('studio.url') }));
      const bodyText = r.json !== undefined ? JSON.stringify(r.json, null, 2) : r.body || '';
      return h('section', { class: 'request' },
        h('div', { class: 'request-head' }, ico('globe', 16), textInput(name, () => {}, { class: 'req-name', 'aria-label': t('studio.request_name'), spellcheck: 'false', onchange: (e) => {
          const v = e.target.value.trim();
          if (!/^[A-Za-z_]\w*$/.test(v) || def.data[v]) { e.target.value = name; return toast(t('studio.bad_name'), 'error'); }
          def.data = Object.fromEntries(Object.entries(def.data).map(([k, x]) => [k === name ? v : k, x]));
          drawLeft(); touch();
        } }), select(src, ['http', 'check', 'system', 'docker', 'plugin'].map((s) => [s, t(`studio.source_${s}`)]), (v) => { def.data[name] = v === 'http' ? { url: '' } : { source: v, args: {} }; drawLeft(); touch(); }, { 'aria-label': t('studio.source') }),
          iconBtn(t('common.delete'), 'trash-2', () => { delete def.data[name]; drawLeft(); touch(); }, 'small')),
        src === 'http' && [urlField,
          h('details', { open: !!(r.headers || r.query || bodyText) }, h('summary', {}, t('studio.request_more')),
            field(t('studio.headers'), pairs(r.headers, set('headers'), 'Authorization')), field(t('studio.query'), pairs(r.query, set('query'), 'limit')),
            field(t('studio.body'), area(bodyText, (v) => {
              delete r.json; delete r.body;
              if (v.trim()) { try { r.json = JSON.parse(v); } catch { r.body = v; } }
              touch();
            }, { class: 'code', spellcheck: 'false' })),
            field(t('studio.format'), select(r.format || 'auto', ['auto', 'json', 'rss', 'text'].map((f) => [f, t(`studio.format_${f}`)]), (v) => set('format')(v === 'auto' ? '' : v))),
            field(t('studio.cache'), textInput(r.cache, debounce(set('cache'), 600), { placeholder: '10m' }), t('studio.cache_help')),
            toggle(t('studio.insecure'), r.insecure === true, set('insecure')))],
        src === 'check' && args('url', 'https://… / tcp://host:22'),
        src === 'docker' && args('host', '/var/run/docker.sock'),
        src === 'plugin' && [field(t('studio.source_plugin'), select(r.plugin || '', [['', '—'], ...state.plugins.filter((p) => p.kind === 'source').map((p) => [p.id, p.name])], (v) => { set('plugin')(v); drawLeft(); })),
          optionForm(state.plugins.find((p) => p.id === r.plugin)?.options || [], r.args || {}, (v) => { r.args = v; touch(); })]);
    }), btn(t('studio.add_request'), 'plus', () => {
      let n = 'api', i = 2;
      while (def.data?.[n]) n = `api${i++}`;
      def.data = { ...def.data, [n]: { url: '' } };
      drawLeft();
    }, 'small ghost'), h('p', { class: 'help' }, t('studio.data_help')));
  }

  function optionsTab() {
    const types = ['text', 'textarea', 'number', 'range', 'bool', 'select', 'url', 'secret', 'color', 'icon'];
    const complex = def.options.filter((o) => o.type === 'list');
    const spec = {
      key: 'options', label: '', type: 'list', fields: [
        { key: 'key', label: t('studio.opt_key'), type: 'text', required: true, placeholder: 'token' }, { key: 'label', label: t('studio.opt_label'), type: 'text' },
        { key: 'type', label: t('studio.opt_type'), type: 'select', default: 'text', choices: types.map((v) => ({ value: v, label: t(`studio.type_${v}`) })) },
        { key: 'required', label: t('studio.opt_required'), type: 'bool' }, { key: 'default', label: t('studio.opt_default'), type: 'text' }, { key: 'help', label: t('studio.opt_help'), type: 'text' },
        { key: 'choices', label: t('studio.opt_choices'), type: 'text', placeholder: 'day, week, month', help: t('studio.opt_choices_help') }],
    };
    const flat = def.options.filter((o) => o.type !== 'list').map((o) => ({ ...o, default: o.default === undefined ? '' : String(o.default), choices: (o.choices || []).map((c) => (c.label && c.label !== c.value ? `${c.value}=${c.label}` : c.value)).join(', ') }));
    const parse = (o) => {
      const out = { ...o, type: o.type || 'text' };
      if (o.default === '' || o.default === undefined) delete out.default;
      else if (['number', 'range'].includes(out.type)) out.default = Number(o.default) || 0;
      else if (out.type === 'bool') out.default = o.default === true || o.default === 'true';
      const ch = (o.choices || '').split(',').map((s) => s.trim()).filter(Boolean).map((s) => { const [value, ...l] = s.split('='); return { value: value.trim(), label: l.join('=').trim() || value.trim() }; });
      if (ch.length) out.choices = ch; else delete out.choices;
      return out;
    };
    return h('div', {}, h('p', { class: 'help' }, t('studio.options_help')),
      optionForm([spec], { options: flat }, (v) => { def.options = [...v.options.map(parse).filter((o) => o.key), ...complex]; drawTest(); touch(); }),
      complex.length ? h('p', { class: 'help' }, t('studio.lists_in_yaml', { names: complex.map((o) => o.key).join(', ') })) : null);
  }

  function aboutTab() {
    const auto2 = isNew && (!def.id || def.id === slug(def.name));
    let follow = auto2;
    const idInput = textInput(def.id, (v) => { def.id = v; follow = false; }, { disabled: !isNew, placeholder: 'my-service', spellcheck: 'false' });
    return h('div', {},
      field(`${t('studio.name')} *`, textInput(def.name, (v) => { def.name = v; if (follow) idInput.value = def.id = slug(v); }, { maxlength: 60 })),
      field('ID', idInput, t('studio.id_help')),
      field(t('studio.description'), textInput(def.description, (v) => { def.description = v; })),
      field(t('editor.icon'), iconInput(def.icon, (v) => { def.icon = v; })),
      field(t('studio.category'), textInput(def.category, (v) => { def.category = v; })),
      field(t('studio.refresh'), select(def.refresh || '1m', [...new Set(['0s', '5s', '10s', '30s', '1m', '5m', '15m', '1h', def.refresh || '1m'])].map((v) => [v, v === '0s' ? t('studio.never') : v]), (v) => { def.refresh = v; })),
      h('div', { class: 'grid2' }, field(t('studio.width'), numberInput(def.size.w, (v) => { if (v) def.size.w = v; }, { min: 1, max: 24 }), t('studio.size_help')), field(t('studio.height'), numberInput(def.size.h, (v) => { if (v) def.size.h = v; }, { min: 1, max: 24 }))));
  }
  const slug = (s) => {
    const map = 'а:a,б:b,в:v,г:g,д:d,е:e,ё:e,ж:zh,з:z,и:i,й:y,к:k,л:l,м:m,н:n,о:o,п:p,р:r,с:s,т:t,у:u,ф:f,х:h,ц:c,ч:ch,ш:sh,щ:sch,ы:y,э:e,ю:yu,я:ya,і:i,ї:yi,є:ye,ґ:g'; // i18n-ok: transliteration table
    const tr = Object.fromEntries(map.split(',').map((p) => p.split(':')));
    return [...s.toLowerCase()].map((c) => tr[c] ?? c).join('').normalize('NFD').replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 48);
  };

  // --- middle: test values and the answer ---
  const testBox = h('div');
  function drawTest() { fill(testBox, def.options.length ? h('details', { open: true, class: 'test' }, h('summary', {}, t('studio.test_values')), optionForm(def.options, test, (v) => { test = v; auto(); })) : null); }

  function drawMiddle() {
    const data = run?.result?.data, names = Object.keys(data || {});
    const problems = (run?.result?.problems || []).filter((p) => p.where.startsWith('data.'));
    fill(middle, h('div', { class: 'row between' }, h('h3', {}, t('studio.answer')), btn(t('studio.run'), 'play', execute, 'small primary', { title: 'Ctrl+Enter' })), testBox,
      problems.map((p) => h('p', { class: 'bad-note' }, ico('triangle-alert', 15), h('b', {}, p.where.slice(5)), ' ', p.message)),
      names.length ? [mode === 'visual' && h('p', { class: 'help' }, t('studio.click_value')), h('div', { class: 'tree' }, names.map((n) => node(n, data[n], n, 0)))]
        : !problems.length && h('p', { class: 'empty' }, t('studio.no_answer')));
  }

  function node(key, v, path, depth) {
    const label = h('span', { class: 'tk' }, String(key));
    if (v !== null && typeof v === 'object') {
      const isArr = Array.isArray(v), keys = isArr ? v.map((_, i) => i) : Object.keys(v);
      const kids = h('div', { class: 'tree-kids' });
      let filled = false;
      const open = () => { if (filled) return; filled = true; fill(kids, keys.slice(0, 60).map((k) => node(k, v[k], access(path, k), depth + 1)), keys.length > 60 && h('div', { class: 'help' }, `… ${keys.length - 60}`)); };
      const el = h('details', { open: depth < 2 && keys.length <= 30, ontoggle: () => el.open && open() }, h('summary', {}, label, h('span', { class: 'tc' }, isArr ? `[${v.length}]` : `{${keys.length}}`),
        h('button', { type: 'button', class: 'use', onclick: (e) => { e.preventDefault(); useMenu(e.currentTarget, key, v, path); } }, t('studio.use'))), kids);
      if (el.open) open();
      return el;
    }
    const text = typeof v === 'string' ? JSON.stringify(v.length > 120 ? `${v.slice(0, 120)}…` : v) : String(v);
    return h('button', { type: 'button', class: 'leaf', onclick: (e) => useMenu(e.currentTarget, key, v, path) }, label, h('span', { class: `tv ${v === null ? 'null' : typeof v}` }, text));
  }

  function addEntry(type, entry) {
    const last = def.view.findLast((b) => b.type === type && !b.each);
    if (last) last.items = [...(last.items || []), entry];
    else def.view.push({ type, items: [entry] });
    changedView();
  }
  function changedView() { drawBlocksPanel(); execute(); }

  function useMenu(anchor, key, v, path) {
    const copy = { label: t('studio.copy_path'), icon: 'copy', run: () => copyText(path) };
    if (mode === 'yaml') return copyText(`{{ ${path} }}`);
    const label = nice(typeof key === 'number' ? path.split(/[.[]/)[0] : key);
    if (Array.isArray(v)) {
      const first = v.find((x) => x !== null), isObj = first && typeof first === 'object' && !Array.isArray(first);
      const keys = isObj ? Object.keys(first) : [];
      const str = keys.find((k) => /name|title|label/i.test(k) && typeof first[k] === 'string') || keys.find((k) => typeof first[k] === 'string') || keys[0];
      const other = keys.find((k) => k !== str && typeof first[k] === 'number') || keys.find((k) => k !== str && typeof first[k] !== 'object');
      return menu(anchor, [
        { label: t('studio.as_list'), icon: 'list', run: () => { def.view.push({ type: 'list', each: path, limit: '10', row: isObj ? { label: `{{ ${access('item', str)} }}`, ...(other && { value: show(access('item', other), first[other]) }) } : { label: '{{ item }}' } }); openBlock = def.view.length - 1; changedView(); } },
        isObj && { label: t('studio.as_table'), icon: 'table', run: () => { def.view.push({ type: 'table', each: path, limit: '20', columns: keys.filter((k) => first[k] === null || typeof first[k] !== 'object').slice(0, 4).map((k) => ({ label: nice(k), value: show(access('item', k), first[k]), ...(typeof first[k] === 'number' && { align: 'right' }) })) }); changedView(); } },
        typeof first === 'number' && { label: t('studio.as_chart'), icon: 'chart-line', run: () => { def.view.push({ type: 'chart', kind: 'area', label, values: path }); changedView(); } },
        isObj && keys.some((k) => typeof first[k] === 'number') && { label: t('studio.as_chart'), icon: 'chart-line', run: () => { const k = keys.find((x) => typeof first[x] === 'number'); def.view.push({ type: 'chart', kind: 'area', label: nice(k), values: `map(${path}, #${access('', k)})` }); changedView(); } },
        { label: t('studio.as_count'), icon: 'gauge', run: () => addEntry('stats', { label, value: `{{ len(${path}) }}` }) }, copy]);
    }
    if (v !== null && typeof v === 'object') {
      const simple = Object.keys(v).filter((k) => v[k] !== null && typeof v[k] !== 'object');
      return menu(anchor, [simple.length && { label: t('studio.as_stats_all'), icon: 'layout-list', run: () => { def.view.push({ type: 'stats', items: simple.slice(0, 40).map((k) => ({ label: nice(k), value: show(access(path, k), v[k]) })) }); changedView(); } }, copy]);
    }
    menu(anchor, [
      { label: t('studio.as_stat'), icon: 'layout-list', run: () => addEntry('stats', { label, value: show(path, v) }) },
      { label: t('studio.as_hero'), icon: 'text', run: () => { def.view.push({ type: 'hero', value: show(path, v), label }); changedView(); } },
      typeof v === 'number' && { label: t('studio.as_progress'), icon: 'sliders-horizontal', run: () => addEntry('progress', { label, value: v <= 1 && v >= 0 ? `{{ percent(${path} * 100) }}` : `{{ percent(${path}) }}`, percent: v <= 1 && v >= 0 ? `${path} * 100` : path }) },
      typeof v === 'number' && { label: t('studio.as_gauge'), icon: 'gauge', run: () => addEntry('gauge', { label, value: `{{ percent(${path}) }}`, percent: path }) },
      typeof v === 'boolean' && { label: t('studio.as_status'), icon: 'activity', run: () => addEntry('list', { label, status: `{{ ${path} ? 'good' : 'bad' }}` }) },
      typeof v === 'string' && /^https?:/.test(v) && { label: t('studio.as_image'), icon: 'image', run: () => { def.view.push({ type: 'image', src: `{{ ${path} }}` }); changedView(); } }, copy]);
  }

  // --- right: preview and blocks ---
  const preview = h('div', { class: 'st-preview' }), blocks = h('div', { class: 'st-blocks' });
  function drawPreview() {
    const r = run?.result, own = (r?.problems || []).filter((p) => !p.where.startsWith('data.'));
    fill(preview, h('h3', {}, t('studio.preview')),
      h('div', { class: 'card', dataset: { card: state.settings.card } }, h('header', { class: 'card-head' }, h('span', {}, def.name || t('studio.untitled'))), h('div', { class: 'card-body' }, r ? drawBlocks(r.blocks) : null, !r?.blocks?.length && h('p', { class: 'empty' }, t('studio.empty_view')))),
      run?.error && h('pre', { class: 'bad-note' }, run.error), own.map((p) => h('p', { class: 'bad-note' }, ico('triangle-alert', 15), h('b', {}, p.where), ' ', p.message)));
  }

  const setField = (o, k) => (v) => { if (v === '') delete o[k]; else o[k] = v; touch(); };
  const exprInput = (o, k) => field(t(`studio.f_${k}`), k === 'text' ? area(o[k], setField(o, k), { rows: 3 }) : k === 'icon' ? iconInput(o[k], setField(o, k)) : textInput(o[k], setField(o, k), { class: 'code', spellcheck: 'false', placeholder: BARE.includes(k) ? 'api.items' : '{{ api.value }}' }));

  function entryEditor(e, onDelete) {
    const el = h('div', { class: 'entry' });
    const draw = () => {
      const used = ENTRY_FIELDS.filter((k) => e[k] !== undefined || k === 'label' || k === 'value');
      const rest = ENTRY_FIELDS.filter((k) => !used.includes(k));
      fill(el, used.map((k) => exprInput(e, k)), onDelete && toggle(t('studio.hidden'), !!e.hidden, (v) => setField(e, 'hidden')(v || '')), h('div', { class: 'row' }, rest.length ? btn(t('studio.add_field'), 'plus', (ev) => menu(ev.currentTarget, rest.map((k) => ({ label: t(`studio.f_${k}`), run: () => { e[k] = ''; draw(); } }))), 'small ghost') : null, onDelete && btn(t('common.delete'), 'trash-2', onDelete, 'small ghost')));
    };
    draw();
    return el;
  }

  function drawBlocksPanel() {
    if (mode === 'yaml') return fill(blocks);
    const move = (i, d) => { const [b] = def.view.splice(i, 1); def.view.splice(i + d, 0, b); openBlock = i + d; changedView(); };
    fill(blocks, h('h3', {}, t('studio.blocks')), def.view.map((b, i) => h('div', { class: `row-item ${openBlock === i ? 'open' : ''}` },
      h('div', { class: 'row-head' }, h('button', { type: 'button', class: 'row-name', 'aria-expanded': String(openBlock === i), onclick: () => { openBlock = openBlock === i ? -1 : i; drawBlocksPanel(); } }, ico(openBlock === i ? 'chevron-down' : 'chevron-right', 15), b.name || t(`studio.b_${b.type}`)),
        i > 0 && iconBtn(t('form.up'), 'arrow-up', () => move(i, -1), 'small'), i < def.view.length - 1 && iconBtn(t('form.down'), 'arrow-down', () => move(i, 1), 'small'),
        iconBtn(t('common.delete'), 'trash-2', () => { def.view.splice(i, 1); openBlock = -1; changedView(); }, 'small')),
      openBlock === i && h('div', { class: 'row-body' }, blockEditor(b)))),
      btn(t('studio.add_block'), 'plus', (e) => menu(e.currentTarget, ['stats', 'hero', 'list', 'links', 'cells', 'progress', 'gauge', 'chart', 'table', 'text', 'heading', 'image', 'iframe', 'clock', 'calendar'].map((type) => ({ label: t(`studio.b_${type}`), run: () => {
        def.view.push(ENTRY_BLOCKS.includes(type) ? { type, items: [{ label: '', value: '' }] } : type === 'table' ? { type, each: '', columns: [{ label: '', value: '{{ item }}' }] } : { type });
        openBlock = def.view.length - 1; drawBlocksPanel();
      } }))), 'small ghost'));
  }

  function blockEditor(b) {
    const parts = [field(t('studio.block_name'), textInput(b.name, setField(b, 'name'), { placeholder: t(`studio.b_${b.type}`), maxlength: 60 }), t('studio.block_name_help'))];
    if (ENTRY_BLOCKS.includes(b.type)) {
      const isList = b.each !== undefined || !!b.row;
      parts.push(segmented(isList ? 'each' : 'items', [['items', t('studio.fixed')], ['each', t('studio.from_list')]], (v) => {
        if (v === 'each') { b.row = b.items?.[0] || { label: '{{ item }}' }; b.each = ''; delete b.items; } else { b.items = [b.row || { label: '' }]; delete b.row; delete b.each; delete b.limit; }
        drawBlocksPanel();
      }, t('studio.rows')));
      if (isList) parts.push(exprInput(b, 'each'), h('p', { class: 'help' }, t('studio.item_help')), entryEditor(b.row), exprInput(b, 'limit'), exprInput(b, 'empty'));
      else parts.push((b.items || []).map((e, i) => entryEditor(e, () => { b.items.splice(i, 1); changedView(); })), btn(t('studio.add_entry'), 'plus', () => { b.items = [...(b.items || []), { label: '', value: '' }]; drawBlocksPanel(); }, 'small ghost'));
      const layouts = { stats: ['', 'compact'], links: ['', 'compact', 'tiles', 'icons', 'single'] }[b.type];
      if (layouts) parts.push(field(t('studio.layout'), select(b.layout || '', layouts.map((l) => [l, t(`studio.layout_${l || 'normal'}`)]), setField(b, 'layout'))));
    } else {
      if (b.type === 'chart') parts.push(field(t('studio.chart_kind'), segmented(b.kind || 'line', ['line', 'area', 'bar'].map((k) => [k, t(`studio.chart_${k}`)]), setField(b, 'kind'), t('studio.chart_kind'))));
      if (b.type === 'table') parts.push((b.columns || []).map((c, i) => h('div', { class: 'pair' }, textInput(c.label, setField(c, 'label'), { placeholder: t('studio.f_label') }), textInput(c.value, setField(c, 'value'), { class: 'code', placeholder: '{{ item.name }}' }), iconBtn(t('common.delete'), 'x', () => { b.columns.splice(i, 1); changedView(); }, 'small'))),
        btn(t('studio.add_column'), 'plus', () => { b.columns = [...(b.columns || []), { label: '', value: '' }]; drawBlocksPanel(); }, 'small ghost'));
      parts.push(BLOCK_FIELDS[b.type].map((k) => exprInput(b, k)));
      if (b.type === 'text') parts.push(toggle('Markdown', b.format === 'markdown', (v) => setField(b, 'format')(v ? 'markdown' : '')));
    }
    parts.push(exprInput(b, 'when'), toggle(t('studio.hidden'), !!b.hidden, (v) => setField(b, 'hidden')(v || ''), t('studio.hidden_help')));
    return parts;
  }

  function drawAll() { drawHead(); drawLeft(); drawTest(); drawMiddle(); drawPreview(); drawBlocksPanel(); }
  fill(right, preview, blocks);
  drawAll();
  document.body.append(dlg);
  dlg.showModal();
  if (!isNew) execute();
  else left.querySelector('.url-row input')?.focus();
}
