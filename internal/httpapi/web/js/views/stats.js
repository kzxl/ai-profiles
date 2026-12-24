import { api, esc, guarded, on } from '../core.js';
import { t } from '../i18n.js';

const PALETTE = ['#4f7cff', '#22a06b', '#e5a00d', '#d9480f', '#9c36b5', '#0b9db5', '#c2255c', '#5c7cfa', '#2f9e44', '#868e96'];
const METRICS = {
  tasks: { label: () => t('sx.tasks'), get: (r) => r.tasks, fmt: (v) => fmtNum(v) },
  tokens: { label: () => t('sx.in') + ' + ' + t('sx.out'), get: (r) => r.input + r.output, fmt: (v) => fmtShort(v) },
  cost: { label: () => t('sx.cost'), get: (r) => r.costUsd, fmt: (v) => '$' + v.toFixed(v < 1 ? 3 : 2) },
};

const fmtNum = (n) => Number(n || 0).toLocaleString();
function fmtShort(n) {
  if (n >= 1e9) return (n / 1e9).toFixed(1) + 'B';
  if (n >= 1e6) return (n / 1e6).toFixed(1) + 'M';
  if (n >= 1e3) return (n / 1e3).toFixed(1) + 'k';
  return String(Math.round(n));
}
function fmtDur(sec) {
  if (sec < 60) return `${Math.round(sec)}s`;
  const h = Math.floor(sec / 3600), m = Math.round((sec % 3600) / 60);
  return h ? `${h}h ${m}m` : `${m}m`;
}
const fmtCost = (v) => (v ? '$' + v.toFixed(v < 1 ? 4 : 2) : '—');
function card(label, value, sub = '', cls = '') {
  return `<div class="stat ${cls}"><div class="stat-label">${esc(label)}</div><div class="stat-value">${esc(value)}</div><div class="stat-sub muted">${esc(sub)}</div></div>`;
}

function lastDays(n) {
  const out = [];
  const d = new Date();
  for (let i = n - 1; i >= 0; i--) {
    const x = new Date(d.getFullYear(), d.getMonth(), d.getDate() - i);
    out.push(`${x.getFullYear()}-${String(x.getMonth() + 1).padStart(2, '0')}-${String(x.getDate()).padStart(2, '0')}`);
  }
  return out;
}

function chart(rows, days, profiles, metric) {
  const m = METRICS[metric];
  const byDay = new Map(days.map((d) => [d, new Map()]));
  for (const r of rows) byDay.get(r.day)?.set(r.profile, (byDay.get(r.day).get(r.profile) || 0) + m.get(r));
  const totals = days.map((d) => [...byDay.get(d).values()].reduce((a, b) => a + b, 0));
  const max = Math.max(...totals, 0) || 1;
  const W = 760, H = 220, padL = 44, padB = 22, padT = 8;
  const bw = (W - padL) / days.length;
  const y = (v) => padT + (H - padT - padB) * (1 - v / max);
  const color = (p) => PALETTE[profiles.indexOf(p) % PALETTE.length];
  const bars = days.map((d, i) => {
    let acc = 0;
    return profiles.map((p) => {
      const v = byDay.get(d).get(p) || 0;
      if (!v) return '';
      const y1 = y(acc + v), y0 = y(acc);
      acc += v;
      return `<rect x="${padL + i * bw + 1}" y="${y1}" width="${Math.max(1, bw - 2)}" height="${Math.max(0.5, y0 - y1)}" fill="${color(p)}"><title>${esc(d)} · ${esc(p)}: ${esc(m.fmt(v))}</title></rect>`;
    }).join('');
  }).join('');
  const step = Math.ceil(days.length / 10);
  const labels = days.map((d, i) => (i % step === 0 ? `<text x="${padL + i * bw + bw / 2}" y="${H - 6}" text-anchor="middle">${esc(d.slice(5))}</text>` : '')).join('');
  const grid = [0, 0.5, 1].map((f) => `<line x1="${padL}" x2="${W}" y1="${y(max * f)}" y2="${y(max * f)}" class="grid"/><text x="${padL - 6}" y="${y(max * f) + 4}" text-anchor="end">${esc(m.fmt(max * f))}</text>`).join('');
  const legend = profiles.map((p) => `<span class="legend-item"><i style="background:${color(p)}"></i>${esc(p)}</span>`).join('');
  return `<svg class="chart" viewBox="0 0 ${W} ${H}" role="img" aria-label="${esc(m.label())}">${grid}${bars}${labels}</svg><div class="legend">${legend}</div>`;
}

export default {
  id: 'stats', icon: '▥', key: 'x',
  mount(root) {
    let days = Number(localStorage.getItem('aipStatsDays')) || 30;
    let metric = localStorage.getItem('aipStatsMetric') || 'tasks';
    if (!METRICS[metric]) metric = 'tasks';
    root.innerHTML = `<div class="row wrap gap filters">
        <label class="inline">${esc(t('sx.days'))} <select id="sxDays">${[7, 30, 90].map((n) => `<option value="${n}" ${n === days ? 'selected' : ''}>${esc(t('sx.daysN', { n }))}</option>`).join('')}</select></label>
        <label class="inline">${esc(t('sx.metric'))} <select id="sxMetric">${Object.entries(METRICS).map(([k, v]) => `<option value="${k}" ${k === metric ? 'selected' : ''}>${esc(v.label())}</option>`).join('')}</select></label>
      </div>
      <div id="sxCards" class="stats"></div>
      <section class="panel"><h2>${esc(t('sx.perDay'))}</h2><div id="sxChart"></div></section>
      <section class="panel"><h2>${esc(t('sx.perProfile'))}</h2><div id="sxTable" class="table-wrap"></div><p class="muted small">${esc(t('sx.costNote'))}</p></section>`;
    const el = (id) => root.querySelector('#' + id);
    let rows = [];

    const render = () => {
      const ds = lastDays(days);
      const sum = (f) => rows.reduce((a, r) => a + f(r), 0);
      const per = new Map();
      for (const r of rows) {
        const p = per.get(r.profile) || { profile: r.profile, tasks: 0, succeeded: 0, failed: 0, limited: 0, input: 0, cached: 0, output: 0, costUsd: 0, durationSec: 0 };
        for (const k of ['tasks', 'succeeded', 'failed', 'limited', 'input', 'cached', 'output', 'costUsd', 'durationSec']) p[k] += r[k] || 0;
        per.set(r.profile, p);
      }
      const list = [...per.values()].sort((a, b) => b.tasks - a.tasks || a.profile.localeCompare(b.profile));
      const profiles = list.map((p) => p.profile);
      const cost = sum((r) => r.costUsd);
      el('sxCards').innerHTML = card(t('sx.tasks'), fmtNum(sum((r) => r.tasks)), `${t('sx.ok')} ${fmtNum(sum((r) => r.succeeded))} · ${t('sx.failed')} ${fmtNum(sum((r) => r.failed))}`) +
        card(t('sx.limited'), fmtNum(sum((r) => r.limited)), '', sum((r) => r.limited) ? 'warn' : '') +
        card(t('sx.in'), fmtShort(sum((r) => r.input)), `${fmtShort(sum((r) => r.cached))} ${t('sx.cached')}`) +
        card(t('sx.out'), fmtShort(sum((r) => r.output))) +
        card(t('sx.cost'), fmtCost(cost)) +
        card(t('sx.time'), fmtDur(sum((r) => r.durationSec)));
      if (!rows.length) {
        el('sxChart').innerHTML = `<p class="muted">${esc(t('sx.empty'))}</p>`;
        el('sxTable').innerHTML = '';
        return;
      }
      el('sxChart').innerHTML = chart(rows, ds, profiles, metric);
      el('sxTable').innerHTML = `<table class="list"><thead><tr><th>Profile</th><th>${esc(t('sx.tasks'))}</th><th>${esc(t('sx.ok'))}</th><th>${esc(t('sx.failed'))}</th><th>${esc(t('sx.limited'))}</th>
        <th>${esc(t('sx.in'))}</th><th class="hide-sm">${esc(t('sx.cached'))}</th><th>${esc(t('sx.out'))}</th><th>${esc(t('sx.cost'))}</th><th class="hide-sm">${esc(t('sx.time'))}</th></tr></thead><tbody>
        ${list.map((p) => `<tr><td class="nowrap"><b>${esc(p.profile)}</b></td><td>${fmtNum(p.tasks)}</td><td class="s-succeeded">${fmtNum(p.succeeded)}</td>
          <td class="${p.failed ? 's-failed' : ''}">${fmtNum(p.failed)}</td><td>${fmtNum(p.limited)}</td><td>${fmtShort(p.input)}</td><td class="hide-sm">${fmtShort(p.cached)}</td>
          <td>${fmtShort(p.output)}</td><td>${fmtCost(p.costUsd)}</td><td class="hide-sm">${fmtDur(p.durationSec)}</td></tr>`).join('')}
        </tbody></table>`;
    };
    const load = () => guarded(async () => {
      rows = (await api('GET', '/api/stats/history?days=' + days)) || [];
      render();
    });
    el('sxDays').addEventListener('change', (e) => { days = Number(e.target.value); localStorage.setItem('aipStatsDays', days); load(); });
    el('sxMetric').addEventListener('change', (e) => { metric = e.target.value; localStorage.setItem('aipStatsMetric', metric); render(); });
    load();
    let timer = 0;
    const off = on('change', (k) => {
      if (!k.tasks) return;
      clearTimeout(timer);
      timer = setTimeout(load, 2000);
    });
    return () => { off(); clearTimeout(timer); };
  },
};
