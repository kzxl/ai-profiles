// Shared helpers: API client, SSE over fetch, DOM helpers, toast and modal.
import { t } from './i18n.js';

export const $ = (sel, root = document) => root.querySelector(sel);
export const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];
export const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
export const enc = encodeURIComponent;

const TOKEN_KEY = 'aipToken';
export const token = {
  get: () => localStorage.getItem(TOKEN_KEY) || '',
  set: (v) => localStorage.setItem(TOKEN_KEY, v),
};

(function takeTokenFromHash() {
  const m = location.hash.match(/token=([0-9a-f]{32,})/);
  if (m) {
    token.set(m[1]);
    history.replaceState(null, '', location.pathname + '#/overview');
  }
})();

export const bus = new EventTarget();
export const emit = (type, detail) => bus.dispatchEvent(new CustomEvent(type, { detail }));
export const on = (type, fn) => { const h = (e) => fn(e.detail); bus.addEventListener(type, h); return () => bus.removeEventListener(type, h); };

export async function api(method, path, body) {
  const res = await fetch(path, {
    method,
    headers: { Authorization: 'Bearer ' + token.get(), 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const data = await res.json().catch(() => ({}));
  if (res.status === 401) { emit('unauthorized'); throw new Error(t('err.unauthorized')); }
  if (!res.ok) throw new Error(data.error || res.statusText);
  return data;
}

// stream opens an authenticated SSE endpoint; handlers[event](data). Returns a stop function.
export function stream(path, handlers, { onOpen, onClose } = {}) {
  const ctrl = new AbortController();
  (async () => {
    try {
      const res = await fetch(path, { headers: { Authorization: 'Bearer ' + token.get() }, signal: ctrl.signal });
      if (res.status === 401) { emit('unauthorized'); throw new Error('unauthorized'); }
      if (!res.ok || !res.body) throw new Error(res.statusText);
      onOpen?.();
      const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
      let buf = '';
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        buf += value;
        let i;
        while ((i = buf.indexOf('\n\n')) >= 0) {
          const block = buf.slice(0, i);
          buf = buf.slice(i + 2);
          let event = 'message', data = '';
          for (const line of block.split('\n')) {
            if (line.startsWith('event: ')) event = line.slice(7);
            else if (line.startsWith('data: ')) data += line.slice(6);
          }
          if (data && handlers[event]) {
            try { handlers[event](JSON.parse(data)); } catch (e) { console.error(e); }
          }
        }
      }
      onClose?.(null);
    } catch (e) {
      if (!ctrl.signal.aborted) onClose?.(e);
    }
  })();
  return () => ctrl.abort();
}

export function toast(msg, kind = 'ok') {
  const box = $('#toasts');
  const el = document.createElement('div');
  el.className = 'toast ' + kind;
  el.setAttribute('role', kind === 'error' ? 'alert' : 'status');
  el.textContent = msg;
  box.append(el);
  setTimeout(() => el.remove(), kind === 'error' ? 8000 : 3500);
}

export async function guarded(fn) {
  try { return await fn(); } catch (e) { toast(e.message, 'error'); }
}

export async function copy(text) {
  try { await navigator.clipboard.writeText(text); toast(t('common.copied')); }
  catch { toast(t('common.copyFailed'), 'error'); }
}

// modal({title, body, actions:[{label, kind, onClick}], wide}) -> {el, close}
// onClick may return false to keep the modal open.
export function modal({ title, body, actions = [], wide = false, onClose }) {
  const back = document.createElement('div');
  back.className = 'modal-back';
  back.innerHTML = `<div class="modal ${wide ? 'wide' : ''}" role="dialog" aria-modal="true" aria-labelledby="modal-title">
    <div class="modal-head"><h3 id="modal-title">${esc(title)}</h3><button class="icon ghost" data-close aria-label="${esc(t('common.close'))}">✕</button></div>
    <div class="modal-body">${body}</div>
    <div class="modal-foot"></div></div>`;
  const foot = $('.modal-foot', back);
  const close = () => { back.remove(); document.removeEventListener('keydown', onKey); onClose?.(); };
  for (const a of actions) {
    const b = document.createElement('button');
    b.className = a.kind || '';
    b.textContent = a.label;
    if (a.id) b.id = a.id;
    b.addEventListener('click', async () => {
      if (!a.onClick) return close();
      b.disabled = true;
      try { if ((await a.onClick(back)) !== false) close(); }
      catch (e) { toast(e.message, 'error'); }
      finally { b.disabled = false; }
    });
    foot.append(b);
  }
  if (!actions.length) foot.remove();
  const onKey = (e) => { if (e.key === 'Escape') close(); };
  document.addEventListener('keydown', onKey);
  back.addEventListener('mousedown', (e) => { if (e.target === back) close(); });
  $('[data-close]', back).addEventListener('click', close);
  document.body.append(back);
  setTimeout(() => ($('input,select,textarea', $('.modal-body', back)) || $('.modal-foot button:last-child', back))?.focus(), 0);
  return { el: back, close };
}

export function confirmDialog(title, body, { okLabel, danger } = {}) {
  return new Promise((resolve) => {
    let ok = false;
    modal({
      title, body: `<p>${body}</p>`,
      actions: [
        { label: t('common.cancel'), kind: 'ghost' },
        { label: okLabel || t('common.ok'), kind: danger ? 'danger solid' : '', onClick: () => { ok = true; } },
      ],
      onClose: () => resolve(ok),
    });
  });
}

export function fmtTime(s) {
  if (!s) return '';
  const d = new Date(s);
  const today = new Date().toDateString() === d.toDateString();
  return today ? d.toLocaleTimeString() : d.toLocaleString();
}

export function fmtAgo(s) {
  if (!s) return '';
  const sec = Math.round((Date.now() - new Date(s)) / 1000);
  if (sec < 60) return t('time.sec', { n: Math.max(sec, 0) });
  if (sec < 3600) return t('time.min', { n: Math.round(sec / 60) });
  if (sec < 86400) return t('time.hour', { n: Math.round(sec / 3600) });
  return t('time.day', { n: Math.round(sec / 86400) });
}

export function duration(task) {
  if (!task.started) return '';
  const end = task.finished ? new Date(task.finished) : new Date();
  let s = Math.max(0, Math.round((end - new Date(task.started)) / 1000));
  if (s < 60) return s + 's';
  const m = Math.floor(s / 60); s %= 60;
  if (m < 60) return `${m}m ${s}s`;
  return `${Math.floor(m / 60)}h ${m % 60}m`;
}

export const statusBadge = (s) => `<span class="badge s-${esc(s)}">${esc(t('status.' + s))}</span>`;
export const profileKey = (p) => p.tool + '/' + (p.name ?? p.profile);
export const profilePath = (tool, name) => `/api/profiles/${enc(tool)}/${enc(name)}`;
export const isActive = (s) => s === 'running' || s === 'queued';

export function sourceLabel(src) {
  if (!src) return '';
  const [kind, client] = src.split(':');
  return client ? `${kind} · ${client}` : kind;
}

// Cached shared data, refreshed on demand by views.
export const store = { info: null, tools: [], profiles: [], stats: null };
export async function loadProfiles() {
  [store.profiles, store.stats] = await Promise.all([api('GET', '/api/profiles'), api('GET', '/api/stats')]);
  return store.profiles;
}
export const execTools = () => store.tools.filter((x) => x.exec);
export const toolInfo = (name) => store.tools.find((x) => x.name === name);
export const kindLabel = (k) => (k ? t('kind.' + k) : '');

// usageHtml renders plan usage windows (percent bars with reset time), limit reason and credits.
export function usageHtml(u) {
  if (!u) return '';
  const bars = (u.windows || []).map((w) => {
    const pct = Math.max(0, Math.min(100, Math.round(w.usedPercent || 0)));
    const cls = w.status === 'rejected' || pct >= 100 ? 'fail' : pct >= 80 ? 'warn' : 'ok';
    const reset = w.resetsAt && w.status !== 'reset' ? t('pr.resets', { t: fmtTime(w.resetsAt) }) : '';
    return `<div class="usage-row" title="${esc(reset)}"><span class="usage-name">${esc(w.name)}</span>
      <div class="bar ${cls}" role="meter" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${pct}" aria-label="${esc(w.name)}"><span style="width:${pct}%"></span></div>
      <span class="usage-num">${pct}%</span></div>`;
  }).join('');
  const extra = [
    u.limited && u.reason ? `<span class="s-failed">${esc(t('pr.limited', { r: u.reason }))}</span>` : '',
    u.credits ? `<span class="muted">${esc(t('pr.credits', { c: u.credits }))}</span>` : '',
    u.updated ? `<span class="muted">${esc(t('pr.usageAt', { ago: fmtAgo(u.updated) }))}</span>` : '',
  ].filter(Boolean).join(' · ');
  return `<div class="usage">${bars}${extra ? `<div class="small">${extra}</div>` : ''}</div>`;
}
