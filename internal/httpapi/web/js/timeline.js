// Turns a Codex-style JSONL event stream into a readable timeline. Items with
// the same id (started → updated → completed) collapse into one entry.
import { esc } from './core.js';
import { t } from './i18n.js';
import { markdown } from './markdown.js';

export class Timeline {
  constructor() { this.entries = []; this.byId = new Map(); }

  add(lines) {
    for (const line of lines) {
      let ev;
      try { ev = JSON.parse(line); } catch { this.push({ kind: 'raw', text: line }); continue; }
      const item = ev.item;
      if (item && item.id) {
        const prev = this.byId.get(item.id);
        const entry = { kind: 'item', item, done: ev.type === 'item.completed' };
        if (prev) Object.assign(prev, entry); else { this.byId.set(item.id, entry); this.push(entry); }
        continue;
      }
      switch (ev.type) {
        case 'thread.started': this.push({ kind: 'note', text: t('ev.session') + ' · ' + (ev.thread_id || '') }); break;
        case 'turn.started': break;
        case 'turn.completed': this.push({ kind: 'usage', usage: ev.usage || {} }); break;
        case 'turn.failed': this.push({ kind: 'error', text: ev.error?.message || t('ev.failed') }); break;
        case 'error': this.push({ kind: 'error', text: ev.message || JSON.stringify(ev) }); break;
        default: this.push({ kind: 'raw', text: line });
      }
    }
  }

  push(e) { this.entries.push(e); }

  render() {
    if (!this.entries.length) return `<p class="muted">${esc(t('tk.noEvents'))}</p>`;
    return `<ol class="timeline">${this.entries.map(renderEntry).join('')}</ol>`;
  }
}

const num = (n) => (n ?? 0).toLocaleString();

function renderEntry(e) {
  switch (e.kind) {
    case 'note': return `<li class="tl note"><span class="tl-dot"></span><span class="muted">${esc(e.text)}</span></li>`;
    case 'usage': return `<li class="tl note"><span class="tl-dot"></span><span class="muted">${esc(t('ev.usage', {
      in: num(e.usage.input_tokens), cached: num(e.usage.cached_input_tokens), out: num(e.usage.output_tokens) }))}</span></li>`;
    case 'error': return `<li class="tl error"><span class="tl-dot"></span><div><b>${esc(t('ev.error'))}</b><pre>${esc(e.text)}</pre></div></li>`;
    case 'raw': return `<li class="tl raw"><span class="tl-dot"></span><code class="muted">${esc(e.text)}</code></li>`;
    default: return renderItem(e.item, e.done);
  }
}

function renderItem(it, done) {
  const pending = done ? '' : ' pending';
  switch (it.type) {
    case 'agent_message':
      return `<li class="tl msg${pending}"><span class="tl-dot"></span><div><b>${esc(t('ev.message'))}</b><div class="md">${markdown(it.text)}</div></div></li>`;
    case 'reasoning':
      return `<li class="tl think${pending}"><span class="tl-dot"></span><details><summary>${esc(t('ev.reasoning'))}: ${esc(firstLine(it.text))}</summary><div class="md">${markdown(it.text)}</div></details></li>`;
    case 'command_execution': {
      const code = it.exit_code;
      const badge = code == null ? '' : `<span class="badge ${code === 0 ? 's-succeeded' : 's-failed'}">${esc(t('ev.exit', { code }))}</span>`;
      const out = it.aggregated_output || '';
      return `<li class="tl cmd${pending}"><span class="tl-dot"></span><div><b>${esc(t('ev.command'))}</b> ${badge}
        <pre class="code">$ ${esc(it.command)}</pre>
        ${out ? `<details><summary>${esc(t('ev.output'))} (${out.split('\n').length})</summary><pre class="code">${esc(out.slice(-20000))}</pre></details>` : ''}</div></li>`;
    }
    case 'file_change':
      return `<li class="tl files${pending}"><span class="tl-dot"></span><div><b>${esc(t('ev.files'))}</b><ul class="files">${(it.changes || [])
        .map((c) => `<li><span class="badge kind-${esc(c.kind)}">${esc(c.kind)}</span> <code>${esc(c.path)}</code></li>`).join('')}</ul></div></li>`;
    case 'mcp_tool_call':
      return `<li class="tl tool${pending}"><span class="tl-dot"></span><div><b>${esc(t('ev.mcp'))}</b> <code>${esc(it.server)}.${esc(it.tool)}</code> <span class="muted">${esc(it.status || '')}</span></div></li>`;
    case 'web_search':
      return `<li class="tl tool${pending}"><span class="tl-dot"></span><div><b>${esc(t('ev.search'))}</b> ${esc(it.query)}</div></li>`;
    case 'todo_list':
      return `<li class="tl todo${pending}"><span class="tl-dot"></span><div><b>${esc(t('ev.todo'))}</b><ul class="todo">${(it.items || [])
        .map((x) => `<li class="${x.completed ? 'done' : ''}">${x.completed ? '☑' : '☐'} ${esc(x.text)}</li>`).join('')}</ul></div></li>`;
    case 'error':
      return `<li class="tl error"><span class="tl-dot"></span><div><b>${esc(t('ev.error'))}</b><pre>${esc(it.message)}</pre></div></li>`;
    default:
      return `<li class="tl raw"><span class="tl-dot"></span><code class="muted">${esc(it.type)}: ${esc(JSON.stringify(it).slice(0, 400))}</code></li>`;
  }
}

function firstLine(s) {
  const l = String(s || '').replace(/[*#`]/g, '').trim().split('\n')[0];
  return l.length > 120 ? l.slice(0, 120) + '…' : l;
}
