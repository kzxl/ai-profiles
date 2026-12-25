import { $, api, enc, esc, guarded, loadProfiles, modal, profileKey, store, toast } from '../core.js';
import { t } from '../i18n.js';

// Templates used to live in localStorage (prompt only); move them to the server once.
const OLD_TPL_KEY = 'aipTemplates';
async function migrateTemplates() {
  let old = [];
  try { old = JSON.parse(localStorage.getItem(OLD_TPL_KEY)) || []; } catch { /* ignore */ }
  for (const x of old) {
    if (x?.name && x?.prompt) await api('PUT', '/api/templates/' + enc(x.name), { request: { prompt: x.prompt } }).catch(() => {});
  }
  localStorage.removeItem(OLD_TPL_KEY);
}

export default {
  id: 'run', icon: '▶', key: 'r',
  mount(root, route) {
    const resumeId = route.query.get('resume');
    const fromId = route.query.get('from');
    root.innerHTML = `<form id="runForm" class="panel form run-form">
      <div id="resumeBanner" class="callout info hidden"></div>
      <div class="form-grid">
        <label class="span2">${esc(t('run.profile'))}<select name="profile" id="runProfile" required></select></label>
        <label class="span2">${esc(t('run.cwd'))}<input name="cwd" id="runCwd" list="cwdList" required placeholder="E:\\repo" autocomplete="off"><datalist id="cwdList"></datalist></label>
        <label>${esc(t('run.sandbox'))}<select name="sandbox" id="runSandbox" title="${esc(t('run.sandboxHelp'))}"></select></label>
        <label>${esc(t('run.model'))}<input name="model" list="runModels" autocomplete="off"><datalist id="runModels"></datalist></label>
        <label>${esc(t('run.effort'))}<input name="effort" list="runEfforts" autocomplete="off"><datalist id="runEfforts"></datalist></label>
        <label>${esc(t('run.timeout'))}<input name="timeoutMin" type="number" min="1" max="1440"></label>
        <label>${esc(t('run.retries'))}<input name="retries" type="number" min="0" max="3" value="0"></label>
        <label class="check span2" id="runWorktreeWrap"><input type="checkbox" name="worktree"> ${esc(t('run.worktree'))}</label>
        <label class="check span2" id="runWaitWrap" hidden><input type="checkbox" name="waitCooldown"> ${esc(t('run.waitCooldown'))}</label>
        <label class="check span2" id="runIgnoreWrap" hidden><input type="checkbox" name="ignoreCooldown"> ${esc(t('run.ignoreCooldown'))}</label>
      </div>
      <details class="advanced" id="runAdvanced"><summary>${esc(t('run.advanced'))}</summary>
        <label>${esc(t('run.instructions'))}<textarea name="instructions" rows="4" maxlength="65536"></textarea></label>
        <p class="muted small">${esc(t('run.instructionsHint'))}</p>
        <fieldset class="mcp-pick"><legend>${esc(t('run.mcp'))}</legend><div id="runMcp" class="row wrap gap"></div></fieldset>
      </details>
      <div class="row between prompt-head">
        <label for="runPrompt">${esc(t('run.prompt'))}</label>
        <div class="row">
          <select id="tplSelect" aria-label="${esc(t('run.templates'))}"></select>
          <button type="button" class="small ghost" id="tplSave">${esc(t('run.saveTpl'))}</button>
          <button type="button" class="small ghost" id="tplDelete" title="${esc(t('run.tplDelete'))}" aria-label="${esc(t('run.tplDelete'))}">🗑</button>
        </div>
      </div>
      <textarea name="prompt" id="runPrompt" rows="12" required></textarea>
      <div class="row between"><span class="muted small">${esc(t('run.hint'))} · ${esc(t('run.sandboxHelp'))}</span><button type="submit" id="runSubmit">${esc(t('run.submit'))} ▶</button></div>
    </form>`;
    const form = $('#runForm', root);
    const sel = $('#runProfile', root);

    let modelsFor = '';
    let presets = [];
    const renderMcp = (x) => {
      const box = $('#runMcp', root);
      const checked = new Set([...box.querySelectorAll('input:checked')].map((i) => i.value));
      if (!(x?.exec?.mcpConfigArgs || []).length) box.innerHTML = `<span class="muted small">${esc(t('run.mcpUnsupported'))}</span>`;
      else if (!presets.length) box.innerHTML = `<span class="muted small">${esc(t('run.mcpNone'))} <a href="#/settings">→</a></span>`;
      else box.innerHTML = presets.map((n) => `<label class="check"><input type="checkbox" value="${esc(n)}" ${checked.has(n) ? 'checked' : ''}> ${esc(n)}</label>`).join('');
    };
    const updateSandboxes = () => {
      const tool = (sel.value || '').split('/')[0];
      const x = store.tools.find((a) => a.name === tool);
      const list = x?.exec?.sandboxes || [];
      const keep = $('#runSandbox', root).value;
      $('#runSandbox', root).innerHTML = list.map((s) => `<option ${s === (keep || x.exec.defaultSandbox) ? 'selected' : ''}>${esc(s)}</option>`).join('');
      const p = store.profiles.find((q) => profileKey(q) === sel.value);
      form.model.placeholder = p?.defaultModel || t('pr.toolDefault');
      form.effort.placeholder = p?.defaultEffort || t('pr.toolDefault');
      form.effort.disabled = !(x?.exec?.effortArgs || []).length;
      $('#runIgnoreWrap', root).hidden = !p?.cooldown;
      $('#runWaitWrap', root).hidden = !p?.cooldown;
      renderMcp(x);
      if (tool && tool !== modelsFor) {
        modelsFor = tool;
        api('GET', '/api/models?tool=' + encodeURIComponent(tool)).then((m) => {
          $('#runModels', root).innerHTML = m.models.map((v) => `<option value="${esc(v)}">`).join('');
          $('#runEfforts', root).innerHTML = m.efforts.map((v) => `<option value="${esc(v)}">`).join('');
        }).catch(() => {});
      }
    };
    let tpls = [];
    const renderTemplates = async () => {
      tpls = await api('GET', '/api/templates').catch(() => []);
      $('#tplSelect', root).innerHTML = `<option value="">${esc(tpls.length ? t('run.templates') + '…' : t('run.noTpl'))}</option>` +
        tpls.map((x, i) => `<option value="${i}">${esc(x.name)}${x.request.tool ? ' · ' + esc(x.request.tool + '/' + x.request.profile) : ''}</option>`).join('');
    };
    // Fills the form from a saved request (or a task's request).
    const applyRequest = (r, { prompt = true } = {}) => {
      if (r.tool && r.profile) {
        const key = r.tool + '/' + r.profile;
        if ([...sel.options].some((o) => o.value === key)) sel.value = key;
        updateSandboxes();
      }
      if (r.cwd) $('#runCwd', root).value = r.cwd;
      if (r.sandbox) $('#runSandbox', root).value = r.sandbox;
      if (r.tool) {
        form.model.value = r.model || '';
        form.effort.value = r.effort || '';
        form.retries.value = r.retries || 0;
        form.timeoutMin.value = r.timeoutSec ? Math.round(r.timeoutSec / 60) : '';
        form.worktree.checked = !!r.worktree;
        form.instructions.value = r.instructions || '';
        root.querySelectorAll('#runMcp input').forEach((i) => { i.checked = (r.mcpServers || []).includes(i.value); });
        if (r.instructions || (r.mcpServers || []).length) $('#runAdvanced', root).open = true;
      }
      if (prompt) form.prompt.value = r.prompt || '';
    };
    const currentRequest = () => {
      const [tool, profile] = sel.value.split('/');
      return { tool, profile, cwd: $('#runCwd', root).value, sandbox: $('#runSandbox', root).value, worktree: form.worktree.checked,
        model: form.model.value, effort: form.effort.disabled ? '' : form.effort.value, retries: Number(form.retries.value) || 0,
        timeoutSec: (Number(form.timeoutMin.value) || 0) * 60, instructions: form.instructions.value.trim(),
        mcpServers: [...root.querySelectorAll('#runMcp input:checked')].map((i) => i.value), prompt: form.prompt.value };
    };

    const fill = async () => {
      const [, st] = await Promise.all([loadProfiles(), api('GET', '/api/settings').catch(() => ({}))]);
      presets = Object.keys(st.mcpPresets || {}).sort();
      const runnable = store.profiles.filter((p) => p.canExec && p.exists);
      if (!runnable.length) { form.innerHTML = `<p class="muted">${esc(t('run.noProfiles'))}</p>`; return; }
      sel.innerHTML = runnable.map((p) => {
        const load = t('run.load', { r: p.running || 0, max: p.maxParallel });
        const tags = (p.tags || []).length ? ' #' + p.tags.join(' #') : '';
        const cool = p.cooldown ? ' ⏸ ' + t('run.cooling') : '';
        return `<option value="${esc(profileKey(p))}">${esc(profileKey(p))}${p.account?.account ? ' — ' + esc(p.account.account) : ''} (${esc(load)})${esc(tags + cool)}</option>`;
      }).join('');
      const cwds = [...new Set([localStorage.getItem('aipLastCwd'), ...(store.stats.recentCwds || [])].filter(Boolean))];
      $('#cwdList', root).innerHTML = cwds.map((c) => `<option value="${esc(c)}">`).join('');
      if (cwds[0]) $('#runCwd', root).value = cwds[0];
      const want = route.query.get('profile');
      if (want) sel.value = want;
      updateSandboxes();

      const src = resumeId || fromId;
      if (src) {
        const d = await api('GET', `/api/tasks/${encodeURIComponent(src)}?events=1`);
        const tk = d.task;
        sel.value = profileKey(tk);
        updateSandboxes();
        $('#runCwd', root).value = tk.cwd;
        $('#runSandbox', root).value = tk.sandbox;
        form.model.value = tk.model || '';
        form.effort.value = tk.effort || '';
        if (tk.retries) form.retries.value = tk.retries;
        if (tk.timeoutSec) form.timeoutMin.value = Math.round(tk.timeoutSec / 60);
        if (fromId) form.prompt.value = d.prompt;
        if (d.instructions) form.instructions.value = d.instructions;
        if (tk.workspace?.mode === 'worktree') form.worktree.checked = true;
        for (const n of tk.mcpServers || []) {
          const box = $(`#runMcp input[value="${CSS.escape(n)}"]`, root);
          if (box) box.checked = true;
        }
        if (d.instructions || (tk.mcpServers || []).length) $('#runAdvanced', root).open = true;
        if (resumeId) {
          form.worktree.disabled = true;
          const b = $('#resumeBanner', root);
          b.classList.remove('hidden');
          b.innerHTML = `${esc(t('run.resume', { id: tk.id, p: profileKey(tk) }))} <a href="#/run">${esc(t('run.cancelResume'))}</a>`;
          for (const el of [sel, $('#runCwd', root), $('#runSandbox', root)]) el.disabled = true;
        }
      }
      await migrateTemplates();
      await renderTemplates();
      const wantTpl = route.query.get('template');
      const tpl = wantTpl && tpls.find((x) => x.name === wantTpl);
      if (tpl && !src) {
        applyRequest(tpl.request);
        $('#tplSelect', root).value = String(tpls.indexOf(tpl));
      }
      form.prompt.focus();
    };

    sel.addEventListener('change', updateSandboxes);
    $('#tplSelect', root).addEventListener('change', (e) => {
      const x = tpls[e.target.value];
      if (x) applyRequest(x.request, { prompt: true });
    });
    $('#tplSave', root).addEventListener('click', () => {
      if (!form.prompt.value.trim()) return form.prompt.focus();
      const cur = tpls[$('#tplSelect', root).value];
      modal({
        title: t('run.saveTpl'), body: `<form class="form" id="tplForm">
          <label>${esc(t('run.tplName'))}<input name="name" required maxlength="64" value="${esc(cur?.name || '')}"></label>
          <label class="check"><input type="checkbox" name="full" checked> ${esc(t('run.tplFull'))}</label></form>`,
        actions: [{ label: t('common.cancel'), kind: 'ghost' }, { label: t('common.save'), onClick: async (el) => {
          const f = new FormData($('#tplForm', el));
          const name = f.get('name').trim();
          if (!name) return false;
          const request = f.get('full') === 'on' && !resumeId ? currentRequest() : { prompt: form.prompt.value };
          await api('PUT', '/api/templates/' + enc(name), { request, schedule: cur?.name === name ? cur.schedule : undefined });
          await renderTemplates();
          $('#tplSelect', root).value = String(tpls.findIndex((x) => x.name === name));
          toast(t('run.tplSaved'));
        } }],
      });
    });
    $('#tplDelete', root).addEventListener('click', () => guarded(async () => {
      const x = tpls[$('#tplSelect', root).value];
      if (!x) return;
      await api('DELETE', '/api/templates/' + enc(x.name));
      await renderTemplates();
    }));
    form.prompt.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); form.requestSubmit(); }
    });
    form.addEventListener('submit', (e) => {
      e.preventDefault();
      const [tool, profile] = sel.value.split('/');
      const btn = $('#runSubmit', root);
      btn.disabled = true;
      guarded(async () => {
        const common = { model: form.model.value, effort: form.effort.disabled ? '' : form.effort.value,
          retries: Number(form.retries.value) || 0, ignoreCooldown: form.ignoreCooldown.checked,
          waitCooldown: form.waitCooldown.checked && !form.ignoreCooldown.checked,
          instructions: form.instructions.value.trim(),
          mcpServers: [...root.querySelectorAll('#runMcp input:checked')].map((i) => i.value),
          timeoutSec: (Number(form.timeoutMin.value) || 0) * 60, prompt: form.prompt.value };
        const body = resumeId
          ? { resumeTask: resumeId, ...common }
          : { tool, profile, cwd: $('#runCwd', root).value, sandbox: $('#runSandbox', root).value, worktree: form.worktree.checked, ...common };
        const tk = await api('POST', '/api/tasks', body);
        if (!resumeId) localStorage.setItem('aipLastCwd', body.cwd);
        toast((tk.notBefore ? t('run.queued') : t('run.started')) + ': ' + tk.id);
        location.hash = '#/tasks/' + tk.id;
      }).finally(() => { btn.disabled = false; });
    });
    guarded(fill);
  },
};
