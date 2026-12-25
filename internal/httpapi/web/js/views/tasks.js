import { $, api, confirmDialog, copy, duration, enc, esc, fmtTime, guarded, isActive, kindLabel, modal, on, profileKey, sourceLabel, statusBadge, store, stream, toast, loadProfiles } from '../core.js';
import { t } from '../i18n.js';
import { markdown } from '../markdown.js';
import { Timeline } from '../timeline.js';

const PAGE = 50;
const STATUSES = ['queued', 'running', 'succeeded', 'failed', 'canceled', 'lost'];
const SOURCES = ['cli', 'mcp', 'http', 'schedule', 'probe'];

export default {
  id: 'tasks', icon: '☰', key: 't',
  mount(root, route) {
    const f = { status: '', profile: '', source: '', q: '', offset: 0 };
    let selected = null, detail = null, stopStream = null, tab = 'result', searchTimer = 0;

    root.innerHTML = `<div class="split">
      <section class="list-pane">
        <div class="filters">
          <input id="taskSearch" type="search" placeholder="${esc(t('tk.search'))}" aria-label="${esc(t('tk.search'))}">
          <select id="fStatus" aria-label="${esc(t('tk.status'))}"><option value="">${esc(t('tk.status'))}: ${esc(t('common.all'))}</option>${STATUSES.map((s) => `<option value="${s}">${esc(t('status.' + s))}</option>`).join('')}</select>
          <select id="fProfile" aria-label="${esc(t('tk.profile'))}"></select>
          <select id="fSource" aria-label="${esc(t('tk.source'))}"><option value="">${esc(t('tk.source'))}: ${esc(t('common.all'))}</option>${SOURCES.map((s) => `<option>${s}</option>`).join('')}</select>
          <button class="small ghost" id="pruneBtn">${esc(t('tk.prune'))}</button>
        </div>
        <div class="table-wrap"><table class="list tasks-table">
          <thead><tr><th>${esc(t('tk.time'))}</th><th>${esc(t('tk.profile'))}</th><th>${esc(t('tk.status'))}</th><th class="hide-sm">${esc(t('tk.source'))}</th><th class="hide-sm">${esc(t('tk.duration'))}</th><th>${esc(t('tk.prompt'))}</th></tr></thead>
          <tbody id="taskRows"></tbody></table></div>
        <div class="pager row between"><button class="small ghost" id="prevPage">← ${esc(t('common.prev'))}</button><span id="pageInfo" class="muted small"></span><button class="small ghost" id="nextPage">${esc(t('common.next'))} →</button></div>
      </section>
      <section class="detail-pane" id="detail" aria-live="polite"><p class="muted empty-detail">${esc(t('tk.pickOne'))}</p></section>
    </div>`;
    const el = (id) => root.querySelector('#' + id);

    const fillProfiles = async () => {
      if (!store.profiles.length) await loadProfiles();
      el('fProfile').innerHTML = `<option value="">${esc(t('tk.profile'))}: ${esc(t('common.all'))}</option>` +
        store.profiles.map((p) => `<option value="${esc(profileKey(p))}">${esc(profileKey(p))}</option>`).join('');
      el('fProfile').value = f.profile;
    };

    let rows = [];
    const loadList = () => guarded(async () => {
      const qs = new URLSearchParams({ limit: PAGE + 1, offset: f.offset });
      if (f.status) qs.set('status', f.status);
      if (f.source) qs.set('source', f.source);
      if (f.q) qs.set('q', f.q);
      if (f.profile) { const [tool, name] = f.profile.split('/'); qs.set('tool', tool); qs.set('profile', name); }
      const list = await api('GET', '/api/tasks?' + qs);
      const more = list.length > PAGE;
      rows = list.slice(0, PAGE);
      el('taskRows').innerHTML = rows.map((x) => `<tr class="clickable ${x.id === selected ? 'selected' : ''}" data-id="${esc(x.id)}" tabindex="0">
        <td class="nowrap small">${esc(fmtTime(x.created))}</td>
        <td class="nowrap">${esc(profileKey(x))}</td>
        <td>${statusBadge(x.status)}</td>
        <td class="nowrap small muted hide-sm">${esc(sourceLabel(x.source))}</td>
        <td class="nowrap small hide-sm">${esc(duration(x))}</td>
        <td class="ellipsis">${x.resumeOf ? '↪ ' : ''}${esc(x.promptPreview)}</td></tr>`).join('') ||
        `<tr><td colspan="6" class="muted">${esc(t('tk.empty'))}</td></tr>`;
      el('pageInfo').textContent = rows.length ? t('tk.page', { from: f.offset + 1, to: f.offset + rows.length }) : '';
      el('prevPage').disabled = f.offset === 0;
      el('nextPage').disabled = !more;
    });

    // ---- detail
    const renderDetail = () => {
      if (!detail) return;
      const tk = detail.task;
      const meta = [
        [t('tk.meta.cwd'), `<code>${esc(tk.cwd)}</code>`],
        [t('tk.meta.sandbox'), esc(tk.sandbox)],
        tk.model && [t('tk.meta.model'), esc(tk.model)],
        tk.effort && [t('tk.meta.effort'), esc(tk.effort)],
        [t('tk.meta.source'), esc(sourceLabel(tk.source))],
        [t('tk.meta.duration'), esc(duration(tk))],
        tk.exitCode != null && [t('tk.meta.exit'), esc(tk.exitCode)],
        tk.errorKind && [t('tk.meta.kind'), `<span class="s-failed">${esc(kindLabel(tk.errorKind))}</span>`],
        tk.retryAt && [t('tk.meta.retryAt'), esc(fmtTime(tk.retryAt))],
        tk.attempts > 1 && [t('tk.meta.attempts'), esc(tk.attempts)],
        tk.notBefore && isActive(tk.status) && [t('tk.meta.notBefore'), esc(fmtTime(tk.notBefore))],
        tk.workspace && [t('tk.meta.workspace'), wsLabel(tk.workspace)],
        tk.tokens && [t('tk.meta.tokens'), esc(tokensLabel(tk.tokens))],
        (tk.mcpServers || []).length && [t('tk.meta.mcp'), esc(tk.mcpServers.join(', '))],
        tk.group && [t('tk.meta.group'), `<a href="#/compare/${enc(tk.group)}">${esc(t('cmp.view'))}</a>`],
        tk.resumeOf && [t('tk.meta.resumeOf'), `<a href="#/tasks/${esc(tk.resumeOf)}">${esc(tk.resumeOf)}</a>`],
        tk.sessionId && [t('tk.meta.session'), `<code class="small">${esc(tk.sessionId)}</code>`],
      ].filter(Boolean);
      const tabs = ['result', 'timeline', ...(tk.workspace ? ['changes'] : []), 'prompt', 'raw'];
      if (!tabs.includes(tab)) tab = 'result';
      const nFiles = tk.changes?.files?.length || 0;
      const tabLabel = { result: t('tk.result'), timeline: t('tk.timeline'), changes: t('tk.changes') + (nFiles ? ` (${nFiles})` : ''), prompt: t('tk.promptTab'), raw: t('tk.raw') };
      el('detail').innerHTML = `
        <div class="detail-head">
          <div><div class="row">${statusBadge(tk.status)} <b>${esc(profileKey(tk))}</b> <span class="muted small">${esc(fmtTime(tk.created))}</span></div>
            <div class="muted small mono">${esc(tk.id)}</div></div>
          <div class="actions">
            ${isActive(tk.status) ? `<button class="small danger" data-act="cancel">${esc(t('tk.cancel'))}</button>` : ''}
            ${tk.sessionId && !isActive(tk.status) && !(tk.workspace?.mode === 'worktree' && tk.workspace.state) ? `<a class="btn small" href="#/run?resume=${enc(tk.id)}">${esc(t('tk.continue'))}</a>` : ''}
            ${!isActive(tk.status) ? `<button class="small ghost" data-act="rerun">${esc(t('tk.rerun'))}</button>` : ''}
            <a class="btn small ghost" href="#/run?from=${enc(tk.id)}">${esc(t('tk.edit'))}</a>
            <button class="small ghost" data-act="copyId">${esc(t('tk.copyId'))}</button>
          </div>
        </div>
        ${tk.error ? `<div class="callout fail">${esc(tk.error)}</div>` : ''}
        <dl class="meta">${meta.map(([k, v]) => `<div><dt>${esc(k)}</dt><dd>${v}</dd></div>`).join('')}</dl>
        <div class="tabs" role="tablist">${tabs.map((x) => `<button role="tab" aria-selected="${x === tab}" class="tab ${x === tab ? 'active' : ''}" data-tab="${x}">${esc(tabLabel[x])}</button>`).join('')}</div>
        <div class="tab-body" id="tabBody" role="tabpanel"></div>`;
      renderTab();
    };

    let rafPending = false;
    const renderTab = () => {
      if (!detail) return;
      const body = el('tabBody');
      if (!body) return;
      const tk = detail.task;
      if (tab === 'result') {
        body.innerHTML = tk.lastMessage
          ? `<div class="row end"><button class="small ghost" data-act="copyResult">${esc(t('common.copy'))}</button></div><div class="md result">${markdown(tk.lastMessage)}</div>`
          : `<p class="muted">${esc(isActive(tk.status) ? t('tk.runningResult') : t('tk.noResult'))}</p>${isActive(tk.status) ? detail.timeline.render() : ''}`;
      } else if (tab === 'timeline') {
        body.innerHTML = detail.timeline.render();
      } else if (tab === 'changes') {
        body.innerHTML = changesHtml(tk, detail.patch);
        if (detail.patch === undefined && tk.changes?.files?.length && !isActive(tk.status)) loadPatch();
      } else if (tab === 'prompt') {
        body.innerHTML = `<div class="row end"><button class="small ghost" data-act="copyPrompt">${esc(t('common.copy'))}</button></div>
          ${detail.instructions ? `<h4>${esc(t('tk.instructions'))}</h4><pre>${esc(detail.instructions)}</pre><h4>${esc(t('tk.promptTab'))}</h4>` : ''}<pre>${esc(detail.prompt ?? '')}</pre>`;
      } else {
        body.innerHTML = `<h4>${esc(t('tk.events'))} (${detail.raw.length})</h4><pre class="raw">${esc(detail.raw.slice(-300).join('\n')) || esc(t('tk.noEvents'))}</pre>
          ${detail.stderr ? `<h4>${esc(t('tk.stderr'))}</h4><pre class="raw">${esc(detail.stderr)}</pre>` : ''}`;
      }
    };
    const loadPatch = () => {
      const d = detail;
      d.patch = null;
      api('GET', `/api/tasks/${enc(d.task.id)}/patch`)
        .then((r) => { d.patch = r.patch || ''; })
        .catch(() => { d.patch = ''; })
        .finally(() => { if (detail === d && tab === 'changes') renderTab(); });
    };
    const wsAction = async (act, tk) => {
      const ws = tk.workspace;
      const repo = `<code>${esc(ws.repo)}</code>`;
      const msg = { apply: t('tk.applyConfirm', { repo }), discard: t('tk.discardConfirm', { b: `<code>${esc(ws.branch)}</code>` }), revert: t('tk.revertConfirm', { repo }) }[act];
      if (!(await confirmDialog(t('tk.' + act), msg, { danger: act !== 'apply', okLabel: t('tk.' + act) }))) return;
      const n = await api('POST', `/api/tasks/${enc(tk.id)}/${act}`);
      if (detail?.task.id === tk.id) { detail.task = n; renderDetail(); }
      toast(t({ apply: 'tk.applied', discard: 'tk.discarded', revert: 'tk.reverted' }[act]));
    };
    const scheduleTab = () => {
      if (rafPending) return;
      rafPending = true;
      requestAnimationFrame(() => { rafPending = false; renderTab(); });
    };

    const select = (id) => {
      stopStream?.();
      selected = id;
      root.querySelectorAll('#taskRows tr').forEach((r) => r.classList.toggle('selected', r.dataset.id === id));
      root.querySelector('.split').classList.toggle('has-detail', !!id);
      if (!id) { detail = null; el('detail').innerHTML = `<p class="muted empty-detail">${esc(t('tk.pickOne'))}</p>`; return; }
      el('detail').innerHTML = `<p class="muted">${esc(t('common.loading'))}</p>`;
      detail = null;
      let timeline = new Timeline();
      const raw = [];
      guarded(async () => {
        const d = await api('GET', `/api/tasks/${enc(id)}?events=1`);
        if (selected !== id) return;
        timeline = new Timeline(d.task.format);
        detail = { task: d.task, prompt: d.prompt, instructions: d.instructions, stderr: d.stderr, timeline, raw };
        renderDetail();
        stopStream = stream(`/api/tasks/${enc(id)}/stream?offset=0`, {
          task: (tk) => {
            if (!detail || selected !== id) return;
            const changed = tk.status !== detail.task.status || tk.lastMessage !== detail.task.lastMessage;
            detail.task = tk;
            if (changed) renderDetail();
          },
          events: (m) => {
            if (!detail || selected !== id) return;
            timeline.add(m.lines);
            raw.push(...m.lines);
            if (raw.length > 2000) raw.splice(0, raw.length - 2000);
            if (tab !== 'prompt') scheduleTab();
          },
          end: async () => {
            const d2 = await api('GET', `/api/tasks/${enc(id)}?events=1`).catch(() => null);
            if (d2 && detail && selected === id) { detail.stderr = d2.stderr; detail.task = d2.task; detail.patch = undefined; renderDetail(); }
          },
        });
      });
    };

    // ---- events
    el('taskSearch').addEventListener('input', (e) => {
      clearTimeout(searchTimer);
      searchTimer = setTimeout(() => { f.q = e.target.value.trim(); f.offset = 0; loadList(); }, 250);
    });
    for (const [id, key] of [['fStatus', 'status'], ['fProfile', 'profile'], ['fSource', 'source']]) {
      el(id).addEventListener('change', (e) => { f[key] = e.target.value; f.offset = 0; loadList(); });
    }
    el('prevPage').addEventListener('click', () => { f.offset = Math.max(0, f.offset - PAGE); loadList(); });
    el('nextPage').addEventListener('click', () => { f.offset += PAGE; loadList(); });
    const openRow = (row) => { if (row) location.hash = '#/tasks/' + row.dataset.id; };
    el('taskRows').addEventListener('click', (e) => openRow(e.target.closest('tr[data-id]')));
    el('taskRows').addEventListener('keydown', (e) => {
      const row = e.target.closest('tr[data-id]');
      if (!row) return;
      if (e.key === 'Enter') openRow(row);
      if (e.key === 'ArrowDown') { e.preventDefault(); row.nextElementSibling?.focus(); }
      if (e.key === 'ArrowUp') { e.preventDefault(); row.previousElementSibling?.focus(); }
    });
    el('detail').addEventListener('click', (e) => {
      const tb = e.target.closest('[data-tab]');
      if (tb) { tab = tb.dataset.tab; renderDetail(); return; }
      const b = e.target.closest('[data-act]');
      if (!b || !detail) return;
      const tk = detail.task;
      switch (b.dataset.act) {
        case 'cancel': guarded(async () => { await api('POST', `/api/tasks/${enc(tk.id)}/cancel`); toast(t('tk.cancelRequested')); }); break;
        case 'rerun': guarded(async () => {
          const n = await api('POST', `/api/tasks/${enc(tk.id)}/rerun`);
          toast(t('tk.rerunStarted', { id: n.id }));
          location.hash = '#/tasks/' + n.id;
        }); break;
        case 'copyId': copy(tk.id); break;
        case 'copyResult': copy(tk.lastMessage); break;
        case 'copyPrompt': copy(detail.prompt || ''); break;
        case 'copyPatch': copy(detail.patch || ''); break;
        case 'apply': case 'discard': case 'revert': guarded(() => wsAction(b.dataset.act, tk)); break;
      }
    });
    el('pruneBtn').addEventListener('click', () => pruneModal(loadList));

    fillProfiles();
    loadList();
    select(route.params[0] || null);
    const off = on('change', (k) => { if (k.tasks) loadList(); if (k.profiles) fillProfiles(); });
    this.update = (r) => { if ((r.params[0] || null) !== selected) select(r.params[0] || null); };
    return () => { off(); stopStream?.(); this.update = null; };
  },
};

const fmtNum = (n) => Number(n || 0).toLocaleString();

export function tokensLabel(x) {
  let s = t('tk.tokens', { in: fmtNum(x.input), out: fmtNum(x.output) });
  if (x.cached) s += ` (${fmtNum(x.cached)} ${t('sx.cached')})`;
  if (x.costUsd) s += ` · $${x.costUsd.toFixed(4)}`;
  return s;
}

function wsLabel(ws) {
  const mode = ws.mode === 'worktree' ? t('tk.ws.worktree', { b: ws.branch }) : t('tk.ws.inplace');
  const state = ws.state ? t('tk.ws.state.' + ws.state) : '';
  return `${esc(mode)}${state ? ` · <b>${esc(state)}</b>` : ''}`;
}

function changesHtml(tk, patch) {
  const ws = tk.workspace, ch = tk.changes;
  if (isActive(tk.status)) return `<p class="muted">${esc(t('tk.runningResult'))}</p>`;
  const files = ch?.files || [];
  const open = !ws.state;
  const acts = [];
  if (open && ws.mode === 'worktree') {
    if (files.length) acts.push(`<button class="small" data-act="apply">${esc(t('tk.apply'))}</button>`);
    acts.push(`<button class="small ghost danger" data-act="discard">${esc(t('tk.discard'))}</button>`);
  } else if (open && files.length) {
    acts.push(`<button class="small ghost danger" data-act="revert">${esc(t('tk.revert'))}</button>`);
  }
  if (patch) acts.push(`<button class="small ghost" data-act="copyPatch">${esc(t('common.copy'))}</button>`);
  const state = ws.state ? t('tk.ws.state.' + ws.state) : (ws.mode === 'worktree' ? t('tk.ws.pending') : '');
  const head = `<div class="row between wrap gap changes-head">
    <div><b>${esc(files.length ? t('tk.changesSummary', { n: files.length, a: ch.added, d: ch.deleted }) : t('tk.noChanges'))}</b>
      <div class="muted small"><code>${esc(ws.repo)}</code>${ws.path && open ? ` · <code>${esc(ws.path)}</code>` : ''}${state ? ' · ' + esc(state) : ''}</div></div>
    <div class="row gap">${acts.join('')}</div></div>`;
  if (!files.length) return head;
  const list = `<table class="plain changes-files">${files.map((f) => `<tr>
    <td><span class="fstat fstat-${esc(f.status)}">${esc(f.status)}</span></td><td class="mono small">${esc(f.path)}</td>
    <td class="nowrap small">${f.binary ? esc(t('tk.binary')) : `<span class="d-add">+${f.added}</span> <span class="d-del">−${f.deleted}</span>`}</td></tr>`).join('')}</table>`;
  let diff = '';
  if (ch.truncated) diff = `<p class="muted">${esc(t('tk.patchTruncated', { b: ws.branch || '-' }))}</p>`;
  else if (patch === null || patch === undefined) diff = `<p class="muted">${esc(t('common.loading'))}</p>`;
  else if (patch) diff = diffHtml(patch);
  return head + list + diff;
}

const MAX_DIFF_LINES = 4000;
function diffHtml(patch) {
  const lines = patch.split('\n');
  const out = lines.slice(0, MAX_DIFF_LINES).map((l) => {
    let c = '';
    if (l.startsWith('diff --git')) c = 'd-file';
    else if (l.startsWith('+++') || l.startsWith('---') || l.startsWith('index ') || /^(new|deleted) file mode/.test(l)) c = 'd-meta';
    else if (l.startsWith('@@')) c = 'd-hunk';
    else if (l.startsWith('+')) c = 'd-add';
    else if (l.startsWith('-')) c = 'd-del';
    return `<span class="${c}">${esc(l)}</span>`;
  });
  if (lines.length > MAX_DIFF_LINES) out.push(`<span class="d-meta">… ${lines.length - MAX_DIFF_LINES} more lines</span>`);
  return `<pre class="diff">${out.join('\n')}</pre>`;
}

export function pruneModal(after) {
  modal({
    title: t('tk.prune.title'),
    body: `<form class="form" id="pruneForm"><label>${esc(t('tk.prune.days'))}<input name="days" type="number" min="0" value="30"></label></form>`,
    actions: [{ label: t('common.cancel'), kind: 'ghost' }, { label: t('common.delete'), kind: 'danger solid', onClick: async (el) => {
      const days = Number(new FormData($('#pruneForm', el)).get('days')) || 0;
      const r = await api('POST', '/api/tasks/prune', { days });
      toast(t('tk.prune.done', { n: r.deleted }));
      after?.();
    } }],
  });
}
