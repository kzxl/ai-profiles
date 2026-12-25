// App shell: view registry, hash router, live updates, theme, language, shortcuts.
import { $, $$, api, emit, esc, guarded, modal, on, store, stream, token } from './core.js';
import { getLang, languages, setLang, t } from './i18n.js';
import overview from './views/overview.js';
import profiles from './views/profiles.js';
import run from './views/run.js';
import tasks from './views/tasks.js';
import templatesView from './views/templates.js';
import compare from './views/compare.js';
import stats from './views/stats.js';
import doctor from './views/doctor.js';
import connect from './views/connect.js';
import settings from './views/settings.js';

// A view: { id, icon, key (shortcut), mount(root, route) -> cleanup? }.
const views = [overview, profiles, run, tasks, compare, templatesView, stats, doctor, connect, settings];
const byId = Object.fromEntries(views.map((v) => [v.id, v]));

let cleanup = null;

function parseRoute() {
  const [path, qs] = location.hash.replace(/^#\/?/, '').split('?');
  const [id, ...params] = path.split('/').map(decodeURIComponent);
  return { id: byId[id] ? id : 'overview', params, query: new URLSearchParams(qs || '') };
}

function renderChrome() {
  $$('[data-i18n]').forEach((el) => { el.textContent = t(el.dataset.i18n); });
  $('#nav').innerHTML = views.map((v) => `<a href="#/${v.id}" data-view="${v.id}"><span class="ico" aria-hidden="true">${v.icon}</span><span>${esc(t('nav.' + v.id))}</span></a>`).join('');
  $('#langSelect').innerHTML = Object.entries(languages).map(([k, v]) => `<option value="${k}" ${k === getLang() ? 'selected' : ''}>${v}</option>`).join('');
  applyTheme();
}

function route() {
  const r = parseRoute();
  const v = byId[r.id];
  $$('#nav a').forEach((a) => {
    const active = a.dataset.view === r.id;
    a.classList.toggle('active', active);
    if (active) a.setAttribute('aria-current', 'page'); else a.removeAttribute('aria-current');
  });
  $('#title').textContent = t('nav.' + r.id);
  document.title = t('nav.' + r.id) + ' · aip';
  $('#side').classList.remove('open');
  if (cleanup && route.current === r.id && v.update) { v.update(r); return; }
  if (typeof cleanup === 'function') cleanup();
  route.current = r.id;
  const root = $('#view');
  root.innerHTML = '';
  root.className = 'view-' + r.id;
  cleanup = v.mount(root, r) || (() => {});
}

// ---- theme
const THEME_KEY = 'aipTheme';
const themeIcons = { system: '◐', light: '☀', dark: '☾' };
function applyTheme() {
  const pref = localStorage.getItem(THEME_KEY) || 'system';
  const dark = pref === 'dark' || (pref === 'system' && matchMedia('(prefers-color-scheme: dark)').matches);
  document.documentElement.dataset.theme = dark ? 'dark' : 'light';
  const btn = $('#themeBtn');
  btn.textContent = themeIcons[pref];
  btn.title = t('st.theme') + ': ' + t('st.theme.' + pref);
}
function setTheme(pref) { localStorage.setItem(THEME_KEY, pref); applyTheme(); }
on('theme', setTheme);
matchMedia('(prefers-color-scheme: dark)').addEventListener('change', applyTheme);
$('#themeBtn').addEventListener('click', () => {
  const order = ['system', 'light', 'dark'];
  setTheme(order[(order.indexOf(localStorage.getItem(THEME_KEY) || 'system') + 1) % 3]);
});

function changeLanguage(l) {
  setLang(l);
  renderChrome();
  cleanup?.();
  cleanup = null;
  route();
  setLive(liveState);
}
$('#langSelect').addEventListener('change', (e) => changeLanguage(e.target.value));
on('lang', changeLanguage);

// ---- live updates (SSE over fetch, reconnect with backoff)
let liveState = false, stopLive = null, retry = 0;
function setLive(ok) {
  liveState = ok;
  const el = $('#live');
  el.classList.toggle('off', !ok);
  $('.txt', el).textContent = t(ok ? 'live.on' : 'live.off');
}
function connectLive() {
  stopLive?.();
  stopLive = stream('/api/stream', { change: (keys) => emit('change', keys) }, {
    onOpen: () => {
      retry = 0;
      setLive(true);
      api('GET', '/api/info').then((info) => { store.info = info; $('#version').textContent = 'v' + info.version; }).catch(() => {});
      emit('change', { tasks: true, profiles: true, clients: true, logins: true });
    },
    onClose: () => {
      setLive(false);
      setTimeout(connectLive, Math.min(15000, 1000 * 2 ** retry++));
    },
  });
}
on('reconnect', connectLive);

// ---- auth
on('unauthorized', () => $('#auth').classList.remove('hidden'));
$('#tokenSave').addEventListener('click', () => {
  token.set($('#tokenInput').value.trim());
  $('#auth').classList.add('hidden');
  start();
});

// ---- shortcuts
function showHelp() {
  const row = (k, d) => `<tr><td><kbd>${k}</kbd></td><td>${esc(d)}</td></tr>`;
  modal({ title: t('kb.title'), body: `<table class="plain">${[
    row('g o · g p · g r · g t · g k · g m · g x · g d · g c · g s', t('kb.nav')), row('/', t('kb.search')),
    row('Ctrl + Enter', t('kb.run')), row('?', t('kb.help')), row('Esc', t('common.close')),
  ].join('')}</table>` });
}
$('#helpBtn').addEventListener('click', showHelp);
let gPressed = 0;
document.addEventListener('keydown', (e) => {
  const typing = e.target.closest('input, textarea, select, [contenteditable]');
  if (typing || e.ctrlKey || e.metaKey || e.altKey || document.querySelector('.modal-back')) return;
  if (e.key === '?') { e.preventDefault(); showHelp(); return; }
  if (e.key === '/') {
    e.preventDefault();
    if (parseRoute().id !== 'tasks') location.hash = '#/tasks';
    setTimeout(() => $('#taskSearch')?.focus(), 50);
    return;
  }
  if (e.key === 'g') { gPressed = Date.now(); return; }
  if (Date.now() - gPressed < 1200) {
    const v = views.find((x) => x.key === e.key);
    if (v) { location.hash = '#/' + v.id; gPressed = 0; }
  }
});
$('#menuBtn').addEventListener('click', () => $('#side').classList.toggle('open'));

async function start() {
  await guarded(async () => {
    [store.info, store.tools] = await Promise.all([api('GET', '/api/info'), api('GET', '/api/tools')]);
    $('#version').textContent = 'v' + store.info.version;
    $('#tokenPath').textContent = store.info.dataRoot + '\\token';
    connectLive();
    route();
  });
}

window.addEventListener('hashchange', route);
renderChrome();
setLive(false);
start();
