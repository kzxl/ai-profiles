import { $, api, confirmDialog, emit, esc, execTools, guarded, modal, store, token, toast } from '../core.js';
import { getLang, languages, t } from '../i18n.js';
import { pruneModal } from './tasks.js';

const EVENTS = ['succeeded', 'failed', 'cooldown_reset', 'usage_high'];
const DEFAULT_EVENTS = ['failed', 'cooldown_reset', 'usage_high'];

export default {
  id: 'settings', icon: '⚙', key: 's',
  mount(root) {
    const info = store.info || {};
    const sandboxes = [...new Set(execTools().flatMap((x) => x.exec.sandboxes))];
    const theme = localStorage.getItem('aipTheme') || 'system';
    root.innerHTML = `
      <section class="panel"><h2>${esc(t('st.appearance'))}</h2><div class="form-grid">
        <label>${esc(t('st.language'))}<select id="stLang">${Object.entries(languages).map(([k, v]) => `<option value="${k}" ${k === getLang() ? 'selected' : ''}>${v}</option>`).join('')}</select></label>
        <label>${esc(t('st.theme'))}<select id="stTheme">${['system', 'light', 'dark'].map((x) => `<option value="${x}" ${x === theme ? 'selected' : ''}>${esc(t('st.theme.' + x))}</option>`).join('')}</select></label>
      </div></section>
      <section class="panel"><h2>${esc(t('st.defaults'))}</h2><form id="stForm" class="form-grid">
        <label>${esc(t('st.defSandbox'))}<select name="defaultSandbox"><option value="">${esc(t('st.toolDefault'))}</option>${sandboxes.map((s) => `<option>${esc(s)}</option>`).join('')}</select></label>
        <label>${esc(t('st.defTimeout'))}<input name="defaultTimeoutMin" type="number" min="0" max="1440" placeholder="60"></label>
        <label>${esc(t('st.addr'))}<input name="serveAddr" placeholder="127.0.0.1:7878"></label>
        <div class="end-cell"><button type="submit">${esc(t('common.save'))}</button></div>
      </form></section>
      <section class="panel"><h2>${esc(t('st.notify'))}</h2><form id="stNotify" class="form">
        <label class="check"><input type="checkbox" name="toast"> ${esc(t('st.toast'))}</label>
        <label>${esc(t('st.webhook'))}<input name="webhook" type="url" placeholder="https://…" autocomplete="off"></label>
        <fieldset><legend>${esc(t('st.notifyOn'))}</legend><div class="row wrap gap">${EVENTS.map((ev) => `<label class="check"><input type="checkbox" name="on" value="${ev}"> ${esc(t('st.ev.' + ev))}</label>`).join('')}</div></fieldset>
        <label>${esc(t('st.usageThreshold'))}<input name="usageThreshold" type="number" min="0" max="100" placeholder="0"><small class="muted">${esc(t('st.usageThresholdHint'))}</small></label>
        <div class="row gap end"><button type="button" class="ghost" id="stNotifyTest">${esc(t('st.notifyTest'))}</button><button type="submit">${esc(t('common.save'))}</button></div>
      </form></section>
      <section class="panel"><h2>${esc(t('st.mcp'))}</h2><form id="stMcp" class="form">
        <p class="muted small">${esc(t('st.mcpHint'))}</p>
        <textarea name="presets" rows="8" class="mono" spellcheck="false" placeholder='{"fs": {"command": "npx", "args": ["-y", "@modelcontextprotocol/server-filesystem", "E:\\\\repo"]}}'></textarea>
        <div class="row end"><button type="submit">${esc(t('common.save'))}</button></div>
      </form></section>
      <section class="panel"><h2>${esc(t('st.server'))}</h2>
        <label class="check"><input type="checkbox" id="stAuto"> ${esc(t('st.autostart'))}</label>
        <div class="row wrap gap">
          <button class="ghost" id="stToken">${esc(t('st.token'))}</button>
          <button class="danger" id="stStop">${esc(t('st.stop'))}</button>
        </div>
      </section>
      <section class="panel"><h2>${esc(t('st.maintenance'))}</h2><form id="stKeep" class="row wrap gap">
        <label>${esc(t('st.retention'))}<input name="days" type="number" min="0" max="3650" placeholder="0"><small class="muted">${esc(t('st.retentionHint'))}</small></label>
        <button type="submit">${esc(t('common.save'))}</button>
        <button type="button" class="ghost" id="stPrune">${esc(t('tk.prune'))}</button></form></section>
      <section class="panel"><h2>${esc(t('st.backup'))}</h2>
        <p class="muted small">${esc(t('st.backupHint'))}</p>
        <div class="row wrap gap"><button class="ghost" id="stExport">${esc(t('st.export'))}</button></div>
        <form id="stRestore" class="form">
          <label>${esc(t('st.restoreFile'))}<input type="file" name="file" accept=".json,application/json" required></label>
          <label class="check"><input type="checkbox" name="create"> ${esc(t('st.restoreCreate'))}</label>
          <label class="check"><input type="checkbox" name="settings"> ${esc(t('st.restoreSettings'))}</label>
          <div class="row end"><button type="submit">${esc(t('st.restore'))}</button></div>
        </form></section>
      <section class="panel"><h2>${esc(t('st.about'))}</h2><dl class="meta">
        <div><dt>${esc(t('st.version'))}</dt><dd>${esc(info.version)}</dd></div>
        <div><dt>${esc(t('st.dataRoot'))}</dt><dd><code>${esc(info.dataRoot)}</code></dd></div>
        <div><dt>${esc(t('st.exe'))}</dt><dd><code>${esc(info.executable)}</code></dd></div>
        <div><dt>${esc(t('st.pid'))}</dt><dd>${esc(info.pid)} · 127.0.0.1:${esc(info.port)}</dd></div>
      </dl></section>`;
    const form = $('#stForm', root);
    const nf = $('#stNotify', root);
    const mf = $('#stMcp', root);
    let cur = {};
    const fillNotify = () => {
      const n = cur.notify || {};
      nf.toast.checked = !!n.toast;
      nf.webhook.value = n.webhook || '';
      nf.usageThreshold.value = n.usageThreshold || '';
      const on = new Set(n.on?.length ? n.on : DEFAULT_EVENTS);
      nf.querySelectorAll('input[name=on]').forEach((i) => { i.checked = on.has(i.value); });
    };
    // PUT /api/settings replaces everything, so always send the merged object.
    const save = async (patch) => {
      const next = { ...cur, ...patch };
      await api('PUT', '/api/settings', next);
      cur = next;
      toast(t('common.saved'));
    };

    guarded(async () => {
      const [s, auto] = await Promise.all([api('GET', '/api/settings'), api('GET', '/api/autostart')]);
      cur = s;
      form.defaultSandbox.value = s.defaultSandbox || '';
      form.defaultTimeoutMin.value = s.defaultTimeoutSec ? Math.round(s.defaultTimeoutSec / 60) : '';
      form.serveAddr.value = s.serveAddr || '';
      fillNotify();
      kf.days.value = s.taskRetentionDays || '';
      mf.presets.value = s.mcpPresets && Object.keys(s.mcpPresets).length ? JSON.stringify(s.mcpPresets, null, 2) : '';
      $('#stAuto', root).checked = auto.enabled;
    });
    const notifyValue = () => ({
      toast: nf.toast.checked,
      webhook: nf.webhook.value.trim(),
      on: [...nf.querySelectorAll('input[name=on]:checked')].map((i) => i.value),
      usageThreshold: Number(nf.usageThreshold.value) || 0,
    });
    const kf = $('#stKeep', root);
    kf.addEventListener('submit', (e) => {
      e.preventDefault();
      guarded(() => save({ taskRetentionDays: Number(kf.days.value) || 0 }));
    });
    nf.addEventListener('submit', (e) => {
      e.preventDefault();
      guarded(async () => { await save({ notify: notifyValue() }); fillNotify(); });
    });
    $('#stNotifyTest', root).addEventListener('click', () => guarded(async () => {
      await save({ notify: notifyValue() });
      await api('POST', '/api/notify/test');
      toast(t('st.notifySent'));
    }));
    mf.addEventListener('submit', (e) => {
      e.preventDefault();
      guarded(async () => {
        const txt = mf.presets.value.trim();
        let presets = {};
        if (txt) {
          try { presets = JSON.parse(txt); } catch (err) { throw new Error(t('st.mcpInvalid', { e: err.message })); }
          if (presets.mcpServers && typeof presets.mcpServers === 'object') presets = presets.mcpServers;
        }
        await save({ mcpPresets: presets });
        mf.presets.value = Object.keys(cur.mcpPresets || {}).length ? JSON.stringify(cur.mcpPresets, null, 2) : '';
      });
    });

    $('#stLang', root).addEventListener('change', (e) => emit('lang', e.target.value));
    $('#stTheme', root).addEventListener('change', (e) => emit('theme', e.target.value));
    form.addEventListener('submit', (e) => {
      e.preventDefault();
      guarded(() => save({
        defaultSandbox: form.defaultSandbox.value,
        defaultTimeoutSec: (Number(form.defaultTimeoutMin.value) || 0) * 60,
        serveAddr: form.serveAddr.value.trim(),
      }));
    });
    $('#stAuto', root).addEventListener('change', async (e) => {
      const ok = await guarded(async () => {
        const r = await api('PUT', '/api/autostart', { enabled: e.target.checked });
        e.target.checked = r.enabled;
        toast(t('common.saved'));
        return true;
      });
      if (!ok) e.target.checked = !e.target.checked;
    });
    $('#stToken', root).addEventListener('click', () => guarded(async () => {
      if (!(await confirmDialog(t('st.token'), esc(t('st.tokenConfirm')), { danger: true }))) return;
      const r = await api('POST', '/api/token/regenerate');
      token.set(r.token);
      toast(t('st.tokenDone'));
      emit('reconnect');
    }));
    $('#stStop', root).addEventListener('click', () => guarded(async () => {
      if (!(await confirmDialog(t('st.stop'), esc(t('st.stopConfirm')), { danger: true, okLabel: t('st.stop') }))) return;
      await api('POST', '/api/server/stop');
      document.body.innerHTML = `<div class="stopped"><h1>aip</h1><p>${esc(t('st.stopped'))}</p></div>`;
    }));
    $('#stPrune', root).addEventListener('click', () => pruneModal());
    $('#stExport', root).addEventListener('click', () => guarded(async () => {
      const b = await api('GET', '/api/backup');
      const a = document.createElement('a');
      a.href = URL.createObjectURL(new Blob([JSON.stringify(b, null, 2)], { type: 'application/json' }));
      a.download = `aip-backup-${new Date().toISOString().slice(0, 10)}.json`;
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 1000);
      toast(t('st.exported', { n: b.profiles.length }) + (b.redacted?.length ? ' · ' + t('st.redacted', { list: b.redacted.join(', ') }) : ''));
    }));
    const rf = $('#stRestore', root);
    rf.addEventListener('submit', (e) => {
      e.preventDefault();
      guarded(async () => {
        let backup;
        try { backup = JSON.parse(await rf.file.files[0].text()); } catch (err) { throw new Error(t('st.restoreInvalid', { e: err.message })); }
        const r = await api('POST', '/api/backup/restore', { backup, create: rf.create.checked, settings: rf.settings.checked });
        const line = (key, list) => list.length ? `<p><b>${esc(t(key))}</b>: ${esc(list.join(', '))}</p>` : '';
        modal({
          title: t('st.restoreDone'),
          body: line('st.rs.updated', r.updated) + line('st.rs.created', r.created) + line('st.rs.skipped', r.skipped)
            + (r.settings ? `<p>${esc(t('st.rs.settings'))}</p>` : '')
            + r.errors.map((x) => `<p class="callout fail small">${esc(x)}</p>`).join(''),
          actions: [{ label: t('common.close') }],
        });
      });
    });
  },
};
