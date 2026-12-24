import { api, confirmDialog, esc, fmtAgo, modal, guarded, kindLabel, loadProfiles, on, profileKey, sourceLabel, statusBadge, store } from '../core.js';
import { t } from '../i18n.js';

function card(label, value, sub = '', cls = '') {
  return `<div class="stat ${cls}"><div class="stat-label">${esc(label)}</div><div class="stat-value">${esc(value)}</div><div class="stat-sub muted">${esc(sub)}</div></div>`;
}

export default {
  id: 'overview', icon: '▦', key: 'o',
  mount(root) {
    root.innerHTML = `<div id="ovStats" class="stats"></div>
      <div class="cols">
        <section class="panel"><h2>${esc(t('ov.load'))}</h2><div id="ovLoad"></div></section>
        <section class="panel"><h2>${esc(t('ov.orchestrators'))}</h2><div id="ovClients"></div><h3>${esc(t('ov.sources'))}</h3><div id="ovSources"></div></section>
      </div>
      <section class="panel"><div class="row between"><h2>${esc(t('ov.recent'))}</h2><a href="#/tasks">${esc(t('ov.viewAll'))} →</a></div><div id="ovRecent"></div></section>
      <section class="panel"><div class="row between"><h2>${esc(t('ov.clis'))}</h2><button class="small ghost" id="ovLatest">${esc(t('ov.checkLatest'))}</button></div><div id="ovTools"></div></section>`;
    const el = (id) => root.querySelector('#' + id);

    const renderTools = (tools) => {
      el('ovTools').innerHTML = `<table class="list"><tbody>${tools.map((x) => {
        const v = x.versionInfo || {};
        let state = !x.installed ? `<span class="muted">${esc(t('ov.notInstalled'))}</span>`
          : v.min && !v.meetsMin ? `<span class="s-failed">${esc(t('ov.minVersion', { v: v.min }))}</span>`
            : v.updateAvailable ? `<span class="s-queued">${esc(t('ov.update', { v: v.latest }))}</span>`
              : v.latest ? `<span class="s-succeeded">${esc(t('ov.upToDate'))}</span>` : '';
        if (!state && v.error && v.error.startsWith('latest')) state = `<span class="muted">${esc(t('ov.latestFailed'))}</span>`;
        const canUpdate = x.installed && ((x.version?.updateArgs || []).length || x.version?.npmPackage);
        return `<tr><td class="nowrap"><b>${esc(x.displayName || x.name)}</b> <span class="muted small">${esc(x.name)}</span></td>
          <td class="nowrap mono">${esc(v.version || '—')}</td><td class="small">${state}</td>
          <td class="small muted ellipsis" title="${esc(v.path || '')}">${esc(v.path || '')}</td>
          <td class="nowrap">${canUpdate ? `<button class="small ${v.updateAvailable || (v.min && !v.meetsMin) ? '' : 'ghost'}" data-update="${esc(x.name)}">${esc(t('ov.updateBtn'))}</button>` : ''}</td></tr>`;
      }).join('')}</tbody></table>`;
    };
    renderTools(store.tools);
    el('ovLatest').addEventListener('click', (e) => guarded(async () => {
      e.target.disabled = true;
      try { store.tools = await api('GET', '/api/tools?latest=1'); renderTools(store.tools); } finally { e.target.disabled = false; }
    }));
    el('ovTools').addEventListener('click', (e) => {
      const b = e.target.closest('[data-update]');
      if (b) guarded(() => updateTool(b.dataset.update, b));
    });
    const updateTool = async (name, btn) => {
      const x = store.tools.find((a) => a.name === name);
      const label = x?.displayName || name;
      if (!(await confirmDialog(t('ov.updateTitle', { t: label }), esc(t('ov.updateConfirm', { t: label })), { okLabel: t('ov.updateBtn') }))) return;
      btn.disabled = true;
      btn.textContent = t('ov.updating');
      let r;
      try { r = await api('POST', `/api/tools/${encodeURIComponent(name)}/update`); } finally { btn.disabled = false; btn.textContent = t('ov.updateBtn'); }
      store.tools = await api('GET', '/api/tools');
      renderTools(store.tools);
      const title = r.error ? t('ov.updateFailed') : t('ov.updated', { t: label, v: r.versionInfo?.version || '?' });
      modal({ title, body: `${r.error ? `<div class="callout fail">${esc(r.error)}</div>` : ''}<pre class="raw">${esc(r.output || '')}</pre>`, actions: [{ label: t('common.close') }] });
    };

    const loadMain = () => guarded(async () => {
      const [, recent] = await Promise.all([loadProfiles(), api('GET', '/api/tasks?limit=8')]);
      const s = store.stats, ps = store.profiles;
      const logged = ps.filter((p) => p.account?.loggedIn).length;
      el('ovStats').innerHTML = card(t('ov.profiles'), ps.length, t('ov.loggedIn', { n: logged })) +
        card(t('ov.running'), s.running, '', s.running ? 'info' : '') + card(t('ov.queued'), s.queued, '', s.queued ? 'warn' : '') +
        card(t('ov.ok24'), s.succeeded24h, '', 'ok') + card(t('ov.fail24'), s.failed24h, '', s.failed24h ? 'fail' : '');

      el('ovLoad').innerHTML = ps.filter((p) => p.canExec).map((p) => {
        const st = s.profiles[profileKey(p)] || {};
        const busy = st.running || 0, max = p.maxParallel || 1;
        const pct = Math.min(100, Math.round((busy / max) * 100));
        return `<div class="load-row">
          <div class="load-name"><b>${esc(profileKey(p))}</b> <span class="muted small">${esc(p.account?.account || '')}</span></div>
          <div class="bar" role="meter" aria-valuemin="0" aria-valuemax="${max}" aria-valuenow="${busy}" aria-label="${esc(profileKey(p))}"><span style="width:${pct}%"></span></div>
          <div class="load-num small">${busy}/${max}${st.queued ? ` <span class="s-queued">+${st.queued}</span>` : ''}</div>
          <div class="small">${p.cooldown ? `<span class="s-failed" title="${esc(p.cooldown.message || '')}">⏸ ${esc(kindLabel(p.cooldown.kind))}</span>`
            : st.lastError && st.lastError.id === st.lastTask?.id
            ? `<a class="s-failed" href="#/tasks/${esc(st.lastError.id)}" title="${esc(st.lastError.error)}">${esc(t('ov.lastError'))}</a>`
            : st.lastTask ? statusBadge(st.lastTask.status) : ''}</div>
        </div>`;
      }).join('') || `<p class="muted">${esc(t('pr.empty'))}</p>`;

      el('ovSources').innerHTML = Object.entries(s.bySource24h).map(([k, n]) => `<span class="chip">${esc(k)} <b>${n}</b></span>`).join(' ') || `<span class="muted">${esc(t('common.none'))}</span>`;
      el('ovRecent').innerHTML = recent.length ? `<table class="list"><tbody>${recent.map((x) => `<tr class="clickable" data-href="#/tasks/${esc(x.id)}">
        <td class="nowrap small muted">${esc(fmtAgo(x.created))}</td><td class="nowrap">${esc(profileKey(x))}</td><td>${statusBadge(x.status)}</td>
        <td class="small muted nowrap">${esc(sourceLabel(x.source))}</td><td class="ellipsis">${esc(x.promptPreview)}</td></tr>`).join('')}</tbody></table>`
        : `<p class="muted">${esc(t('ov.noTasks'))}</p>`;
    });

    const loadClients = () => guarded(async () => {
      const clients = await api('GET', '/api/clients');
      el('ovClients').innerHTML = clients.length ? `<ul class="clients">${clients.map((c) => `<li><span class="dot ok"></span><b>${esc(c.name)}</b> <span class="muted small">${esc(c.version || '')} · ${esc(t('cn.since', { ago: fmtAgo(c.connected) }))}</span></li>`).join('')}</ul>`
        : `<p class="muted">${esc(t('ov.noClients'))}</p>`;
    });

    root.addEventListener('click', (e) => {
      const row = e.target.closest('[data-href]');
      if (row && !e.target.closest('a')) location.hash = row.dataset.href;
    });
    loadMain(); loadClients();
    return on('change', (k) => { if (k.tasks || k.profiles) loadMain(); if (k.clients) loadClients(); });
  },
};
