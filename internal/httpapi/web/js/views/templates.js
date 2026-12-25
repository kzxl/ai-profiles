import { $, api, enc, esc, fmtTime, guarded, modal, on, toast } from '../core.js';
import { t } from '../i18n.js';

const DAYS = ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun'];

export function scheduleText(s) {
  if (!s) return '—';
  const txt = s.everyMin
    ? t('tp.every', { n: s.everyMin >= 60 && s.everyMin % 60 === 0 ? s.everyMin / 60 + 'h' : s.everyMin + 'm' })
    : t('tp.at', { at: s.at }) + (s.days?.length ? ' · ' + s.days.map((d) => t('tp.day.' + d)).join(', ') : '');
  return s.enabled ? txt : txt + ' (' + t('tp.off') + ')';
}

function scheduleModal(tpl, done) {
  const s = tpl.schedule || { enabled: true, at: '09:00', days: [] };
  const m = modal({
    title: t('tp.scheduleTitle', { name: tpl.name }),
    body: `<form class="form" id="schForm">
      <p class="muted small">${esc(t('tp.scheduleHint'))}</p>
      <label class="check"><input type="checkbox" name="enabled" ${s.enabled ? 'checked' : ''}> ${esc(t('tp.enabled'))}</label>
      <div class="row gap">
        <label class="check"><input type="radio" name="mode" value="daily" ${s.everyMin ? '' : 'checked'}> ${esc(t('tp.daily'))}</label>
        <label class="check"><input type="radio" name="mode" value="every" ${s.everyMin ? 'checked' : ''}> ${esc(t('tp.interval'))}</label>
      </div>
      <div id="schDaily" class="form">
        <label>${esc(t('tp.time'))}<input type="time" name="at" value="${esc(s.at || '09:00')}"></label>
        <fieldset><legend>${esc(t('tp.days'))}</legend><div class="row wrap gap">${DAYS.map((d) =>
          `<label class="check"><input type="checkbox" name="days" value="${d}" ${(s.days || []).includes(d) ? 'checked' : ''}> ${esc(t('tp.day.' + d))}</label>`).join('')}</div>
          <small class="muted">${esc(t('tp.daysHint'))}</small></fieldset>
      </div>
      <label id="schEvery">${esc(t('tp.everyMin'))}<input type="number" name="everyMin" min="30" max="10080" value="${s.everyMin || 60}"></label>
    </form>`,
    actions: [
      { label: t('common.cancel'), kind: 'ghost' },
      ...(tpl.schedule ? [{ label: t('tp.removeSchedule'), kind: 'ghost danger', onClick: async () => {
        await api('PUT', '/api/templates/' + enc(tpl.name), { request: tpl.request });
        done();
      } }] : []),
      { label: t('common.save'), onClick: async (el) => {
        const f = $('#schForm', el);
        const every = f.mode.value === 'every';
        const schedule = { enabled: f.enabled.checked, ...(every
          ? { everyMin: Number(f.everyMin.value) || 0 }
          : { at: f.at.value, days: [...f.querySelectorAll('input[name=days]:checked')].map((i) => i.value) }) };
        await api('PUT', '/api/templates/' + enc(tpl.name), { request: tpl.request, schedule });
        toast(t('common.saved'));
        done();
      } },
    ],
  });
  const f = $('#schForm', m.el);
  const sync = () => {
    $('#schDaily', m.el).hidden = f.mode.value !== 'daily';
    $('#schEvery', m.el).hidden = f.mode.value !== 'every';
  };
  f.addEventListener('change', sync);
  sync();
}

export default {
  id: 'templates', icon: '☰', key: 'm',
  mount(root) {
    root.innerHTML = `<p class="muted small">${esc(t('tp.intro'))}</p><div id="tpList"></div>`;
    let list = [];
    const render = () => {
      const box = $('#tpList', root);
      if (!list.length) { box.innerHTML = `<p class="muted">${esc(t('tp.empty'))} <a href="#/run">${esc(t('nav.run'))} →</a></p>`; return; }
      box.innerHTML = `<table class="tasks"><thead><tr><th>${esc(t('tp.name'))}</th><th>${esc(t('tk.profile'))}</th><th class="hide-sm">${esc(t('run.cwd'))}</th>
        <th>${esc(t('tp.schedule'))}</th><th>${esc(t('tp.lastRun'))}</th><th></th></tr></thead><tbody>
        ${list.map((x, i) => {
          const r = x.request;
          const last = !x.lastRun ? '—' : esc(fmtTime(x.lastRun)) + (x.lastError
            ? ` <span class="pill fail" title="${esc(x.lastError)}">${esc(x.lastError.slice(0, 60))}</span>`
            : x.lastTask ? ` <a href="#/tasks/${enc(x.lastTask)}">${esc(t('tp.openTask'))}</a>` : '');
          return `<tr data-i="${i}">
            <td><b>${esc(x.name)}</b><div class="muted small">${esc((r.prompt || '').slice(0, 80))}</div></td>
            <td class="nowrap">${r.tool ? esc(r.tool + '/' + r.profile) : `<span class="muted">${esc(t('tp.promptOnly'))}</span>`}</td>
            <td class="hide-sm small"><code>${esc(r.cwd || '')}</code></td>
            <td class="small">${esc(scheduleText(x.schedule))}</td>
            <td class="small">${last}</td>
            <td class="nowrap">
              ${r.tool ? `<button class="small" data-act="run">${esc(t('tp.runNow'))}</button>` : ''}
              <a class="btn small ghost" href="#/run?template=${enc(x.name)}">${esc(t('tp.open'))}</a>
              ${r.tool ? `<button class="small ghost" data-act="schedule">${esc(t('tp.schedule'))}</button>` : ''}
              <button class="small danger" data-act="delete" aria-label="${esc(t('run.tplDelete'))}">🗑</button>
            </td></tr>`;
        }).join('')}</tbody></table>`;
    };
    const load = () => guarded(async () => { list = await api('GET', '/api/templates'); render(); });
    root.addEventListener('click', (e) => {
      const b = e.target.closest('[data-act]');
      if (!b) return;
      const x = list[Number(b.closest('[data-i]').dataset.i)];
      if (b.dataset.act === 'run') guarded(async () => {
        const tk = await api('POST', `/api/templates/${enc(x.name)}/run`);
        toast(t('run.started') + ': ' + tk.id);
        location.hash = '#/tasks/' + tk.id;
      });
      if (b.dataset.act === 'schedule') scheduleModal(x, load);
      if (b.dataset.act === 'delete') guarded(async () => { await api('DELETE', '/api/templates/' + enc(x.name)); load(); });
    });
    load();
    const off = on('change', (k) => { if (k.tasks) load(); });
    return off;
  },
};
