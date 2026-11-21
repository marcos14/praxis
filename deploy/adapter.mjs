import fs from 'node:fs';
import path from 'node:path';
import {spawn} from 'node:child_process';
// Linux runner images use the fixed mounts; a Windows VM receives its directories by environment.
const win = process.platform === 'win32';
const dir = {
  input: process.env.ORCH_INPUT || '/input',
  out: process.env.ORCH_OUT || '/out',
  auth: process.env.ORCH_AUTH || '/auth',
  work: process.env.ORCH_WORKSPACE || '/workspace',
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
let args;
if (req.harness === 'claude') {
  env.CLAUDE_CONFIG_DIR = win ? 'C:\\w\\claude' : '/home/agent/.claude';
  args = ['-p', '--output-format', 'json', '--json-schema', schema,
    '--no-session-persistence', '--permission-mode', 'dontAsk',
    // On Windows the shell tool of Claude Code is PowerShell; Bash exists only through Git Bash.
    '--allowedTools', 'Read,Edit,Write,Bash,Glob,Grep' + (win ? ',PowerShell' : ''),
    '--setting-sources', 'user', '--strict-mcp-config', '--mcp-config', path.join(dir.input, 'mcp.json')];
} else if (req.harness === 'codex') {
  env.CODEX_HOME = path.join(dir.auth, 'codex');
  fs.mkdirSync(env.CODEX_HOME, {recursive: true});
  args = ['exec', '--json', '--ephemeral', '--ignore-user-config',
    '--sandbox', 'danger-full-access', '-c', 'approval_policy="never"',
    '-c', 'cli_auth_credentials_store="file"',
    '--output-schema', path.join(dir.input, 'schema.json'), '-o', report, '-'];
} else { throw new Error('Harness não suportado'); }
if (req.model) args.splice(args.length - (req.harness === 'codex' ? 1 : 0), 0, '--model', req.model);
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
const [program, prefix] = command(req.harness);
const child = spawn(program, [...prefix, ...args], {cwd: dir.work, env, stdio: ['pipe', 'pipe', 'pipe']});
let output = '';
child.stdout.on('data', b => {process.stdout.write(b); if(output.length < 8*1024*1024) output += b.toString();});
child.stderr.on('data', b => process.stderr.write(b));
child.on('error', e => {console.error(e.message);process.exitCode=1;});
child.stdin.end(prompt);
child.on('close', code => {
  if (code !== 0) {process.exitCode=code || 1;return;}
  try {
    if (req.harness === 'claude') {
      const data = JSON.parse(output);
      if (data.is_error || !data.structured_output) throw new Error('Claude não retornou structured_output válido');
      fs.writeFileSync(report, JSON.stringify(data.structured_output));
    } else {
      const events=output.split('\n').filter(Boolean).map(line=>{try{return JSON.parse(line)}catch{return {}}});
      if(events.some(e=>e.type==='turn.failed'||e.type==='error')) throw new Error('Codex reportou falha');
      JSON.parse(fs.readFileSync(report,'utf8'));
    }
  } catch(e) {console.error(e.message);process.exitCode=1;}
});
