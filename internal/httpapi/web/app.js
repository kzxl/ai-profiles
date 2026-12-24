'use strict';

const $ = (sel) => document.querySelector(sel);
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

(function takeTokenFromHash() {
  const m = location.hash.match(/token=([0-9a-f]+)/);
  if (m) {
    localStorage.setItem('aipToken', m[1]);
    history.replaceState(null, '', location.pathname);
  }
})();

const state = { tools: [], profiles: [], tasks: [], info: null, selectedTask: null };

async function api(method, path, body) {
  const res = await fetch(path, {
    method,
    headers: { 'Authorization': 'Bearer ' + (localStorage.getItem('aipToken') || ''), 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const data = await res.json().catch(() => ({}));
  if (res.status === 401) { $('#auth').classList.remove('hidden'); throw new Error('Unauthorized'); }
  if (!res.ok) throw new Error(data.error || res.statusText);
  return data;
}

function toast(msg, isError) {
  const t = $('#toast');
  t.textContent = msg;
  t.className = 'toast' + (isError ? ' error' : '');
  clearTimeout(toast.timer);
  toast.timer = setTimeout(() => t.classList.add('hidden'), isError ? 7000 : 3500);
}

async function guarded(fn) {
  try { await fn(); } catch (e) { toast(e.message, true); }
}

// ---- tabs
document.querySelectorAll('nav button').forEach((b) => b.addEventListener('click', () => showTab(b.dataset.tab)));
function showTab(name) {
  document.querySelectorAll('nav button').forEach((b) => b.classList.toggle('active', b.dataset.tab === name));
  document.querySelectorAll('.tab').forEach((s) => s.classList.toggle('hidden', s.id !== 'tab-' + name));
  if (name === 'doctor') guarded(loadDoctor);
  if (name === 'tasks') guarded(loadTasks);
}

// ---- profiles
const profileId = (p) => p.tool + '/' + p.name;

async function loadProfiles() {
  [state.profiles, state.tasks] = await Promise.all([api('GET', '/api/profiles'), api('GET', '/api/tasks?limit=200')]);
  renderProfiles();
  renderProfileSelects();
}

function runningCount(p) {
  return state.tasks.filter((t) => t.tool === p.tool && t.profile === p.name && (t.status === 'running' || t.status === 'queued')).length;
}

function renderProfiles() {
  $('#profilesBody').innerHTML = state.profiles.map((p) => {
    const acc = p.account || {};
    const login = acc.loggedIn
      ? `<span class="badge s-in">${esc(acc.account || acc.mode || 'logged in')}</span>`
      : `<span class="badge s-out">${p.exists ? 'not logged in' : 'missing home'}</span>`;
    return `<tr>
      <td>${esc(p.tool)}</td>
      <td><b>${esc(p.name)}</b>${p.isDefault ? ' <span class="muted small">(normal home)</span>' : ''}</td>
      <td>${login}</td>
      <td>${esc(acc.plan)}</td>
      <td>${p.isDefault ? p.maxParallel : `<input class="par" data-id="${esc(profileId(p))}" type="number" min="0" max="16" value="${p.maxParallel}" style="width:64px">`}</td>
      <td>${runningCount(p) || ''}</td>
      <td class="muted">${esc(p.note)}</td>
      <td><div class="actions">
        <button class="small ghost" data-act="login" data-id="${esc(profileId(p))}">Login</button>
        <button class="small ghost" data-act="terminal" data-id="${esc(profileId(p))}">Terminal</button>
        ${p.canExec ? `<button class="small ghost" data-act="run" data-id="${esc(profileId(p))}">Run task</button>` : ''}
        ${p.isDefault ? '' : `<button class="small danger" data-act="remove" data-id="${esc(profileId(p))}">Remove</button>`}
      </div></td>
    </tr>`;
  }).join('');
}

$('#profilesBody').addEventListener('click', (e) => {
  const b = e.target.closest('button[data-act]');
  if (!b) return;
  const [tool, name] = b.dataset.id.split('/');
  const path = `/api/profiles/${encodeURIComponent(tool)}/${encodeURIComponent(name)}`;
  guarded(async () => {
    switch (b.dataset.act) {
      case 'login':
        await api('POST', path + '/login', {});
        toast('Login opened in a new console window. Refresh when done.');
        break;
      case 'terminal':
        await api('POST', path + '/terminal', {});
        toast('Terminal opened for ' + b.dataset.id);
        break;
      case 'run':
        showTab('run');
        $('#runProfile').value = b.dataset.id;
        updateSandboxes();
        break;
      case 'remove': {
        const purge = confirm(`Remove ${b.dataset.id}?\n\nOK = also delete its folder (login, sessions, history).\nCancel = keep everything.`);
        if (!purge) return;
        await api('DELETE', path + '?purge=1');
        toast('Removed ' + b.dataset.id);
        await loadProfiles();
        break;
      }
    }
  });
});

$('#profilesBody').addEventListener('change', (e) => {
  if (!e.target.classList.contains('par')) return;
  const [tool, name] = e.target.dataset.id.split('/');
  guarded(async () => {
    await api('PATCH', `/api/profiles/${tool}/${name}`, { maxParallel: Number(e.target.value) || 0 });
    toast('Saved parallel limit for ' + e.target.dataset.id);
  });
});

$('#addForm').addEventListener('submit', (e) => {
  e.preventDefault();
  const f = new FormData(e.target);
  guarded(async () => {
    const res = await api('POST', '/api/profiles', {
      tool: f.get('tool'), name: f.get('name'), note: f.get('note'),
      maxParallel: Number(f.get('maxParallel')) || 0, login: f.get('login') === 'on', deviceAuth: f.get('deviceAuth') === 'on',
    });
    toast(res.loginError ? 'Created, but login failed: ' + res.loginError : 'Created ' + f.get('tool') + '/' + f.get('name'), !!res.loginError);
    e.target.reset();
    await loadProfiles();
  });
});

$('#refreshProfiles').addEventListener('click', () => guarded(loadProfiles));

function renderProfileSelects() {
  const runnable = state.profiles.filter((p) => p.canExec && p.exists);
  const current = $('#runProfile').value;
  $('#runProfile').innerHTML = runnable.map((p) => `<option value="${esc(profileId(p))}">${esc(profileId(p))}${p.account?.account ? ' - ' + esc(p.account.account) : ''}</option>`).join('');
  if (current) $('#runProfile').value = current;
  const filter = $('#taskFilter').value;
  $('#taskFilter').innerHTML = '<option value="">all</option>' + state.profiles.map((p) => `<option>${esc(profileId(p))}</option>`).join('');
  $('#taskFilter').value = filter;
  updateSandboxes();
}

// ---- run
function updateSandboxes() {
  const tool = ($('#runProfile').value || '').split('/')[0];
  const t = state.tools.find((x) => x.name === tool);
  const list = t?.exec?.sandboxes || [];
  $('#runSandbox').innerHTML = list.map((s) => `<option ${s === t.exec.defaultSandbox ? 'selected' : ''}>${esc(s)}</option>`).join('');
}
$('#runProfile').addEventListener('change', updateSandboxes);

$('#runForm').addEventListener('submit', (e) => {
  e.preventDefault();
  const f = new FormData(e.target);
  const [tool, profile] = String(f.get('profile')).split('/');
  guarded(async () => {
    const t = await api('POST', '/api/tasks', {
      tool, profile, cwd: f.get('cwd'), sandbox: f.get('sandbox'), model: f.get('model'),
      timeoutSec: Number(f.get('timeoutSec')) || 0, prompt: f.get('prompt'), wait: false,
    });
    localStorage.setItem('aipLastCwd', f.get('cwd'));
    toast('Task started: ' + t.id);
    state.selectedTask = t.id;
    showTab('tasks');
  });
});

// ---- tasks
async function loadTasks() {
  const filter = $('#taskFilter').value;
  let q = '?limit=100';
  if (filter) { const [tool, profile] = filter.split('/'); q += `&tool=${encodeURIComponent(tool)}&profile=${encodeURIComponent(profile)}`; }
  state.tasks = await api('GET', '/api/tasks' + q);
  $('#tasksBody').innerHTML = state.tasks.map((t) => `<tr class="clickable" data-id="${esc(t.id)}">
    <td class="small">${new Date(t.created).toLocaleString()}</td>
    <td>${esc(t.tool + '/' + t.profile)}</td>
    <td><span class="badge s-${esc(t.status)}">${esc(t.status)}</span></td>
    <td class="muted">${esc(t.source)}</td>
    <td>${esc(t.promptPreview)}</td>
    <td>${t.status === 'running' || t.status === 'queued' ? `<button class="small danger" data-cancel="${esc(t.id)}">Cancel</button>` : ''}</td>
  </tr>`).join('');
  if (state.selectedTask) await loadTaskDetail(state.selectedTask);
}

$('#tasksBody').addEventListener('click', (e) => {
  const c = e.target.closest('button[data-cancel]');
  if (c) {
    e.stopPropagation();
    guarded(async () => { await api('POST', `/api/tasks/${c.dataset.cancel}/cancel`, {}); toast('Cancel requested'); await loadTasks(); });
    return;
  }
  const row = e.target.closest('tr[data-id]');
  if (row) { state.selectedTask = row.dataset.id; guarded(() => loadTaskDetail(row.dataset.id)); }
});
$('#taskFilter').addEventListener('change', () => guarded(loadTasks));

function summarizeEvent(line) {
  try {
    const ev = JSON.parse(line);
    const item = ev.item || ev.msg || {};
    const text = item.text || item.message || item.command || ev.message || '';
    return `[${ev.type || item.type || 'event'}${item.type && ev.type ? ':' + item.type : ''}] ${typeof text === 'string' ? text : JSON.stringify(text)}`;
  } catch { return line; }
}

async function loadTaskDetail(id) {
  const d = await api('GET', `/api/tasks/${id}?events=80`);
  const t = d.task;
  $('#taskDetail').classList.remove('hidden');
  $('#taskDetail').innerHTML = `
    <div class="row between"><h3 style="margin:0">${esc(t.id)} <span class="badge s-${esc(t.status)}">${esc(t.status)}</span></h3>
    <span class="muted small">${esc(t.tool + '/' + t.profile)} - ${esc(t.sandbox)} - ${esc(t.cwd)}</span></div>
    ${t.error ? `<p class="s-failed">${esc(t.error)}</p>` : ''}
    <h3>Final message</h3><pre>${esc(t.lastMessage || (t.status === 'running' ? '(running...)' : '(none)'))}</pre>
    <h3>Events (last 80)</h3><pre>${esc((d.events || []).map(summarizeEvent).join('\n') || '(none)')}</pre>
    ${d.stderr ? `<h3>stderr</h3><pre>${esc(d.stderr)}</pre>` : ''}`;
}

// ---- doctor
async function loadDoctor() {
  const checks = await api('GET', '/api/doctor');
  $('#doctorBody').innerHTML = checks.map((c) => `<tr><td><span class="badge s-${esc(c.status)}">${esc(c.status)}</span></td><td>${esc(c.check)}</td><td class="muted">${esc(c.detail)}</td></tr>`).join('');
}
$('#runDoctor').addEventListener('click', () => guarded(loadDoctor));

// ---- connect
function renderConnect() {
  const exe = state.info?.executable || 'aip.exe';
  const port = state.info?.port || '7878';
  $('#mcpSnippet').textContent = JSON.stringify({ mcpServers: { aip: { command: exe, args: ['mcp'] } } }, null, 2) +
    `\n\n# Codex (~/.codex/config.toml)\n[mcp_servers.aip]\ncommand = ${JSON.stringify(exe)}\nargs = ["mcp"]`;
  $('#httpSnippet').textContent =
    `TOKEN=$(cat "${state.info?.dataRoot || '~/.ai-profiles'}/token")\n` +
    `curl -s -X POST http://127.0.0.1:${port}/api/tasks \\\n  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \\\n` +
    `  -d '{"tool":"codex","profile":"work","cwd":"E:/repo","prompt":"Summarize this repo","wait":true}'\n\n` +
    `GET  /api/profiles | /api/tasks | /api/tasks/{id}?events=50\nPOST /api/tasks/{id}/cancel`;
  $('#cliSnippet').textContent =
    `aip exec codex work --cwd E:\\repo "Summarize this repo"     # prints the task as JSON\n` +
    `echo "long prompt" | aip exec codex work --cwd . -              # prompt from stdin\naip tasks\naip task <id> --events 50`;
}

// ---- auth banner
$('#tokenSave').addEventListener('click', () => {
  localStorage.setItem('aipToken', $('#tokenInput').value.trim());
  $('#auth').classList.add('hidden');
  init();
});

async function init() {
  await guarded(async () => {
    state.info = await api('GET', '/api/info');
    $('#version').textContent = 'v' + state.info.version;
    $('#tokenPath').textContent = state.info.dataRoot + '\\token';
    state.tools = await api('GET', '/api/tools');
    $('#toolSelect').innerHTML = state.tools.map((t) => `<option>${esc(t.name)}</option>`).join('');
    const cwd = localStorage.getItem('aipLastCwd');
    if (cwd) document.querySelector('#runForm [name=cwd]').value = cwd;
    renderConnect();
    await loadProfiles();
  });
}

setInterval(() => {
  if (document.hidden || !localStorage.getItem('aipToken')) return;
  if (!$('#tab-tasks').classList.contains('hidden')) guarded(loadTasks);
  else if (!$('#tab-profiles').classList.contains('hidden')) guarded(loadProfiles);
}, 3000);

init();
