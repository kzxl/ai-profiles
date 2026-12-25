import { $, api, enc, esc, fmtAgo, fmtTime, guarded, kindLabel, loadProfiles, modal, on, profileKey, profilePath, store, toast, toolInfo, usageHtml } from '../core.js';
import { t } from '../i18n.js';

// Login modal: runs `<tool> login` in the background and shows its URL / device code.
export function loginModal(tool, name, device = false) {
  if (toolInfo(tool)?.loginInteractive) {
    guarded(async () => { await api('POST', profilePath(tool, name) + '/login', { window: true }); toast(t('pr.consoleLogin')); });
    return;
  }
  const key = tool + '/' + name;
  let sessionId = null, stopped = false;
  const m = modal({
    title: t('lg.title', { p: key }), wide: true,
    body: `<div id="lgBody"><p class="muted">${esc(t('lg.starting'))}</p></div>`,
    actions: [
      { label: t('lg.window'), kind: 'ghost', onClick: async () => {
        if (sessionId) await api('POST', `/api/logins/${sessionId}/cancel`).catch(() => {});
        await api('POST', profilePath(tool, name) + '/login', { window: true, deviceAuth: device });
        toast(t('lg.windowOpened'));
      } },
      { label: t('common.close'), kind: 'ghost', onClick: async () => {
        if (sessionId) {
          const ls = await api('GET', '/api/logins/' + sessionId).catch(() => null);
          if (ls?.status === 'running') await api('POST', `/api/logins/${sessionId}/cancel`).catch(() => {});
        }
      } },
    ],
    onClose: () => { stopped = true; off(); },
  });
  const body = $('#lgBody', m.el);
  const hasDevice = (toolInfo(tool)?.deviceAuthArgs || []).length > 0;

  const render = (ls) => {
    const urls = ls.urls.map((u) => `<div class="url-row"><a href="${esc(u)}" target="_blank" rel="noopener noreferrer">${esc(u)}</a>
      <button class="small ghost" data-copy="${esc(u)}">${esc(t('common.copy'))}</button></div>`).join('');
    const state = {
      running: `<p class="row"><span class="spinner"></span>${esc(t('lg.waiting'))}</p>`,
      succeeded: `<p class="callout ok">✓ ${esc(t('lg.ok'))}</p>`,
      failed: `<p class="callout fail">${esc(t('lg.failed'))}${ls.error ? ': ' + esc(ls.error) : ''}</p>`,
      canceled: `<p class="callout">${esc(t('lg.canceled'))}</p>`,
    }[ls.status];
    body.innerHTML = `${urls ? `<p>${esc(t('lg.openUrl'))}</p>${urls}` : ''}
      ${ls.code ? `<p>${esc(t('lg.code'))}</p><div class="code-big" aria-label="code">${esc(ls.code)} <button class="small ghost" data-copy="${esc(ls.code)}">${esc(t('common.copy'))}</button></div>` : ''}
      ${state}
      ${!ls.device && hasDevice && ls.status !== 'succeeded' ? `<button class="small ghost" id="lgDevice">${esc(t('lg.device'))}</button>` : ''}
      <details ${ls.status === 'failed' ? 'open' : ''}><summary>${esc(t('lg.output'))}</summary><pre>${esc(ls.output || '')}</pre></details>`;
    if (ls.status === 'succeeded') loadProfiles().then(() => emitLocal());
  };
  body.addEventListener('click', (e) => {
    const c = e.target.closest('[data-copy]');
    if (c) navigator.clipboard.writeText(c.dataset.copy).then(() => toast(t('common.copied')));
    if (e.target.id === 'lgDevice') {
      m.close();
      if (sessionId) api('POST', `/api/logins/${sessionId}/cancel`).catch(() => {});
      setTimeout(() => loginModal(tool, name, true), 200);
    }
  });

  const poll = async () => {
    if (stopped || !sessionId) return;
    const ls = await api('GET', '/api/logins/' + sessionId).catch(() => null);
    if (ls) render(ls);
    if (ls?.status === 'running') setTimeout(poll, 1000);
  };
  const off = on('change', (k) => { if (k.logins) poll(); });
  api('POST', profilePath(tool, name) + '/login', { deviceAuth: device })
    .then((ls) => { sessionId = ls.id; render(ls); setTimeout(poll, 1000); })
    .catch((e) => { body.innerHTML = `<p class="callout fail">${esc(e.message)}</p>`; });
}

let emitLocal = () => {};

const splitTags = (s) => String(s || '').split(',').map((x) => x.trim()).filter(Boolean);

// Model/effort fields with suggestions loaded from /api/models.
function defaultsFields(prefix = '') {
  return `<label>${esc(t('pr.tags'))}<input name="tags" placeholder="frontend, review" autocomplete="off"><small class="muted">${esc(t('pr.tagsHint'))}</small></label>
    <div class="form-grid">
      <label>${esc(t('pr.defModel'))}<input name="defaultModel" list="${prefix}models" placeholder="${esc(t('pr.toolDefault'))}" autocomplete="off"><datalist id="${prefix}models"></datalist></label>
      <label>${esc(t('pr.defEffort'))}<input name="defaultEffort" list="${prefix}efforts" placeholder="${esc(t('pr.toolDefault'))}" autocomplete="off"><datalist id="${prefix}efforts"></datalist></label>
    </div>`;
}

async function fillModelLists(root, tool, prefix = '') {
  const m = await api('GET', '/api/models?tool=' + enc(tool)).catch(() => null);
  if (!m) return;
  $(`#${prefix}models`, root).innerHTML = m.models.map((x) => `<option value="${esc(x)}">`).join('');
  $(`#${prefix}efforts`, root).innerHTML = m.efforts.map((x) => `<option value="${esc(x)}">`).join('');
  const effort = $('[name=defaultEffort]', root);
  if (effort) effort.disabled = !(toolInfo(tool)?.exec?.effortArgs || []).length;
}

function toolOption(x) {
  const v = x.versionInfo || {};
  const blocked = !x.installed || (v.min && !v.meetsMin);
  const note = !x.installed ? t('pr.notInstalled') : v.min && !v.meetsMin ? `${v.version} · ${t('pr.tooOld', { v: v.min })}` : v.version || '';
  return `<option value="${esc(x.name)}" ${blocked ? 'disabled' : ''}>${esc(x.displayName || x.name)}${note ? ` — ${esc(note)}` : ''}</option>`;
}

function addModal() {
  const tools = store.tools;
  const m = modal({
    title: t('pr.add'), wide: true,
    body: `<form id="addForm" class="form">
      <div class="form-grid">
        <label>${esc(t('pr.form.tool'))}<select name="tool">${tools.map(toolOption).join('')}</select></label>
        <label>${esc(t('pr.form.name'))}<input name="name" required pattern="[a-z0-9][a-z0-9_-]{0,31}" placeholder="work" autocomplete="off"><small class="muted">${esc(t('pr.form.nameHint'))}</small></label>
      </div>
      <label>${esc(t('pr.form.note'))}<input name="note" placeholder="Team plan · project X"></label>
      ${defaultsFields('add-')}
      <label>${esc(t('pr.form.parallel'))}<input name="maxParallel" type="number" min="1" max="16" value="2"></label>
      <label class="check"><input type="checkbox" name="login" checked> ${esc(t('pr.form.login'))}</label>
      <label class="check" id="addDevice"><input type="checkbox" name="deviceAuth"> ${esc(t('pr.form.device'))}</label>
    </form>`,
    actions: [
      { label: t('common.cancel'), kind: 'ghost' },
      { label: t('pr.add'), onClick: async (el) => {
        const form = $('#addForm', el);
        if (!form.reportValidity()) return false;
        const f = new FormData(form);
        const res = await api('POST', '/api/profiles', {
          tool: f.get('tool'), name: f.get('name'), note: f.get('note'), maxParallel: Number(f.get('maxParallel')) || 0,
          tags: splitTags(f.get('tags')), defaultModel: f.get('defaultModel') || '', defaultEffort: f.get('defaultEffort') || '',
        });
        toast(t('pr.created', { p: profileKey(res.profile) }));
        emitLocal();
        if (f.get('login') === 'on') setTimeout(() => loginModal(res.profile.tool, res.profile.name, f.get('deviceAuth') === 'on'), 150);
      } },
    ],
  });
  const sel = $('[name=tool]', m.el);
  if (sel.selectedOptions[0]?.disabled) {
    const first = [...sel.options].find((o) => !o.disabled);
    if (first) sel.value = first.value;
  }
  const onTool = () => {
    fillModelLists(m.el, sel.value, 'add-');
    $('#addDevice', m.el).hidden = !(toolInfo(sel.value)?.deviceAuthArgs || []).length;
  };
  sel.addEventListener('change', onTool);
  onTool();
}

// Scan modal: lists existing CLI homes found on this PC and registers the
// selected ones as profiles without changing them.
function scanModal() {
  let found = [], paths = [];
  const m = modal({
    title: t('pr.scan.title'), wide: true,
    body: `<p class="muted small">${esc(t('pr.scan.intro'))}</p>
      <form id="scanForm" class="row scan-path">
        <input name="path" placeholder="${esc(t('pr.scan.pathPh'))}" autocomplete="off" aria-label="${esc(t('pr.scan.pathPh'))}">
        <button class="small ghost">${esc(t('pr.scan.search'))}</button>
      </form>
      <div id="scanResult"></div>
      <div id="scanList"></div>`,
    actions: [
      { label: t('common.close'), kind: 'ghost' },
      { label: t('pr.scan.import'), id: 'scanImport', onClick: async (el) => {
        const rows = [...el.querySelectorAll('#scanList tr[data-i]')].filter((r) => $('[name=pick]', r).checked);
        if (!rows.length) { toast(t('pr.scan.none'), 'error'); return false; }
        const done = [], failed = [];
        for (const r of rows) {
          const f = found[Number(r.dataset.i)];
          const name = $('[name=pname]', r).value.trim();
          try {
            const res = await api('POST', '/api/profiles/import', { tool: f.tool, name, home: f.home });
            done.push({ f, p: res.profile, checks: res.checks });
          } catch (e) { failed.push({ f, name, error: e.message }); }
        }
        const ok = new Set(done.map((d) => d.f));
        found = found.filter((f) => !ok.has(f));
        emitLocal();
        if (!failed.length && done.every((d) => !d.checks.length)) { toast(t('pr.scan.imported', { n: done.length })); return; }
        $('#scanResult', el).innerHTML = done.map((d) => `<div class="callout ${d.checks.length ? 'warn' : 'ok'} small">✓ ${esc(t('pr.scan.importedOne', { p: profileKey(d.p) }))}
          ${d.checks.length ? `<ul>${d.checks.map((c) => `<li>${esc(c.status)} · ${esc(c.check)}: ${esc(c.detail)}</li>`).join('')}</ul>
          <a href="#/doctor">${esc(t('pr.scan.fixDoctor'))}</a>` : ''}</div>`).join('')
          + failed.map((x) => `<div class="callout fail small">${esc(x.f.tool + '/' + x.name)}: ${esc(x.error)}</div>`).join('');
        render();
        return false;
      } },
    ],
  });
  const list = $('#scanList', m.el);
  const render = () => {
    $('#scanImport', m.el).disabled = !found.length;
    if (!found.length) { list.innerHTML = `<p class="muted">${esc(t('pr.scan.empty'))}</p>`; return; }
    list.innerHTML = `<table class="scan-table"><thead><tr><th></th><th>${esc(t('pr.form.tool'))}</th><th>${esc(t('pr.form.name'))}</th>
      <th>${esc(t('pr.scan.folder'))}</th><th>${esc(t('pr.scan.account'))}</th></tr></thead><tbody>
      ${found.map((f, i) => `<tr data-i="${i}">
        <td><input type="checkbox" name="pick" checked aria-label="${esc(f.home)}"></td>
        <td><span class="tool-tag">${esc(f.tool)}</span></td>
        <td><input name="pname" value="${esc(f.name)}" pattern="[a-z0-9][a-z0-9_-]{0,31}" required autocomplete="off" aria-label="${esc(t('pr.form.name'))}"></td>
        <td><code>${esc(f.home)}</code><div class="muted small">${esc(t('pr.scan.foundBy'))}: ${esc(f.sources.join('; '))}</div></td>
        <td>${esc(f.account?.account || f.account?.mode || '—')}</td></tr>`).join('')}</tbody></table>`;
  };
  const run = () => {
    list.innerHTML = `<p class="row"><span class="spinner"></span>${esc(t('pr.scan.scanning'))}</p>`;
    const qs = paths.map((p) => 'path=' + enc(p)).join('&');
    guarded(async () => { found = await api('GET', '/api/profiles/discover' + (qs ? '?' + qs : '')); render(); });
  };
  $('#scanForm', m.el).addEventListener('submit', (e) => {
    e.preventDefault();
    const v = e.target.path.value.trim();
    if (v && !paths.includes(v)) paths.push(v);
    run();
  });
  run();
}

function editModal(p) {
  const m = modal({
    title: t('pr.editTitle', { p: profileKey(p) }), wide: true,
    body: `<form class="form" id="editForm">
      ${p.isDefault ? `<p class="muted small">${esc(t('pr.defaultMeta'))}</p>` : ''}
      <label>${esc(t('pr.note'))}<input name="note"></label>
      ${defaultsFields('edit-')}
      <label>${esc(t('pr.env'))}<textarea name="env" rows="3" spellcheck="false" placeholder="GOOGLE_CLOUD_PROJECT=my-project"></textarea>
        <small class="muted">${esc(t('pr.envHint'))}</small></label>
    </form>`,
    actions: [
      { label: t('common.cancel'), kind: 'ghost' },
      { label: t('common.save'), onClick: async (el) => {
        const f = new FormData($('#editForm', el));
        const env = parseEnv(f.get('env'));
        if (typeof env === 'string') { toast(t('pr.envBad', { line: env }), 'error'); return false; }
        await api('PATCH', profilePath(p.tool, p.name), {
          note: f.get('note'), tags: splitTags(f.get('tags')), env,
          defaultModel: f.get('defaultModel') || '', defaultEffort: f.get('defaultEffort') ?? p.defaultEffort ?? '',
        });
        toast(t('pr.saved', { p: profileKey(p) }));
        emitLocal();
      } },
    ],
  });
  const form = $('#editForm', m.el);
  form.note.value = p.note || '';
  form.tags.value = (p.tags || []).join(', ');
  form.defaultModel.value = p.defaultModel || '';
  form.defaultEffort.value = p.defaultEffort || '';
  form.env.value = Object.entries(p.env || {}).map(([k, v]) => `${k}=${v}`).join('\n');
  fillModelLists(m.el, p.tool, 'edit-');
}

// NAME=value per line; returns the map, or the first bad line.
function parseEnv(text) {
  const env = {};
  for (const raw of String(text || '').split('\n')) {
    const line = raw.trim();
    if (!line || line.startsWith('#')) continue;
    const i = line.indexOf('=');
    if (i < 1) return line;
    env[line.slice(0, i).trim()] = line.slice(i + 1).trim();
  }
  return env;
}

function probe(p) {
  guarded(async () => {
    const tk = await api('POST', profilePath(p.tool, p.name) + '/probe', {});
    toast(t('pr.probeStarted', { p: profileKey(p) }));
    const check = async () => {
      const cur = await api('GET', '/api/tasks/' + tk.id).catch(() => null);
      if (!cur || cur.status === 'queued' || cur.status === 'running') { setTimeout(check, 2000); return; }
      toast(cur.status === 'succeeded' ? t('pr.probeOk', { p: profileKey(p) })
        : t('pr.probeFail', { p: profileKey(p), e: (cur.errorKind ? kindLabel(cur.errorKind) + ': ' : '') + (cur.error || cur.status).slice(0, 160) }),
      cur.status === 'succeeded' ? 'ok' : 'error');
      emitLocal();
    };
    setTimeout(check, 2000);
  });
}

// What to do about a profile whose home folder does not exist.
function missingHtml(p) {
  if (p.exists) return '';
  const tool = toolInfo(p.tool);
  const msg = !tool?.installed ? t('pr.missingNotInstalled', { tool: tool?.displayName || p.tool })
    : p.isDefault ? t('pr.missingDefault') : t('pr.missingProfile');
  return `<div class="callout warn small">${esc(msg)}</div>`;
}

function removeModal(p) {
  const key = profileKey(p);
  const m = modal({
    title: t('pr.rm.title', { p: key }),
    body: `<form id="rmForm" class="form">
      <label class="check"><input type="radio" name="mode" value="keep" checked> ${esc(t('pr.rm.keep'))}</label>
      ${p.imported ? `<p class="muted small">${esc(t('pr.rm.imported'))}</p>` : `<label class="check"><input type="radio" name="mode" value="purge"> ${esc(t('pr.rm.purge'))}</label>`}
      <label id="rmConfirm" class="hidden">${esc(t('pr.rm.typeName', { name: p.name }))}<input name="confirm" autocomplete="off"></label>
      <p class="muted small">${esc(t('pr.rm.shared'))}</p>
      <p class="muted small"><code>${esc(p.home)}</code></p></form>`,
    actions: [
      { label: t('common.cancel'), kind: 'ghost' },
      { label: t('pr.remove'), kind: 'danger solid', onClick: async (el) => {
        const f = new FormData($('#rmForm', el));
        const purge = f.get('mode') === 'purge';
        if (purge && f.get('confirm') !== p.name) { $('[name=confirm]', el).focus(); return false; }
        await api('DELETE', profilePath(p.tool, p.name) + (purge ? '?purge=1' : ''));
        toast(t('pr.rm.done', { p: key }));
        emitLocal();
      } },
    ],
  });
  $('#rmForm', m.el).addEventListener('change', (e) => {
    if (e.target.name === 'mode') $('#rmConfirm', m.el).classList.toggle('hidden', e.target.value !== 'purge');
  });
}

function cooldownHtml(p) {
  const c = p.cooldown;
  if (!c) return '';
  const until = c.until ? ' ' + t('pr.until', { t: fmtTime(c.until) }) : '';
  return `<div class="cooldown callout ${c.kind === 'auth' ? 'warn' : 'fail'} small" title="${esc(c.message || '')}">
    <span>⏸ ${esc(t('pr.cooldown', { kind: kindLabel(c.kind) }))}${esc(until)}</span>
    <button class="small ghost" data-act="clearCooldown">${esc(t('pr.clearCooldown'))}</button></div>`;
}

function profileCard(p, issues) {
  const acc = p.account || {};
  const key = profileKey(p);
  const tool = toolInfo(p.tool);
  const version = tool?.versionInfo?.version;
  const login = !p.exists ? `<span class="pill fail">${esc(t('pr.missing'))}</span>`
    : acc.loggedIn ? `<span class="pill ok">${esc(t('pr.loggedIn'))}</span>` : `<span class="pill warn">${esc(t('pr.notLoggedIn'))}</span>`;
  const health = issues.length
    ? `<a class="pill ${issues.some((c) => c.status === 'FAIL') ? 'fail' : 'warn'}" href="#/doctor" title="${esc(issues.map((c) => c.check + ': ' + c.detail).join('\n'))}">${esc(t('pr.health', { n: issues.length }))}</a>`
    : `<span class="pill muted-pill">${esc(t('pr.healthy'))}</span>`;
  const le = p.lastError;
  const lastErr = le && !p.cooldown && le.taskId && p.failed24h
    ? `<a class="last-error" href="#/tasks/${esc(le.taskId)}" title="${esc(le.message)}">⚠ ${esc(t('pr.lastError'))}${le.kind ? ' · ' + esc(kindLabel(le.kind)) : ''} · ${esc(fmtAgo(le.at))}: ${esc((le.message || '').slice(0, 90))}</a>` : '';
  const defaults = [p.defaultModel, p.defaultEffort].filter(Boolean).join(' · ');
  const envKeys = Object.keys(p.env || {});
  return `<article class="pcard" data-key="${esc(key)}">
    <div class="pcard-head">
      <span class="tool-tag" title="${esc((tool?.displayName || p.tool) + (version ? ' ' + version : ''))}">${esc(p.tool)}</span>
      <h3>${esc(p.name)}${p.isDefault ? ` <span class="muted small">(${esc(t('pr.normalHome'))})</span>` : ''}${p.imported ? ` <span class="chip" title="${esc(p.home)}">${esc(t('pr.importedTag'))}</span>` : ''}</h3>
      <button class="icon ghost small" data-act="edit" title="${esc(t('pr.edit'))}" aria-label="${esc(t('pr.edit'))}">✎</button>
    </div>
    <div class="pcard-acc">${esc(acc.account || acc.mode || '—')}${acc.plan ? ` <span class="chip">${esc(acc.plan)}</span>` : ''}</div>
    ${p.note ? `<div class="muted small">${esc(p.note)}</div>` : ''}
    ${(p.tags || []).length || defaults || envKeys.length ? `<div class="pcard-tags">${(p.tags || []).map((x) => `<span class="chip tag">#${esc(x)}</span>`).join(' ')}
      ${defaults ? `<span class="chip model" title="${esc(t('pr.defModel'))}">⚙ ${esc(defaults)}</span>` : ''}
      ${envKeys.length ? `<span class="chip" title="${esc(envKeys.join('\n'))}">${esc(t('pr.envChip', { n: envKeys.length }))}</span>` : ''}</div>` : ''}
    <div class="pcard-pills">${login} ${health}</div>
    ${missingHtml(p)}
    ${cooldownHtml(p)}
    ${usageHtml(p.usage)}
    ${p.canExec ? `<div class="pcard-stats small">
      <span>${esc(t('pr.running', { r: p.running || 0, q: p.queued || 0 }))}</span>
      <span class="muted">${esc(t('pr.day', { ok: p.succeeded24h || 0, fail: p.failed24h || 0 }))}</span>
    </div>
    <label class="pcard-par small">${esc(t('pr.parallel'))}
      <input type="number" min="1" max="16" value="${p.maxParallel}" data-act="parallel" aria-label="${esc(t('pr.parallel'))}">
    </label>` : `<div class="muted small">${esc(t('pr.noExec'))}</div>`}
    ${lastErr}
    <div class="pcard-actions">
      ${p.isDefault ? '' : `<button class="small" data-act="login">${esc(t('pr.login'))}</button>`}
      <button class="small ghost" data-act="terminal">${esc(t('pr.terminal'))}</button>
      ${p.canExec && p.exists ? `<a class="btn small ghost" href="#/run?profile=${enc(key)}">${esc(t('pr.run'))}</a>
        <button class="small ghost" data-act="probe" title="${esc(t('pr.probeHint'))}">${esc(t('pr.probe'))}</button>` : ''}
      ${p.isDefault ? '' : `<button class="small danger" data-act="remove">${esc(t('pr.remove'))}</button>`}
    </div>
  </article>`;
}

export default {
  id: 'profiles', icon: '◉', key: 'p',
  mount(root) {
    root.innerHTML = `<div class="toolbar"><button id="addBtn">+ ${esc(t('pr.add'))}</button>
      <button id="scanBtn" class="ghost">⌕ ${esc(t('pr.scan.btn'))}</button>
      <select id="toolFilter" aria-label="${esc(t('pr.form.tool'))}"><option value="">${esc(t('common.all'))}</option>
      ${store.tools.map((x) => `<option value="${esc(x.name)}">${esc(x.displayName || x.name)}</option>`).join('')}</select></div>
      <div id="cards" class="cards"></div>`;
    let checks = [];
    const filter = $('#toolFilter', root);
    filter.value = localStorage.getItem('aipToolFilter') || '';
    const render = () => {
      const ps = store.profiles.filter((p) => !filter.value || p.tool === filter.value);
      $('#cards', root).innerHTML = ps.length ? ps.map((p) => profileCard(p,
        checks.filter((c) => (c.status === 'FAIL' || c.status === 'WARN') && c.check.startsWith(profileKey(p) + ' ')))).join('')
        : `<p class="muted">${esc(t('pr.empty'))}</p>`;
    };
    const load = () => guarded(async () => { await loadProfiles(); render(); });
    const loadDoctor = () => guarded(async () => { checks = await api('GET', '/api/doctor'); render(); });
    emitLocal = () => { load(); loadDoctor(); };

    $('#addBtn', root).addEventListener('click', addModal);
    $('#scanBtn', root).addEventListener('click', scanModal);
    filter.addEventListener('change', () => { localStorage.setItem('aipToolFilter', filter.value); render(); });
    root.addEventListener('click', (e) => {
      const b = e.target.closest('[data-act]');
      if (!b || b.dataset.act === 'parallel') return;
      const p = store.profiles.find((x) => profileKey(x) === b.closest('[data-key]')?.dataset.key);
      if (!p) return;
      switch (b.dataset.act) {
        case 'login': loginModal(p.tool, p.name); break;
        case 'terminal': guarded(async () => { await api('POST', profilePath(p.tool, p.name) + '/terminal', {}); toast(t('pr.terminal') + ' · ' + profileKey(p)); }); break;
        case 'remove': removeModal(p); break;
        case 'edit': editModal(p); break;
        case 'probe': probe(p); break;
        case 'clearCooldown': guarded(async () => {
          await api('DELETE', profilePath(p.tool, p.name) + '/cooldown');
          toast(t('pr.cooldownCleared', { p: profileKey(p) }));
          load();
        }); break;
      }
    });
    root.addEventListener('change', (e) => {
      if (e.target.dataset.act !== 'parallel') return;
      const p = store.profiles.find((x) => profileKey(x) === e.target.closest('[data-key]').dataset.key);
      guarded(async () => {
        await api('PATCH', profilePath(p.tool, p.name), { maxParallel: Number(e.target.value) || 0 });
        toast(t('pr.savedParallel', { p: profileKey(p) }));
      });
    });
    load(); loadDoctor();
    const off = on('change', (k) => { if (k.profiles || k.tasks) load(); if (k.profiles) loadDoctor(); });
    return () => { off(); emitLocal = () => {}; };
  },
};
