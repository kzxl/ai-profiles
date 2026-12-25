import { $, api, confirmDialog, copy, esc, fmtAgo, guarded, on, store, toast } from '../core.js';
import { t } from '../i18n.js';

function snippet(id, title, text) {
  return `<div class="snippet"><div class="row between"><b>${esc(title)}</b><button class="small ghost" data-copy="${id}">${esc(t('common.copy'))}</button></div><pre id="${id}">${esc(text)}</pre></div>`;
}

export default {
  id: 'connect', icon: '⇄', key: 'c',
  mount(root) {
    const info = store.info || {};
    const exe = info.executable || 'aip.exe';
    const port = info.port || '7878';
    const root_ = info.dataRoot || '~/.ai-profiles';
    root.innerHTML = `<p class="muted">${esc(t('cn.intro'))}</p>
      <div class="cols">
        <section class="panel"><h2>${esc(t('cn.clients'))}</h2><div id="cnClients"></div></section>
        <section class="panel"><div class="row between"><h2>${esc(t('cn.test'))}</h2><button class="small" id="cnTest">${esc(t('cn.test'))}</button></div><div id="cnTestOut" class="muted small"></div></section>
      </div>
      <section class="panel"><h2>${esc(t('cn.integrations'))}</h2><div id="cnInts" class="int-grid"></div></section>
      <section class="panel"><h2>${esc(t('cn.manual'))}</h2>
        ${snippet('snMcp', 'MCP (Cursor / Claude Desktop / …)', JSON.stringify({ mcpServers: { aip: { command: exe, args: ['mcp'] } } }, null, 2))}
        ${snippet('snCodex', 'Codex (~/.codex/config.toml)', `[mcp_servers.aip]\ncommand = '${exe}'\nargs = ["mcp"]`)}
        ${snippet('snClaude', 'Claude Code', `claude mcp add --scope user aip -- "${exe}" mcp`)}
        ${snippet('snHttp', t('cn.http') + ' (PowerShell)',
          `$token = Get-Content "${root_}\\token"\n` +
          `Invoke-RestMethod -Method Post http://127.0.0.1:${port}/api/tasks -Headers @{Authorization="Bearer $token"} \`\n` +
          `  -ContentType application/json -Body '{"tool":"codex","profile":"work","cwd":"E:/repo","prompt":"Summarize this repo","wait":true}'`)}
        ${snippet('snCli', t('cn.cli'),
          `aip exec codex work --cwd E:\\repo "Summarize this repo"   # JSON result\n` +
          `aip resume <task-id> "Now write the tests"                # same session\n` +
          `aip tasks --status running\naip task <id> --events 50`)}
      </section>`;

    const loadClients = () => guarded(async () => {
      const clients = await api('GET', '/api/clients');
      $('#cnClients', root).innerHTML = clients.length
        ? `<ul class="clients">${clients.map((c) => `<li><span class="dot ok"></span><b>${esc(c.name)}</b> <span class="muted small">${esc(c.version || '')} · pid ${c.pid} · ${esc(t('cn.since', { ago: fmtAgo(c.connected) }))}</span></li>`).join('')}</ul>`
        : `<p class="muted">${esc(t('cn.noClients'))}</p>`;
    });
    const loadInts = () => guarded(async () => {
      const list = await api('GET', '/api/integrations');
      $('#cnInts', root).innerHTML = list.map((x) => `<article class="int-card">
        <div class="row between"><h3>${esc(x.name)}</h3>
          ${x.installed ? `<span class="pill ok">${esc(t('cn.connected'))}</span>` : x.available ? `<span class="pill">${esc(t('cn.detected'))}</span>` : `<span class="pill muted-pill">${esc(t('cn.notDetected'))}</span>`}</div>
        <p class="muted small">${esc(x.description)}</p>
        <p class="small"><code>${esc(x.target)}</code></p>
        ${x.detail ? `<p class="small s-WARN">${esc(x.detail)}</p>` : ''}
        ${x.outdated ? `<p class="small s-WARN">${esc(t('cn.outdated', { cmd: x.command }))}</p>` : ''}
        <button class="small ${x.installed && !x.outdated ? 'ghost' : ''}" data-install="${esc(x.id)}" data-target="${esc(x.target)}" ${x.available ? '' : 'disabled'}>${esc(x.installed ? t('cn.reinstall') : t('cn.install'))}</button>
      </article>`).join('');
    });

    root.addEventListener('click', (e) => {
      const c = e.target.closest('[data-copy]');
      if (c) return copy($('#' + c.dataset.copy, root).textContent);
      const ins = e.target.closest('[data-install]');
      if (ins) {
        guarded(async () => {
          if (!(await confirmDialog(t('cn.install'), esc(t('cn.installConfirm', { target: ins.dataset.target })), { okLabel: t('cn.install') }))) return;
          const r = await api('POST', `/api/integrations/${ins.dataset.install}/install`);
          toast(r.result);
          loadInts();
        });
      }
    });
    $('#cnTest', root).addEventListener('click', () => guarded(async () => {
      const out = $('#cnTestOut', root);
      out.innerHTML = `<span class="spinner"></span>`;
      const r = await api('POST', '/api/mcp/test');
      out.innerHTML = r.ok
        ? `<p class="s-succeeded">✓ ${esc(t('cn.testOk', { ms: r.durationMs, n: r.tools.length }))} · ${esc(r.server)} · ${esc(r.protocol)}</p><p>${r.tools.map((x) => `<code class="chip">${esc(x)}</code>`).join(' ')}</p>`
        : `<p class="s-failed">✗ ${esc(r.error)}</p>`;
    }));
    loadClients(); loadInts();
    return on('change', (k) => { if (k.clients) loadClients(); });
  },
};
