import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import crypto from 'node:crypto';
import {spawn} from 'node:child_process';
// Linux runner images use the fixed mounts; a Windows VM receives its directories by environment.
const win = process.platform === 'win32';
const dir = {
  input: process.env.PRAXIS_INPUT || '/input',
  out: process.env.PRAXIS_OUT || '/out',
  auth: process.env.PRAXIS_AUTH || '/auth',
  work: process.env.PRAXIS_WORKSPACE || '/workspace',
};
const req = JSON.parse(fs.readFileSync(path.join(dir.input, 'request.json'), 'utf8'));
const schema = fs.readFileSync(path.join(dir.input, 'schema.json'), 'utf8');
const prompt = fs.readFileSync(path.join(dir.input, 'prompt.txt'), 'utf8');
const report = path.join(dir.out, 'report.json');
const env = {...process.env, CI: '1', DISABLE_AUTOUPDATER: '1'};
if (!win) env.HOME = '/home/agent';
delete env.ANTHROPIC_API_KEY;
delete env.CLAUDE_CODE_OAUTH_TOKEN;
delete env.OPENAI_API_KEY;
delete env.CODEX_API_KEY;
if (req.auth_mode !== 'codex_auth_json') {
  const {value} = JSON.parse(fs.readFileSync(path.join(dir.auth, 'credential.json'), 'utf8'));
  env[req.auth_mode === 'claude_oauth' ? 'CLAUDE_CODE_OAUTH_TOKEN' : req.harness === 'claude' ? 'ANTHROPIC_API_KEY' : 'CODEX_API_KEY'] = value;
}
// The session of the agent. PRAXIS_SESSION is a folder that outlives this process: the harness
// keeps its conversation there, so the controller can reopen it with a message (a report it
// could not accept) instead of losing the whole stage, and a role of the demand can go on with the
// same conversation in its next stage (decision 89). request.session_mode says what to do with it:
//   new      empty the folder and start a conversation (also the default without the field);
//   continue the next stage of the role: resume the conversation with the prompt of return and,
//            when the harness cannot resume it, try a new conversation with the whole prompt
//            (input/prompt-full.txt), keeping the old one aside until the new one works;
// and request.resume, a reopening of this same stage (decisions 84 and 85). Without the folder
// nothing is kept and nothing can be reopened, as before.
const session = process.env.PRAXIS_SESSION || '';
const resume = req.resume === '1';
const sessionFile = session ? path.join(session, 'session-id') : '';
const aside = session ? path.join(session, '.anterior') : '';
let sessionId = '';
function readSessionId() { try { return fs.readFileSync(sessionFile, 'utf8').trim(); } catch { return ''; } }
// The folder itself may be a mount: empty it, do not remove it. The conversation set aside stays.
function emptySession() {
  fs.mkdirSync(session, {recursive: true});
  for (const name of fs.readdirSync(session)) if (path.join(session, name) !== aside) fs.rmSync(path.join(session, name), {recursive: true, force: true});
}
let mode = 'new';
if (resume) {
  mode = 'repair';
  sessionId = readSessionId();
  if (!sessionId) {
    console.error('A sessão do agente desta etapa não está mais disponível para ser reaberta.');
    process.exit(3);
  }
} else if (session && req.session_mode === 'continue' && (sessionId = readSessionId())) {
  mode = 'continue';
  // A conversation set aside by an earlier attempt that never ended is not this one's.
  fs.rmSync(aside, {recursive: true, force: true});
} else if (session) {
  fs.rmSync(aside, {recursive: true, force: true});
  emptySession();
}
// What the controller records of the session of this run (praxis-session.json in the output): the
// mode it ended in, why it fell back, the short id of the conversation, the context of its first
// call and the compactions seen. Never the conversation.
const sessionInfo = {mode: mode === 'new' ? 'new' : 'resumed'};
function saveSessionInfo() {
  if (!session) return;
  try { fs.writeFileSync(path.join(dir.out, 'praxis-session.json'), JSON.stringify(sessionInfo)); } catch {}
}
// request.watch_env (deep triage, decision 114): the variables of the test environment whose value
// must never go out in a search or in an address. The controller only sees the output already
// masked, so it is looked for here, and only the name of the variable is recorded, at once: a
// harness ended by its time limit already said it. It detects, it does not prevent, and it does not
// see what a command of the shell sends. Short values are left out: they match by chance.
const watched = String(req.watch_env || '').split(',').filter(n => (process.env[n] || '').length >= 8)
  .map(n => ({name: n, value: process.env[n].toLowerCase()}));
// The reader of pages of the deep triage (deploy/leitor) gets the same names: it refuses the
// address that carries one of those values, before opening it (decision 115).
if (req.watch_env) env.PRAXIS_LEITOR_VIGIA = String(req.watch_env);
function strings(v) {
  if (typeof v === 'string') return [v];
  return v && typeof v === 'object' ? Object.values(v).flatMap(strings) : [];
}
// Each coded part apart: a stray % does not hide the rest of an address.
const decoded = s => s.replace(/(%[0-9a-f]{2})+/gi, part => { try { return decodeURIComponent(part); } catch { return part; } });
function watchWeb(input) {
  if (!watched.length) return;
  const seen = [];
  for (const s of strings(input)) {
    for (const text of [s, s.replace(/\+/g, ' ')]) seen.push(text, decoded(text));
  }
  for (const {name, value} of watched) {
    if (sessionInfo.web_env?.includes(name) || !seen.some(s => s.toLowerCase().includes(value))) continue;
    (sessionInfo.web_env ??= []).push(name);
    saveSessionInfo();
  }
}
let skillTool = '', webTools = '';
if (req.harness === 'claude') {
  // PRAXIS_CLAUDE_CONFIG_DIR exists only for the adapter tests.
  env.CLAUDE_CONFIG_DIR = process.env.PRAXIS_CLAUDE_CONFIG_DIR || (session ? path.join(session, 'claude') : win ? 'C:\\w\\claude' : '/home/agent/.claude');
  // Subagents (Agent tool) for the phases of the plan. They inherit the permission mode and the
  // allowed tools below. Foreground only: a print run would wait at most 10 idle minutes for a
  // background subagent and then drop it. No forks (a fork copies this whole conversation; a
  // phase gets only its own context), no nesting, and their tool calls and text reach stdout
  // with parent_tool_use_id (see fromClaude).
  Object.assign(env, {CLAUDE_CODE_DISABLE_BACKGROUND_TASKS: '1', CLAUDE_CODE_FORK_SUBAGENT: '0',
    CLAUDE_CODE_MAX_SUBAGENT_SPAWN_DEPTH: '1', CLAUDE_CODE_FORWARD_SUBAGENT_TEXT: '1'});
  skillTool = fs.existsSync(path.join(dir.input, 'skills-claude')) ? ',Skill' : '';
  // The web tools, only when the privacy section of the product gives them (decision 109); without
  // it the command line is the one of before. dontAsk refuses any tool not in the list.
  if (req.web_search === '1') webTools = ',WebSearch,WebFetch';
} else if (req.harness === 'codex') {
  // Codex keeps its conversations (sessions/) in CODEX_HOME, beside the credential file. With a
  // session folder the home is there and the credential only visits it: copied in for this
  // process and taken back to the auth folder when it ends (codexCredential below).
  env.CODEX_HOME = session ? path.join(session, 'codex') : path.join(dir.auth, 'codex');
} else { throw new Error('Harness não suportado'); }
// prepare makes the folders of the harness ready for one attempt.
function prepare() {
  if (req.harness === 'claude') {
    if (session) fs.mkdirSync(env.CLAUDE_CONFIG_DIR, {recursive: true});
    // Repository skills (.praxis/skills of the commit this stage follows) are also offered
    // as Claude Code personal skills, which live under CLAUDE_CONFIG_DIR/skills. The controller
    // prepared them with a header reduced to name and description: no tools or hooks of their own.
    // A conversation that goes on gets the skills of this commit, not the ones of an earlier one.
    if (skillTool) {
      fs.rmSync(path.join(env.CLAUDE_CONFIG_DIR, 'skills'), {recursive: true, force: true});
      fs.cpSync(path.join(dir.input, 'skills-claude'), path.join(env.CLAUDE_CONFIG_DIR, 'skills'), {recursive: true});
    }
  } else {
    fs.mkdirSync(env.CODEX_HOME, {recursive: true});
    if (session && fs.existsSync(codexAuth())) fs.copyFileSync(codexAuth(), path.join(env.CODEX_HOME, 'auth.json'));
  }
}
// argsFor are the arguments of the harness for an attempt that resumes the conversation in the
// folder (again) or starts one.
function argsFor(again) {
  let args;
  if (req.harness === 'claude') {
    // stream-json emits one event per line while the agent works; with -p it requires --verbose.
    // The last line is the result event, which carries structured_output.
    // Claude Code takes the id of a new conversation; the reopening names the same one.
    args = ['-p', '--output-format', 'stream-json', '--verbose', '--json-schema', schema,
      ...(again ? ['--resume', sessionId] : session ? ['--session-id', sessionId] : ['--no-session-persistence']),
      '--permission-mode', 'dontAsk',
      // On Windows the shell tool of Claude Code is PowerShell; Bash exists only through Git Bash.
      '--allowedTools', 'Read,Edit,Write,Bash,Glob,Grep' + (win ? ',PowerShell' : '') + ',Agent' + skillTool + webTools,
      // The stage is one turn that ends in the report: an agent that schedules its own return
      // delivers the report before the work it meant to come back to.
      '--disallowedTools', 'ScheduleWakeup,CronCreate',
      '--setting-sources', 'user', '--strict-mcp-config', '--mcp-config', path.join(dir.input, 'mcp.json')];
  } else {
    // The id of a new conversation comes in its first event (fromCodex); "exec resume" takes the
    // id and the message as its last arguments, and has no --sandbox: the same policy goes as
    // configuration.
    args = ['exec', ...(again ? ['resume'] : []), '--json', ...(session ? [] : ['--ephemeral']), '--ignore-user-config',
      ...(again ? ['-c', 'sandbox_mode="danger-full-access"'] : ['--sandbox', 'danger-full-access']), '-c', 'approval_policy="never"',
      '-c', 'cli_auth_credentials_store="file"',
      // Subagents (spawn_agent): on by default; explicit so a changed default does not drop them.
      // They inherit the sandbox and approval policy above.
      '-c', 'features.multi_agent=true',
      '--output-schema', path.join(dir.input, 'schema.json'), '-o', report, ...(again ? [sessionId] : []), '-'];
  }
  // Codex ends with its positional arguments (the id of a reopened conversation, then "-").
  const tail = req.harness === 'codex' ? (again ? 2 : 1) : 0;
  if (req.model) args.splice(args.length - tail, 0, '--model', req.model);
  if (req.effort && req.harness === 'codex') args.splice(args.length - tail, 0, '-c', `model_reasoning_effort="${req.effort}"`);
  return args;
}
// The environment variable, not --effort: an older Claude Code in a VM image ignores it instead of
// refusing to start, and it also reaches the subagents.
if (req.effort && req.harness === 'claude') env.CLAUDE_CODE_EFFORT_LEVEL = req.effort;
function codexAuth() { return path.join(dir.auth, 'codex', 'auth.json'); }
// The credential Codex may have renewed goes back to the auth folder, where the controller
// reads it, and does not stay in the session folder.
function codexCredential() {
  if (req.harness !== 'codex' || !session) return;
  const kept = path.join(env.CODEX_HOME, 'auth.json');
  try {
    if (!fs.existsSync(kept)) return;
    fs.mkdirSync(path.dirname(codexAuth()), {recursive: true});
    fs.copyFileSync(kept, codexAuth());
    fs.rmSync(kept, {force: true});
  } catch (e) { console.error('Credencial do Codex não pôde ser devolvida: ' + e.message); }
}
// npm installs .cmd shims on Windows, which Node refuses to spawn without a shell;
// a shell would mangle the JSON schema argument. Run the shim's target directly.
function command(name) {
  if (!win) return [name, []];
  for (const folder of (process.env.PATH || '').split(path.delimiter).filter(Boolean)) {
    const exe = path.join(folder, name + '.exe');
    if (fs.existsSync(exe)) return [exe, []];
    const shim = path.join(folder, name + '.cmd');
    if (!fs.existsSync(shim)) continue;
    const targets = [...fs.readFileSync(shim, 'utf8').matchAll(/"%dp0%\\([^"]+)"/g)].map(m => path.join(folder, m[1]));
    const target = targets.reverse().find(t => !/[\\/]node\.exe$/i.test(t));
    if (target) return /\.[cm]?js$/i.test(target) ? [process.execPath, [target]] : [target, []];
  }
  throw new Error(name + ' não está instalado nesta máquina');
}

// ---------------------------------------------------------------------------
// Normalized activity. This adapter is the only place that knows each harness's
// output format. Besides passing the raw harness output through (it ends up in
// run.log), it writes one activity line per action, identical for every harness:
//
//   @@praxis-activity {"ts":"…","kind":"command","title":"go test ./...","state":"started","ref":"…"}
//
// Fields (only ts, kind and title are always present):
//   ts      ISO 8601 UTC time of the event; the controller replaces it on receipt.
//   kind    text | command | file | tool | result | error | info
//   title   one-line summary: message, command line, file path, tool argument
//   detail  longer text (message, command output tail); at most DETAIL characters
//   state   started | done | failed            (command, tool, file)
//   op      read | edit | create | write | delete (file); verdict of the report (result)
//   name    tool name                           (tool)
//   exit    exit code, when the harness reports it (command)
//   ref     harness id of the action: a later event with the same ref updates it
//
// Subagents (optional fields; absent for the agent of the stage). A delegation is a tool
// event with name "Agent" whose ref identifies the subagent; it stays started while the
// subagent runs and ends done/failed with the subagent's report as detail.
//   subagent        ref of the delegation whose subagent did this action
//   subagent_title  name of that subagent (the task description, usually the plan phase)
//   subagents       subagents still running after this event
// Claude streams the subagent's own actions (parent_tool_use_id); Codex exec streams only
// the delegation (collab_tool_call: spawn_agent, then wait reports each one's result).
// ---------------------------------------------------------------------------
const MARK = '@@praxis-activity ';
const TITLE = 300, DETAIL = 2000;
function head(text, n) {
  text = String(text ?? '');
  return text.length > n ? text.slice(0, n) + ` … (+${text.length - n} caracteres)` : text;
}
function tailText(text, n) {
  text = String(text ?? '');
  return text.length > n ? `(… ${text.length - n} caracteres anteriores omitidos)\n` + text.slice(-n) : text;
}
const oneLine = text => String(text ?? '').replace(/\s+/g, ' ').trim();
function emit(ev) {
  const out = {ts: new Date().toISOString(), kind: ev.kind, title: head(oneLine(ev.title), TITLE)};
  if (ev.detail) out.detail = ev.detail.length > DETAIL + 100 ? head(ev.detail, DETAIL) : ev.detail;
  for (const k of ['state', 'op', 'name', 'ref', 'subagent']) if (ev[k]) out[k] = String(ev[k]);
  if (ev.subagent_title) out.subagent_title = head(oneLine(ev.subagent_title), 200);
  if (Number.isInteger(ev.exit)) out.exit = ev.exit;
  if (running.size) out.subagents = running.size;
  process.stdout.write(MARK + JSON.stringify(out) + '\n');
}
// Paths inside the snapshot are shown relative to it.
function rel(p) {
  p = String(p ?? '');
  const base = dir.work.replace(/[\\/]+$/, '');
  const same = win ? p.toLowerCase().startsWith(base.toLowerCase()) : p.startsWith(base);
  return same && /^[\\/]/.test(p.slice(base.length)) ? p.slice(base.length + 1) : p;
}
// Codex reports a command as its argument list joined in POSIX shell quoting, also on
// Windows: '…' is literal; inside "…" a backslash escapes $ ` " \ and newline; one word may
// mix both (it'"'"'s). Returns null for unbalanced quotes.
function shellWords(text) {
  const words = [];
  let word = null;
  for (let i = 0; i < text.length;) {
    const c = text[i];
    if (/\s/.test(c)) {
      if (word !== null) words.push(word);
      word = null;
      i++;
      continue;
    }
    word ??= '';
    if (c === "'") {
      const end = text.indexOf("'", i + 1);
      if (end < 0) return null;
      word += text.slice(i + 1, end);
      i = end + 1;
    } else if (c === '"') {
      for (i++; i < text.length && text[i] !== '"'; i++) {
        if (text[i] === '\\' && '$`"\\\n'.includes(text[i + 1] ?? '')) i++;
        word += text[i];
      }
      if (i >= text.length) return null;
      i++;
    } else if (c === '\\' && i + 1 < text.length) {
      word += text[i + 1];
      i += 2;
    } else {
      word += c;
      i++;
    }
  }
  if (word !== null) words.push(word);
  return words;
}
// Codex wraps commands in the platform shell; show the command the agent wrote.
function unwrap(cmd) {
  cmd = String(cmd ?? '').trim();
  const words = shellWords(cmd);
  if (!words || words.length < 3) return cmd;
  const program = words[0].split(/[\\/]/).pop().toLowerCase().replace(/\.exe$/, '');
  let i = 1;
  if (program === 'powershell' || program === 'pwsh') {
    while (/^-(NoProfile|NoLogo|NonInteractive)$/i.test(words[i] ?? '')) i++;
    if (!/^-(Command|c)$/i.test(words[i] ?? '')) return cmd;
  } else if (program === 'cmd') {
    while (/^\/[dqs]$/i.test(words[i] ?? '')) i++;
    if (!/^\/c$/i.test(words[i] ?? '')) return cmd;
  } else if (['sh', 'bash', 'zsh'].includes(program)) {
    if (!/^-l?c$/.test(words[i])) return cmd;
  } else return cmd;
  return words.slice(i + 1).join(' ') || cmd;
}
const fileTools = {Read: 'read', Edit: 'edit', MultiEdit: 'edit', NotebookEdit: 'edit', Write: 'write'};
const pending = new Map(); // Claude tool_use id -> event, to complete it with the tool_result
const running = new Set(); // refs of the delegations whose subagent is still running
const subagents = new Map(); // delegation ref (Claude) or thread id (Codex) -> {ref, title}
const firstLine = text => String(text ?? '').trim().split('\n')[0].trim();
let claudeResult = null, codexFailed = false;
function blockText(content) {
  if (typeof content === 'string') return content;
  if (Array.isArray(content)) return content.map(b => typeof b === 'string' ? b : b?.type === 'text' ? b.text : '').filter(Boolean).join('\n');
  return '';
}
function claudeTool(block) {
  const input = block.input || {};
  const name = block.name || '';
  if (name === 'StructuredOutput') return null; // the report arrives again in the result event
  // Named Task before Claude Code 2.1.63.
  if (name === 'Agent' || name === 'Task') return {kind: 'tool', name: 'Agent', title: input.description || head(firstLine(input.prompt), 120) || 'subagente', detail: String(input.prompt ?? ''), state: 'started'};
  if (name === 'Bash' || name === 'PowerShell') return {kind: 'command', title: input.command, detail: input.description, state: 'started'};
  if (fileTools[name]) return {kind: 'file', op: fileTools[name], title: rel(input.file_path || input.notebook_path), state: 'started'};
  const arg = input.pattern ? input.pattern + (input.path ? ' em ' + rel(input.path) : '')
    : input.description || input.url || input.query || input.prompt || '';
  if (name === 'TodoWrite' && Array.isArray(input.todos)) {
    const done = input.todos.filter(t => t.status === 'completed').length;
    return {kind: 'tool', name, title: `plano: ${done} de ${input.todos.length} itens concluídos`, detail: input.todos.map(t => (t.status === 'completed' ? '[x] ' : '[ ] ') + (t.content || '')).join('\n'), state: 'done'};
  }
  return {kind: 'tool', name, title: arg || head(JSON.stringify(input), 200), state: 'started'};
}
function fromClaude(e) {
  if (e.type === 'system' && e.subtype === 'init') {
    if (e.session_id && !sessionInfo.harness_id) sessionInfo.harness_id = String(e.session_id).slice(0, 8);
    return emit({kind: 'info', title: (attempt.again ? 'Sessão Claude Code reaberta' : 'Sessão Claude Code iniciada') + (e.model ? ' · ' + e.model : '')});
  }
  // The harness summarized the conversation to fit its context: counted for the ceiling of the session.
  if (e.type === 'system' && e.subtype === 'compact_boundary') { sessionInfo.compactions = (sessionInfo.compactions || 0) + 1; return emit({kind: 'info', title: 'Claude Code resumiu a conversa para caber no contexto'}); }
  if (e.type === 'system' && e.subtype === 'api_retry') return emit({kind: 'info', title: `Nova tentativa da API (${e.attempt}/${e.max_retries}): ${e.error || e.error_status || ''}`});
  // Messages of a subagent carry the id of the Agent tool_use that started it.
  const parent = e.parent_tool_use_id;
  const scope = parent ? {subagent: parent, subagent_title: subagents.get(parent)?.title || 'subagente'} : {};
  if (e.type === 'assistant') {
    // The context of the first call: a conversation that was really resumed starts with all of it.
    const u = e.message?.usage;
    if (u && !parent && sessionInfo.context_tokens === undefined) sessionInfo.context_tokens = (u.input_tokens || 0) + (u.cache_read_input_tokens || 0) + (u.cache_creation_input_tokens || 0);
    for (const block of e.message?.content || []) {
      if (block.type === 'tool_use') attempt.worked = true;
      if (block.type === 'tool_use' && (block.name === 'WebSearch' || block.name === 'WebFetch')) watchWeb(block.input);
      if (block.type === 'text' && block.text?.trim()) emit({kind: 'text', title: block.text, detail: block.text.length > 120 ? block.text : '', ...scope});
      if (block.type !== 'tool_use') continue;
      const ev = claudeTool(block);
      if (!ev) continue;
      Object.assign(ev, scope, {ref: block.id});
      if (ev.state === 'started') pending.set(block.id, ev);
      if (ev.name === 'Agent') {
        subagents.set(block.id, {ref: block.id, title: ev.title});
        running.add(block.id);
      }
      emit(ev);
    }
    return;
  }
  if (e.type === 'user') {
    // The first message of a subagent is its prompt (text), already shown on the delegation.
    for (const block of Array.isArray(e.message?.content) ? e.message.content : []) {
      if (block.type !== 'tool_result') continue;
      const ev = pending.get(block.tool_use_id);
      if (!ev) continue;
      pending.delete(block.tool_use_id);
      running.delete(block.tool_use_id);
      const output = blockText(block.content);
      // Successful reads and searches do not need a second line; commands show their output
      // and a delegation shows the subagent's report.
      if (ev.kind === 'command' || ev.name === 'Agent' || block.is_error) emit({...ev, state: block.is_error ? 'failed' : 'done', detail: tailText(output, DETAIL)});
      else emit({...ev, state: 'done', detail: ''});
    }
    return;
  }
  if (e.type === 'result') {
    // A turn that comes after the report (a wake-up the agent scheduled for itself, a command it
    // left in the background and that ended) closes with a result event of its own, without a
    // report: the report already delivered stands, and only a newer report replaces it.
    const delivered = claudeResult && !claudeResult.is_error && claudeResult.structured_output;
    const late = Boolean(delivered) && (e.is_error || !e.structured_output);
    if (!late) claudeResult = e;
    if (!e.is_error) attempt.worked = true;
    running.clear();
    // num_turns counts the turns of each result; total_cost_usd, the whole process.
    if (Number.isInteger(e.num_turns)) sessionInfo.turns = late ? (sessionInfo.turns || 0) + e.num_turns : e.num_turns;
    if (typeof e.total_cost_usd === 'number') sessionInfo.cost_usd = e.total_cost_usd;
    if (late) return emit({kind: 'info', title: 'Turno depois do parecer: vale o parecer já entregue', detail: tailText(blockText(e.result), DETAIL)});
    const r = e.structured_output;
    const stats = [e.duration_ms ? `duração ${Math.round(e.duration_ms / 1000)} s` : '', e.num_turns ? `${e.num_turns} turnos` : '', typeof e.total_cost_usd === 'number' ? `custo estimado US$ ${e.total_cost_usd.toFixed(2)}` : ''].filter(Boolean).join(' · ');
    if (!e.is_error && r) emit({kind: 'result', op: r.verdict, title: r.summary, detail: stats});
    else emit({kind: 'error', title: 'Claude encerrou sem parecer estruturado' + (e.subtype ? ' (' + e.subtype + ')' : ''), detail: [blockText(e.result), (e.errors || []).join('\n'), stats].filter(Boolean).join('\n')});
  }
}
function fromCodex(e) {
  if (e.type === 'thread.started') {
    if (session && !attempt.again && e.thread_id) fs.writeFileSync(sessionFile, String(e.thread_id));
    if (e.thread_id) sessionInfo.harness_id = String(e.thread_id).slice(0, 8);
    return emit({kind: 'info', title: attempt.again ? 'Sessão Codex reaberta' : 'Sessão Codex iniciada'});
  }
  // A turn that completes after an error event was not lost: Codex reports a dropped
  // connection it then recovers from ("Reconnecting... 2/5") as an error event too.
  if (e.type === 'turn.completed') { codexFailed = false; attempt.worked = true; return; }
  if (e.type === 'turn.failed' || e.type === 'error') {
    codexFailed = true;
    return emit({kind: 'error', title: e.error?.message || e.message || 'Codex reportou falha'});
  }
  const item = e.item;
  if (!item || !e.type?.startsWith('item.') || e.type === 'item.updated') return;
  if (item.type !== 'error') attempt.worked = true;
  const started = e.type === 'item.started';
  switch (item.type) {
    case 'agent_message': {
      if (started || !item.text?.trim()) return;
      // The final message is the report itself; the result event summarizes it.
      try { if (JSON.parse(item.text).verdict) return; } catch {}
      return emit({kind: 'text', title: item.text, detail: item.text.length > 120 ? item.text : ''});
    }
    case 'command_execution': {
      const state = started ? 'started' : item.status === 'failed' || (Number.isInteger(item.exit_code) && item.exit_code !== 0) ? 'failed' : 'done';
      return emit({kind: 'command', title: unwrap(item.command), state, exit: item.exit_code, ref: item.id, detail: started ? '' : tailText(item.aggregated_output, DETAIL)});
    }
    case 'file_change': {
      if (started) return;
      const ops = {add: 'create', delete: 'delete', update: 'edit'};
      for (const c of item.changes || []) emit({kind: 'file', op: ops[c.kind] || 'edit', title: rel(c.path), state: item.status === 'failed' ? 'failed' : 'done'});
      return;
    }
    case 'mcp_tool_call':
      return emit({kind: 'tool', name: [item.server, item.tool].filter(Boolean).join('/'), title: item.arguments ? head(JSON.stringify(item.arguments), 200) : '', state: started ? 'started' : item.status === 'failed' ? 'failed' : 'done', ref: item.id});
    case 'web_search':
      return emit({kind: 'tool', name: 'WebSearch', title: item.query, state: started ? 'started' : 'done', ref: item.id});
    case 'todo_list': {
      const items = item.items || [];
      return emit({kind: 'tool', name: 'Plano', title: `plano: ${items.filter(t => t.completed).length} de ${items.length} itens concluídos`, detail: items.map(t => (t.completed ? '[x] ' : '[ ] ') + t.text).join('\n'), state: 'done', ref: item.id});
    }
    case 'collab_tool_call':
      return codexCollab(item, started);
    case 'error':
      return emit({kind: 'error', title: item.message});
  }
}
// Codex subagents. exec --json shows the calls of the stage agent to its collaboration tools,
// not the subagents' own actions: spawn_agent starts the delegation (receiver_thread_ids names
// the new thread), and wait, send_input or close_agent report each thread's state; a final
// state ends the delegation with the subagent's last message.
function codexCollab(item, started) {
  const states = Object.entries(item.agents_states || {});
  if (item.tool === 'spawn_agent') {
    const title = head(firstLine(item.prompt), 120) || 'subagente';
    if (started) {
      running.add(item.id);
      subagents.set(item.id, {ref: item.id, title});
      return emit({kind: 'tool', name: 'Agent', title, detail: item.prompt || '', state: 'started', ref: item.id});
    }
    const threads = item.receiver_thread_ids?.length ? item.receiver_thread_ids : states.map(([thread]) => thread);
    for (const thread of threads) subagents.set(thread, {ref: item.id, title});
    // The prompt may arrive only with the completed call.
    if (item.status !== 'failed' && title !== subagents.get(item.id)?.title) {
      running.add(item.id);
      emit({kind: 'tool', name: 'Agent', title, detail: item.prompt || '', state: 'started', ref: item.id});
    }
    if (item.status === 'failed') {
      running.delete(item.id);
      emit({kind: 'tool', name: 'Agent', title, state: 'failed', ref: item.id, detail: states.map(([, s]) => s?.message).filter(Boolean).join('\n')});
    }
    return;
  }
  if (started) {
    if (item.tool !== 'send_input') return;
    for (const thread of item.receiver_thread_ids || []) {
      const s = subagents.get(thread);
      if (s) emit({kind: 'info', title: 'nova instrução: ' + firstLine(item.prompt), detail: item.prompt || '', subagent: s.ref, subagent_title: s.title});
    }
    return;
  }
  for (const [thread, state] of states) {
    const s = subagents.get(thread);
    if (!s || !running.has(s.ref) || !['completed', 'errored', 'shutdown', 'interrupted', 'not_found'].includes(state?.status)) continue;
    running.delete(s.ref);
    emit({kind: 'tool', name: 'Agent', title: s.title, state: state.status === 'completed' ? 'done' : 'failed', ref: s.ref, detail: tailText(state.message || '', DETAIL)});
  }
}
function normalize(line) {
  let e;
  try { e = JSON.parse(line); } catch { return; }
  if (!e || typeof e !== 'object') return;
  try { (req.harness === 'claude' ? fromClaude : fromCodex)(e); } catch (err) { emit({kind: 'error', title: 'Evento do harness não interpretado: ' + err.message}); }
}
// Raw output is forwarded in whole lines, so an activity line never lands inside one.
function lines(stream, onLine) {
  let rest = '';
  stream.setEncoding('utf8');
  stream.on('data', chunk => {
    rest += chunk;
    let i;
    while ((i = rest.indexOf('\n')) >= 0) { onLine(rest.slice(0, i)); rest = rest.slice(i + 1); }
  });
  return () => { if (rest) onLine(rest); rest = ''; };
}

// The check of the environment of the product (internal/runner/environment.go): a command of its
// registration that says whether the test environment can be used now. It runs here, in the
// machine of the stage and in the workspace, with the test environment loaded and without the
// credential of the agent, before the harness starts. When it fails or does not end in its
// time, no agent starts: what it printed goes to environment.json in the output folder, for
// the controller, and this process exits with 94. A reopening does not check.
if (req.environment_check && !resume) {
  const seconds = Math.max(1, Number(req.environment_check_seconds) || 120);
  const checkEnv = {...env};
  for (const k of ['ANTHROPIC_API_KEY', 'CLAUDE_CODE_OAUTH_TOKEN', 'OPENAI_API_KEY', 'CODEX_API_KEY', 'CLAUDE_CONFIG_DIR', 'CODEX_HOME']) delete checkEnv[k];
  emit({kind: 'info', title: 'Conferência do ambiente de teste do produto'});
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'praxis-ambiente-'));
  const file = path.join(tmp, win ? 'conferir.cmd' : 'conferir.sh');
  fs.writeFileSync(file, win ? '@echo off\r\n' + req.environment_check.replace(/\r?\n/g, '\r\n') + '\r\n' : req.environment_check + '\n');
  const check = spawn(win ? 'cmd.exe' : 'sh', win ? ['/d', '/c', file] : [file], {cwd: dir.work, env: checkEnv, stdio: ['ignore', 'pipe', 'pipe']});
  let output = '';
  const take = line => { process.stdout.write(line + '\n'); output = (output + line.replace(/\r$/, '') + '\n').slice(-4000); };
  const flushCheck = [lines(check.stdout, take), lines(check.stderr, take)];
  // The exit of the command, not the end of its output: a process it left behind may hold the pipe.
  const result = await new Promise(resolve => {
    let late = false;
    const over = () => resolve({exit: -1, timed_out: true});
    const timer = setTimeout(() => {
      late = true;
      if (!win) { check.kill('SIGKILL'); return over(); }
      // The whole tree of the command; the answer waits for it to end, but only for a moment.
      spawn('taskkill', ['/pid', String(check.pid), '/t', '/f'], {stdio: 'ignore'}).on('error', () => check.kill());
      setTimeout(over, 5000);
    }, seconds * 1000);
    check.on('error', e => { clearTimeout(timer); output += e.message + '\n'; late ? over() : resolve({exit: -1, timed_out: false}); });
    check.on('exit', code => { clearTimeout(timer); late ? over() : resolve({exit: code ?? -1, timed_out: false}); });
  });
  for (const flush of flushCheck) flush();
  // Windows may still hold the file of a command just ended: what stays is in the temp folder
  // of a machine of the stage, and never turns the answer of the check into another error.
  try { fs.rmSync(tmp, {recursive: true, force: true, maxRetries: 3, retryDelay: 200}); } catch {}
  if (result.exit !== 0 || result.timed_out) {
    fs.writeFileSync(path.join(dir.out, 'environment.json'), JSON.stringify({...result, seconds, output}));
    emit({kind: 'error', title: 'Ambiente de teste do produto indisponível: o agente não foi iniciado', detail: result.timed_out ? `O comando de conferência não terminou em ${seconds} s.` : `O comando de conferência terminou com código ${result.exit}.`});
    // The credential does not stay in the session folder of a harness that never started.
    codexCredential();
    process.exit(94);
  }
  emit({kind: 'info', title: 'Ambiente de teste do produto conferido'});
}
const [program, prefix] = command(req.harness);
// The state of one attempt of the harness: whether it resumes the conversation, and whether it did
// any work (a tool call, an item of Codex, a result without error). An attempt that did no work
// failed before the agent did anything: a conversation that could not be resumed, a refused
// credential, a usage limit.
let attempt = {again: false, worked: false};
// The controller ends the harness without ending the job (a kept VM whose agent ran out of
// time): the file PRAXIS_STOP appears, the harness and what it started are ended, and this
// process exits with 124. The job then delivers the output and the workspace as always, and
// the session, kept in PRAXIS_SESSION, can be reopened for the partial report.
const stopFile = process.env.PRAXIS_STOP || '';
let stopped = false, child = null;
const stopWatch = stopFile ? setInterval(() => {
  if (stopped || !child || !fs.existsSync(stopFile)) return;
  stopped = true;
  emit({kind: 'error', title: 'O tempo do agente acabou: o controlador interrompeu o ' + req.harness + '.'});
  if (win) spawn('taskkill', ['/pid', String(child.pid), '/t', '/f'], {stdio: 'ignore'}).on('error', () => child.kill());
  else child.kill('SIGKILL');
}, 1000) : null;
// run is one attempt of the harness with the text as its prompt.
function run(again, text) {
  attempt = {again, worked: false};
  // The id the controller keeps: Claude Code takes ours, Codex gives its own in its first event.
  if (sessionId) sessionInfo.harness_id = sessionId.slice(0, 8);
  return new Promise(resolve => {
    let stderrTail = '', failed = '';
    child = spawn(program, [...prefix, ...argsFor(again)], {cwd: dir.work, env, stdio: ['pipe', 'pipe', 'pipe']});
    const flushOut = lines(child.stdout, line => {
      process.stdout.write(line + '\n');
      normalize(line.replace(/\r$/, ''));
    });
    const flushErr = lines(child.stderr, line => {
      process.stderr.write(line + '\n');
      stderrTail = (stderrTail + line + '\n').slice(-1500);
    });
    child.on('error', e => { failed = e.message; console.error(e.message); emit({kind: 'error', title: 'Falha ao iniciar ' + req.harness + ': ' + e.message}); });
    // A CLI that exits before reading the prompt breaks the pipe; its exit code and stderr,
    // reported on close, explain why. Without this handler the adapter would crash instead.
    child.stdin.on('error', () => {});
    child.stdin.end(text);
    child.on('close', code => {
      flushOut();
      flushErr();
      codexCredential();
      resolve({code: failed ? 1 : code, stderrTail: stderrTail || failed});
    });
  });
}
// A conversation set aside while a new one is tried; it comes back if the new one does no work.
function setAside() {
  fs.mkdirSync(aside, {recursive: true});
  for (const name of fs.readdirSync(session)) if (path.join(session, name) !== aside) fs.renameSync(path.join(session, name), path.join(aside, name));
}
function restore() {
  emptySession();
  for (const name of fs.readdirSync(aside)) fs.renameSync(path.join(aside, name), path.join(session, name));
  fs.rmSync(aside, {recursive: true, force: true});
}
function newSession() {
  sessionId = '';
  if (req.harness === 'claude' && session) fs.writeFileSync(sessionFile, sessionId = crypto.randomUUID());
}
if (mode === 'new') newSession();
prepare();
let outcome = await run(mode !== 'new', prompt);
if (mode === 'continue' && outcome.code !== 0 && !attempt.worked && !stopped && fs.existsSync(path.join(dir.input, 'prompt-full.txt'))) {
  // The conversation of the role could not be resumed before any work. It is set aside and a new
  // one is tried with the whole prompt: if that one works, the old one is gone (the controller
  // records it as lost); if it does no work either, the cause was not the conversation (a refused
  // credential, a usage limit) and the old one comes back, with the error of the resumption.
  const original = outcome, originalId = sessionId;
  emit({kind: 'info', title: 'A conversa do papel não pôde ser retomada; o agente tenta uma conversa nova com o prompt completo'});
  setAside();
  fs.rmSync(report, {force: true});
  claudeResult = null;
  codexFailed = false;
  delete sessionInfo.context_tokens;
  delete sessionInfo.harness_id;
  newSession();
  prepare();
  outcome = await run(false, fs.readFileSync(path.join(dir.input, 'prompt-full.txt'), 'utf8'));
  if (attempt.worked) {
    fs.rmSync(aside, {recursive: true, force: true});
    Object.assign(sessionInfo, {mode: 'new', fallback: 'lost'});
  } else {
    restore();
    sessionId = originalId;
    sessionInfo.harness_id = sessionId.slice(0, 8);
    delete sessionInfo.context_tokens;
    emit({kind: 'error', title: 'A conversa nova também não começou: vale o erro da retomada da conversa do papel'});
    process.stderr.write(original.stderrTail);
    outcome = original;
  }
}
if (stopWatch) clearInterval(stopWatch);
// Whether the agent did any work in the conversation: a resumption that failed before it is not an
// entry of the conversation.
sessionInfo.worked = attempt.worked;
saveSessionInfo();
if (stopped) {
  process.exitCode = 124;
} else if (outcome.code !== 0) {
  emit({kind: 'error', title: `${req.harness} terminou com código ${outcome.code}`, detail: outcome.stderrTail.trim()});
  process.exitCode = outcome.code || 1;
} else {
  try {
    if (req.harness === 'claude') {
      const data = claudeResult;
      if (!data || data.is_error || !data.structured_output) throw new Error('Claude não retornou structured_output válido');
      fs.writeFileSync(report, JSON.stringify(data.structured_output));
    } else {
      if (codexFailed) throw new Error('Codex reportou falha');
      const r = JSON.parse(fs.readFileSync(report,'utf8'));
      running.clear();
      emit({kind: 'result', op: r.verdict, title: r.summary});
    }
  } catch(e) {
    console.error(e.message);
    // A Claude result event without a report was already reported when it arrived.
    if (req.harness !== 'claude' || !claudeResult) emit({kind: 'error', title: e.message});
    process.exitCode=1;
  }
}
