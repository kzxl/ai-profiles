import { $, api, copy, duration, enc, esc, fmtTime, guarded, isActive, loadProfiles, on, profileKey, statusBadge, store, toast } from '../core.js';
import { t } from '../i18n.js';
import { markdown } from '../markdown.js';
import { tokensLabel } from './tasks.js';

const MAX = 6;

function formHtml() {
  const runnable = store.profiles.filter((p) => p.canExec && p.exists);
  const last = localStorage.getItem('aipLastCwd') || '';
  return `<form id="cmpForm" class="panel form">
    <p class="muted small">${esc(t('cmp.intro', { max: MAX }))}</p>
    <fieldset><legend>${esc(t('cmp.profiles'))}</legend><div class="row wrap gap" id="cmpProfiles">
      ${runnable.map((p) => `<label class="check"><input type="checkbox" value="${esc(profileKey(p))}"> ${esc(profileKey(p))}${p.account?.account ? ` <span class="muted small">${esc(p.account.account)}</span>` : ''}${p.cooldown ? ` <span class="pill warn">${esc(t('run.cooling'))}</span>` : ''}</label>`).join('') || `<span class="muted">${esc(t('run.noProfiles'))}</span>`}
    </div></fieldset>
    <div class="form-grid">
      <label class="span2">${esc(t('run.cwd'))}<input name="cwd" required value="${esc(last)}" placeholder="E:\\repo" autocomplete="off"></label>
      <label>${esc(t('run.timeout'))}<input name="timeoutMin" type="number" min="1" max="1440"></label>
      <label class="check span2"><input type="checkbox" name="worktree"> ${esc(t('cmp.worktree'))}</label>
    </div>
    <label>${esc(t('run.prompt'))}<textarea name="prompt" rows="8" required></textarea></label>
    <div class="row between"><span class="muted small" id="cmpCount"></span><button type="submit" id="cmpSubmit">${esc(t('cmp.submit'))} ▶</button></div>
  </form>
  <section id="cmpRecent"></section>`;
}

function cardHtml(tk) {
  const body = tk.lastMessage
    ? `<div class="md result">${markdown(tk.lastMessage)}</div>`
    : `<p class="muted">${esc(isActive(tk.status) ? t('tk.runningResult') : tk.error || t('tk.noResult'))}</p>`;
  const files = tk.changes?.files?.length;
  return `<article class="panel cmp-card">
    <header class="row between"><div>${statusBadge(tk.status)} <b>${esc(profileKey(tk))}</b></div>
      <div class="row"><button class="small ghost" data-copy="${esc(tk.id)}" ${tk.lastMessage ? '' : 'disabled'}>${esc(t('common.copy'))}</button>
      <a class="btn small ghost" href="#/tasks/${enc(tk.id)}">${esc(t('cmp.details'))}</a></div></header>
    <div class="muted small">${esc([duration(tk), tk.model, tk.tokens && tokensLabel(tk.tokens), files && t('cmp.files', { n: files })].filter(Boolean).join(' · '))}</div>
    ${body}
  </article>`;
}

export default {
  id: 'compare', icon: '⇆', key: 'k',
  mount(root, route) {
    let group = route.params[0] || '';
    let tasks = [];
    let timer = null;

    const showResults = async () => {
      tasks = await api('GET', '/api/tasks?limit=' + MAX + '&group=' + enc(group));
      if (!tasks.length) { root.innerHTML = `<p class="muted">${esc(t('cmp.notFound'))} <a href="#/compare">←</a></p>`; return; }
      const prompt = await api('GET', `/api/tasks/${enc(tasks[0].id)}`).then((d) => d.prompt).catch(() => tasks[0].promptPreview);
      tasks.sort((a, b) => profileKey(a).localeCompare(profileKey(b)));
      root.innerHTML = `<div class="row between"><a href="#/compare">← ${esc(t('cmp.new'))}</a><span class="muted small">${esc(fmtTime(tasks[0].created))} · <code>${esc(tasks[0].cwd)}</code></span></div>
        <details class="panel"><summary>${esc(t('tk.promptTab'))}</summary><pre>${esc(prompt || '')}</pre></details>
        <div class="cmp-grid" style="--cols:${Math.min(tasks.length, 3)}">${tasks.map(cardHtml).join('')}</div>`;
      clearTimeout(timer);
      if (tasks.some((x) => isActive(x.status))) timer = setTimeout(() => guarded(showResults), 3000);
    };

    const showForm = async () => {
      await loadProfiles();
      root.innerHTML = formHtml();
      const form = $('#cmpForm', root);
      const count = () => {
        const n = root.querySelectorAll('#cmpProfiles input:checked').length;
        $('#cmpCount', root).textContent = t('cmp.count', { n, max: MAX });
        $('#cmpSubmit', root).disabled = n < 2 || n > MAX;
      };
      $('#cmpProfiles', root).addEventListener('change', count);
      count();
      form.addEventListener('submit', (e) => {
        e.preventDefault();
        const btn = $('#cmpSubmit', root);
        btn.disabled = true;
        guarded(async () => {
          const worktree = form.worktree.checked;
          const res = await api('POST', '/api/compare', {
            profiles: [...root.querySelectorAll('#cmpProfiles input:checked')].map((i) => i.value),
            prompt: form.prompt.value, cwd: form.cwd.value, worktree, sandbox: worktree ? 'workspace-write' : 'read-only',
            timeoutSec: (Number(form.timeoutMin.value) || 0) * 60,
          });
          localStorage.setItem('aipLastCwd', form.cwd.value);
          const failed = res.runs.filter((r) => r.error);
          if (failed.length) toast(failed.map((r) => `${r.tool}/${r.profile}: ${r.error}`).join('\n'), 'error');
          if (res.runs.some((r) => r.task)) location.hash = '#/compare/' + enc(res.group);
        }).finally(count);
      });
      // Recent comparisons, newest first.
      const recent = await api('GET', '/api/tasks?limit=300').catch(() => []);
      const groups = new Map();
      for (const x of recent) if (x.group && !groups.has(x.group)) groups.set(x.group, x);
      const byGroup = (g) => recent.filter((x) => x.group === g).map((x) => profileKey(x)).join(', ');
      $('#cmpRecent', root).innerHTML = groups.size ? `<h3>${esc(t('cmp.recent'))}</h3><ul class="plain-list">${[...groups].slice(0, 15).map(([g, x]) =>
        `<li><a href="#/compare/${enc(g)}">${esc(fmtTime(x.created))}</a> <span class="muted small">${esc(byGroup(g))}</span> — ${esc(x.promptPreview.slice(0, 90))}</li>`).join('')}</ul>` : '';
    };

    root.addEventListener('click', (e) => {
      const b = e.target.closest('[data-copy]');
      if (!b) return;
      const tk = tasks.find((x) => x.id === b.dataset.copy);
      if (tk?.lastMessage) copy(tk.lastMessage);
    });
    guarded(group ? showResults : showForm);
    const off = on('change', (k) => { if (k.tasks && group && !timer) guarded(showResults); });
    return () => { off(); clearTimeout(timer); };
  },
};
