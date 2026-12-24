import { $, api, esc, guarded, statusBadge, toast } from '../core.js';
import { t } from '../i18n.js';

export default {
  id: 'doctor', icon: '✚', key: 'd',
  mount(root) {
    root.innerHTML = `<div class="toolbar"><button id="drRun" class="ghost">${esc(t('dr.run'))}</button><button id="drFixAll" class="hidden"></button></div>
      <div id="drSummary"></div>
      <div class="table-wrap"><table class="list"><thead><tr><th></th><th>${esc(t('dr.check'))}</th><th>${esc(t('dr.detail'))}</th><th></th></tr></thead><tbody id="drRows"></tbody></table></div>`;
    let checks = [];
    const load = () => guarded(async () => {
      checks = await api('GET', '/api/doctor');
      const order = { FAIL: 0, WARN: 1, INFO: 2, OK: 3 };
      checks.sort((a, b) => order[a.status] - order[b.status]);
      $('#drRows', root).innerHTML = checks.map((c, i) => `<tr>
        <td>${statusBadge(c.status)}</td><td>${esc(c.check)}</td><td class="muted">${esc(c.detail)}</td>
        <td>${c.fix ? `<button class="small" data-fix="${i}" title="${esc(c.fix.label)}">${esc(t('dr.fix'))}</button>` : ''}</td></tr>`).join('');
      const fixable = checks.filter((c) => c.fix);
      const fa = $('#drFixAll', root);
      fa.classList.toggle('hidden', fixable.length < 2);
      fa.textContent = t('dr.fixAll', { n: fixable.length });
      const bad = checks.filter((c) => c.status === 'FAIL' || c.status === 'WARN').length;
      $('#drSummary', root).innerHTML = bad ? '' : `<p class="callout ok">✓ ${esc(t('dr.allGood'))}</p>`;
    });
    const fix = async (c) => { await api('POST', '/api/doctor/fix', c.fix); };
    $('#drRun', root).addEventListener('click', load);
    $('#drFixAll', root).addEventListener('click', () => guarded(async () => {
      for (const c of checks.filter((x) => x.fix)) await fix(c);
      toast(t('dr.fixed'));
      await load();
    }));
    $('#drRows', root).addEventListener('click', (e) => {
      const b = e.target.closest('[data-fix]');
      if (b) guarded(async () => { await fix(checks[b.dataset.fix]); toast(t('dr.fixed')); await load(); });
    });
    load();
  },
};
