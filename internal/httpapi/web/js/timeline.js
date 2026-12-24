// Turns a tool's JSONL event stream into a readable timeline. Supported formats:
// codex (items started → updated → completed collapse into one entry), claude
// (Claude Code and Grok stream-json), opencode (run --format json) and gemini
// (-o stream-json). Unknown events are shown raw.
import { esc } from './core.js';
import { t } from './i18n.js';
import { markdown } from './markdown.js';

export class Timeline {
  constructor(format = 'codex') {
    this.format = format || 'codex';
    this.entries = [];
    this.byId = new Map();
    this.open = null; // streaming text entry (deltas append to it)
  }

  add(lines) {
    for (const line of lines) {
      let ev;
      try { ev = JSON.parse(line); } catch { this.push({ kind: 'raw', text: line }); continue; }
      if (ev.type === 'aip.retry') {
        this.push({ kind: 'note', text: t('ev.retry', { n: ev.attempt, s: ev.delaySec }) + (ev.message ? ' · ' + ev.message : '') });
        continue;
      }
      const handler = { claude, opencode, gemini }[this.format] || codex;
      if (handler.call(this, ev) === false) this.push({ kind: 'raw', text: line });
    }
  }

  push(e) { this.open = null; this.entries.push(e); return e; }

  // stream appends delta text to the current entry of the same kind, or starts one.
  stream(kind, text) {
    if (this.open?.item.type === kind) { this.open.item.text += text; return; }
    const e = this.push({ kind: 'item', item: { type: kind, text }, done: true });
    this.open = e;
  }

  // keyed adds or updates the entry with the given id.
  keyed(id, entry) {
    const prev = id && this.byId.get(id);
    if (prev) { Object.assign(prev, entry); return prev; }
    const e = this.push(entry);
    if (id) this.byId.set(id, e);
    return e;
  }

  render() {
    if (!this.entries.length) return `<p class="muted">${esc(t('tk.noEvents'))}</p>`;
    return `<ol class="timeline">${this.entries.map(renderEntry).join('')}</ol>`;
  }
}

const errText = (ev) => ev.message || ev.error?.data?.message || ev.error?.message || (typeof ev.error === 'string' ? ev.error : '') || JSON.stringify(ev);

function codex(ev) {
  const item = ev.item;
  if (item && item.id) {
    this.keyed(item.id, { kind: 'item', item, done: ev.type === 'item.completed' });
    return;
  }
  switch (ev.type) {
    case 'thread.started': this.push({ kind: 'note', text: t('ev.session') + ' · ' + (ev.thread_id || '') }); return;
    case 'turn.started': return;
    case 'turn.completed': this.push({ kind: 'usage', usage: ev.usage || {} }); return;
    case 'turn.failed': this.push({ kind: 'error', text: ev.error?.message || t('ev.failed') }); return;
    case 'error': this.push({ kind: 'error', text: errText(ev) }); return;
  }
  return false;
}

// Claude Code / Grok stream-json.
function claude(ev) {
  switch (ev.type) {
    case 'system':
      if (ev.subtype === 'init') this.push({ kind: 'note', text: t('ev.session') + ' · ' + (ev.session_id || '') + (ev.model ? ' · ' + ev.model : '') });
      return; // hooks and other system notices are noise here
    case 'thinking':
      if (ev.subtype === 'delta' && ev.text) this.stream('reasoning', ev.text);
      return;
    case 'assistant':
      for (const b of ev.message?.content || []) {
        if (b.type === 'text' && b.text) this.push({ kind: 'item', item: { type: 'agent_message', text: b.text }, done: true });
        else if (b.type === 'thinking' && b.thinking) this.push({ kind: 'item', item: { type: 'reasoning', text: b.thinking }, done: true });
        else if (b.type === 'tool_use') this.keyed(b.id, { kind: 'tool', name: b.name, input: b.input, done: false });
      }
      return;
    case 'user':
      for (const b of ev.message?.content || []) {
        if (b.type !== 'tool_result') continue;
        const out = Array.isArray(b.content) ? b.content.map((c) => c.text || '').join('\n') : String(b.content ?? '');
        this.keyed(b.tool_use_id, { kind: 'tool', done: true, output: out, failed: !!b.is_error });
      }
      return;
    case 'rate_limit_event': {
      const r = ev.rate_limit_info || {};
      if (r.status && r.status !== 'allowed') this.push({ kind: 'warn', text: t('ev.rateLimit', { s: [r.rateLimitType, r.status].filter(Boolean).join(' · ') }) });
      return;
    }
    case 'result': {
      const u = ev.usage || {};
      this.push({ kind: 'usage', usage: {
        input_tokens: (u.input_tokens ?? u.inputTokens ?? 0),
        cached_input_tokens: (u.cache_read_input_tokens ?? u.cacheReadTokens ?? 0),
        output_tokens: (u.output_tokens ?? u.outputTokens ?? 0),
      }, cost: ev.total_cost_usd });
      if (ev.is_error) this.push({ kind: 'error', text: ev.result || ev.subtype || t('ev.failed') });
      return;
    }
    case 'error': this.push({ kind: 'error', text: errText(ev) }); return;
  }
  return false;
}

function opencode(ev) {
  const p = ev.part || {};
  switch (ev.type) {
    case 'step_start': return;
    case 'text': this.keyed(p.id, { kind: 'item', item: { type: 'agent_message', text: p.text || '' }, done: true }); return;
    case 'reasoning': this.keyed(p.id, { kind: 'item', item: { type: 'reasoning', text: p.text || '' }, done: true }); return;
    case 'tool_use': {
      const s = p.state || {};
      this.keyed(p.id, { kind: 'tool', name: p.tool, input: s.input, output: s.output ?? s.error, done: s.status === 'completed' || s.status === 'error', failed: s.status === 'error' });
      return;
    }
    case 'step_finish': {
      const tk = p.tokens || {};
      this.push({ kind: 'usage', usage: { input_tokens: tk.input, cached_input_tokens: tk.cache?.read, output_tokens: tk.output }, cost: p.cost });
      return;
    }
    case 'error': this.push({ kind: 'error', text: errText(ev) }); return;
  }
  return false;
}

function gemini(ev) {
  switch (ev.type) {
    case 'init': this.push({ kind: 'note', text: t('ev.session') + ' · ' + (ev.session_id || '') + (ev.model ? ' · ' + ev.model : '') }); return;
    case 'message':
      if (ev.role !== 'assistant') return;
      if (ev.delta) this.stream('agent_message', ev.content || '');
      else this.push({ kind: 'item', item: { type: 'agent_message', text: ev.content || '' }, done: true });
      return;
    case 'tool_use': this.keyed(ev.tool_id, { kind: 'tool', name: ev.tool_name, input: ev.parameters, done: false }); return;
    case 'tool_result':
      this.keyed(ev.tool_id, { kind: 'tool', done: true, output: ev.output ?? ev.error?.message, failed: ev.status === 'error' });
      return;
    case 'result': {
      const s = ev.stats || {};
      this.push({ kind: 'usage', usage: { input_tokens: s.input_tokens, cached_input_tokens: s.cached, output_tokens: s.output_tokens } });
      if (ev.status === 'error') this.push({ kind: 'error', text: errText(ev) });
      return;
    }
    case 'error': this.push({ kind: 'error', text: errText(ev) }); return;
  }
  return false;
}

const num = (n) => (n ?? 0).toLocaleString();

function renderEntry(e) {
  switch (e.kind) {
    case 'note': return `<li class="tl note"><span class="tl-dot"></span><span class="muted">${esc(e.text)}</span></li>`;
    case 'warn': return `<li class="tl note"><span class="tl-dot"></span><span class="s-failed">${esc(e.text)}</span></li>`;
    case 'usage': return `<li class="tl note"><span class="tl-dot"></span><span class="muted">${esc(t('ev.usage', {
      in: num(e.usage.input_tokens), cached: num(e.usage.cached_input_tokens), out: num(e.usage.output_tokens) }))}${e.cost ? ' · ' + esc(t('ev.cost', { c: Number(e.cost).toFixed(4) })) : ''}</span></li>`;
    case 'error': return `<li class="tl error"><span class="tl-dot"></span><div><b>${esc(t('ev.error'))}</b><pre>${esc(e.text)}</pre></div></li>`;
    case 'raw': return `<li class="tl raw"><span class="tl-dot"></span><code class="muted">${esc(e.text)}</code></li>`;
    case 'tool': return renderTool(e);
    default: return renderItem(e.item, e.done);
  }
}

function renderTool(e) {
  const input = e.input == null ? '' : typeof e.input === 'string' ? e.input : JSON.stringify(e.input, null, 2);
  const out = e.output == null ? '' : typeof e.output === 'string' ? e.output : JSON.stringify(e.output, null, 2);
  const badge = e.done ? (e.failed ? `<span class="badge s-failed">${esc(t('ev.error'))}</span>` : '') : '';
  return `<li class="tl tool${e.done ? '' : ' pending'}"><span class="tl-dot"></span><div><b>${esc(t('ev.tool'))}</b> <code>${esc(e.name || '')}</code> ${badge}
    ${input ? `<details><summary>${esc(t('ev.input'))}</summary><pre class="code">${esc(input.slice(0, 20000))}</pre></details>` : ''}
    ${out ? `<details><summary>${esc(t('ev.output'))} (${out.split('\n').length})</summary><pre class="code">${esc(out.slice(-20000))}</pre></details>` : ''}</div></li>`;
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
