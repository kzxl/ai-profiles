import { $, api, enc, esc, fmtAgo, guarded, loadProfiles, modal, on, profileKey, profilePath, store, toast } from '../core.js';
import { t } from '../i18n.js';

// Login modal: runs `<tool> login` in the background and shows its URL / device code.
export function loginModal(tool, name, device = false) {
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
      ${!ls.device && ls.status !== 'succeeded' ? `<button class="small ghost" id="lgDevice">${esc(t('lg.device'))}</button>` : ''}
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

function addModal() {
  const tools = store.tools;
  modal({
    title: t('pr.add'),
    body: `<form id="addForm" class="form">
      <label>${esc(t('pr.form.tool'))}<select name="tool">${tools.map((x) => `<option ${x.installed ? '' : 'disabled'}>${esc(x.name)}</option>`).join('')}</select></label>
      <label>${esc(t('pr.form.name'))}<input name="name" required pattern="[a-z0-9][a-z0-9_-]{0,31}" placeholder="work" autocomplete="off"><small class="muted">${esc(t('pr.form.nameHint'))}</small></label>
      <label>${esc(t('pr.form.note'))}<input name="note" placeholder="Team plan · project X"></label>
      <label>${esc(t('pr.form.parallel'))}<input name="maxParallel" type="number" min="1" max="16" value="2"></label>
      <label class="check"><input type="checkbox" name="login" checked> ${esc(t('pr.form.login'))}</label>
      <label class="check"><input type="checkbox" name="deviceAuth"> ${esc(t('pr.form.device'))}</label>
    </form>`,
    actions: [
      { label: t('common.cancel'), kind: 'ghost' },
      { label: t('pr.add'), onClick: async (el) => {
        const form = $('#addForm', el);
        if (!form.reportValidity()) return false;
        const f = new FormData(form);
        const res = await api('POST', '/api/profiles', {
          tool: f.get('tool'), name: f.get('name'), note: f.get('note'), maxParallel: Number(f.get('maxParallel')) || 0,
        });
        toast(t('pr.created', { p: profileKey(res.profile) }));
        emitLocal();
        if (f.get('login') === 'on') setTimeout(() => loginModal(res.profile.tool, res.profile.name, f.get('deviceAuth') === 'on'), 150);
      } },
    ],
  });
}

function removeModal(p) {
  const key = profileKey(p);
  const m = modal({
    title: t('pr.rm.title', { p: key }),
    body: `<form id="rmForm" class="form">
      <label class="check"><input type="radio" name="mode" value="keep" checked> ${esc(t('pr.rm.keep'))}</label>
      <label class="check"><input type="radio" name="mode" value="purge"> ${esc(t('pr.rm.purge'))}</label>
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

function noteModal(p) {
  modal({
    title: t('pr.editNote') + ' · ' + profileKey(p),
    body: `<form class="form" id="noteForm"><label>${esc(t('pr.note'))}<input name="note" value="${esc(p.note)}"></label></form>`,
    actions: [
      { label: t('common.cancel'), kind: 'ghost' },
      { label: t('common.save'), onClick: async (el) => {
        await api('PATCH', profilePath(p.tool, p.name), { note: new FormData($('#noteForm', el)).get('note') });
        emitLocal();
      } },
    ],
  });
}

function profileCard(p, stats, issues) {
  const acc = p.account || {};
  const key = profileKey(p);
  const st = stats[key] || {};
  const login = !p.exists ? `<span class="pill fail">${esc(t('pr.missing'))}</span>`
    : acc.loggedIn ? `<span class="pill ok">${esc(t('pr.loggedIn'))}</span>` : `<span class="pill warn">${esc(t('pr.notLoggedIn'))}</span>`;
  const health = issues.length
    ? `<a class="pill ${issues.some((c) => c.status === 'FAIL') ? 'fail' : 'warn'}" href="#/doctor" title="${esc(issues.map((c) => c.check + ': ' + c.detail).join('\n'))}">${esc(t('pr.health', { n: issues.length }))}</a>`
    : `<span class="pill muted-pill">${esc(t('pr.healthy'))}</span>`;
  const lastErr = st.lastError && st.lastError.id === st.lastTask?.id
    ? `<a class="last-error" href="#/tasks/${esc(st.lastError.id)}" title="${esc(st.lastError.error)}">⚠ ${esc(t('pr.lastError'))} · ${esc(fmtAgo(st.lastError.created))}: ${esc((st.lastError.error || '').slice(0, 90))}</a>` : '';
  return `<article class="pcard" data-key="${esc(key)}">
    <div class="pcard-head">
      <span class="tool-tag">${esc(p.tool)}</span>
      <h3>${esc(p.name)}${p.isDefault ? ` <span class="muted small">(${esc(t('pr.normalHome'))})</span>` : ''}</h3>
      <button class="icon ghost small" data-act="note" title="${esc(t('pr.editNote'))}" aria-label="${esc(t('pr.editNote'))}" ${p.isDefault ? 'hidden' : ''}>✎</button>
    </div>
    <div class="pcard-acc">${esc(acc.account || acc.mode || '—')}${acc.plan ? ` <span class="chip">${esc(acc.plan)}</span>` : ''}</div>
    ${p.note ? `<div class="muted small">${esc(p.note)}</div>` : ''}
    <div class="pcard-pills">${login} ${health}</div>
    ${p.canExec ? `<div class="pcard-stats small">
      <span>${esc(t('pr.running', { r: st.running || 0, q: st.queued || 0 }))}</span>
      <span class="muted">${esc(t('pr.day', { ok: st.succeeded24h || 0, fail: st.failed24h || 0 }))}</span>
    </div>
    <label class="pcard-par small">${esc(t('pr.parallel'))}
      ${p.isDefault ? `<b>${p.maxParallel}</b>` : `<input type="number" min="1" max="16" value="${p.maxParallel}" data-act="parallel" aria-label="${esc(t('pr.parallel'))}">`}
    </label>` : `<div class="muted small">${esc(t('pr.noExec'))}</div>`}
    ${lastErr}
    <div class="pcard-actions">
      ${p.isDefault ? '' : `<button class="small" data-act="login">${esc(t('pr.login'))}</button>`}
      <button class="small ghost" data-act="terminal">${esc(t('pr.terminal'))}</button>
      ${p.canExec && p.exists ? `<a class="btn small ghost" href="#/run?profile=${enc(key)}">${esc(t('pr.run'))}</a>` : ''}
      ${p.isDefault ? '' : `<button class="small danger" data-act="remove">${esc(t('pr.remove'))}</button>`}
    </div>
  </article>`;
}

export default {
  id: 'profiles', icon: '◉', key: 'p',
  mount(root) {
    root.innerHTML = `<div class="toolbar"><button id="addBtn">+ ${esc(t('pr.add'))}</button></div><div id="cards" class="cards"></div>`;
    let checks = [];
    const render = () => {
      const ps = store.profiles;
      $('#cards', root).innerHTML = ps.length ? ps.map((p) => profileCard(p, store.stats?.profiles || {},
        checks.filter((c) => (c.status === 'FAIL' || c.status === 'WARN') && c.check.startsWith(profileKey(p) + ' ')))).join('')
        : `<p class="muted">${esc(t('pr.empty'))}</p>`;
    };
    const load = () => guarded(async () => { await loadProfiles(); render(); });
    const loadDoctor = () => guarded(async () => { checks = await api('GET', '/api/doctor'); render(); });
    emitLocal = () => { load(); loadDoctor(); };

    $('#addBtn', root).addEventListener('click', addModal);
    root.addEventListener('click', (e) => {
      const b = e.target.closest('[data-act]');
      if (!b || b.dataset.act === 'parallel') return;
      const p = store.profiles.find((x) => profileKey(x) === b.closest('[data-key]').dataset.key);
      if (!p) return;
      switch (b.dataset.act) {
        case 'login': loginModal(p.tool, p.name); break;
        case 'terminal': guarded(async () => { await api('POST', profilePath(p.tool, p.name) + '/terminal', {}); toast(t('pr.terminal') + ' · ' + profileKey(p)); }); break;
        case 'remove': removeModal(p); break;
        case 'note': noteModal(p); break;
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
