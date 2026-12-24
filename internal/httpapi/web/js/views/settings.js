import { $, api, confirmDialog, emit, esc, execTools, guarded, store, token, toast } from '../core.js';
import { getLang, languages, t } from '../i18n.js';
import { pruneModal } from './tasks.js';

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
      <section class="panel"><h2>${esc(t('st.server'))}</h2>
        <label class="check"><input type="checkbox" id="stAuto"> ${esc(t('st.autostart'))}</label>
        <div class="row wrap gap">
          <button class="ghost" id="stToken">${esc(t('st.token'))}</button>
          <button class="danger" id="stStop">${esc(t('st.stop'))}</button>
        </div>
      </section>
      <section class="panel"><h2>${esc(t('st.maintenance'))}</h2><button class="ghost" id="stPrune">${esc(t('tk.prune'))}</button></section>
      <section class="panel"><h2>${esc(t('st.about'))}</h2><dl class="meta">
        <div><dt>${esc(t('st.version'))}</dt><dd>${esc(info.version)}</dd></div>
        <div><dt>${esc(t('st.dataRoot'))}</dt><dd><code>${esc(info.dataRoot)}</code></dd></div>
        <div><dt>${esc(t('st.exe'))}</dt><dd><code>${esc(info.executable)}</code></dd></div>
        <div><dt>${esc(t('st.pid'))}</dt><dd>${esc(info.pid)} · 127.0.0.1:${esc(info.port)}</dd></div>
      </dl></section>`;
    const form = $('#stForm', root);

    guarded(async () => {
      const [s, auto] = await Promise.all([api('GET', '/api/settings'), api('GET', '/api/autostart')]);
      form.defaultSandbox.value = s.defaultSandbox || '';
      form.defaultTimeoutMin.value = s.defaultTimeoutSec ? Math.round(s.defaultTimeoutSec / 60) : '';
      form.serveAddr.value = s.serveAddr || '';
      $('#stAuto', root).checked = auto.enabled;
    });

    $('#stLang', root).addEventListener('change', (e) => emit('lang', e.target.value));
    $('#stTheme', root).addEventListener('change', (e) => emit('theme', e.target.value));
    form.addEventListener('submit', (e) => {
      e.preventDefault();
      guarded(async () => {
        await api('PUT', '/api/settings', {
          defaultSandbox: form.defaultSandbox.value,
          defaultTimeoutSec: (Number(form.defaultTimeoutMin.value) || 0) * 60,
          serveAddr: form.serveAddr.value.trim(),
        });
        toast(t('common.saved'));
      });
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
  },
};
