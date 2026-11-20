import fs from 'node:fs';
import {spawn} from 'node:child_process';
const req = JSON.parse(fs.readFileSync('/input/request.json', 'utf8'));
const schema = fs.readFileSync('/input/schema.json', 'utf8');
const prompt = fs.readFileSync('/input/prompt.txt', 'utf8');
const env = {...process.env, HOME: '/home/agent', CI: '1', DISABLE_AUTOUPDATER: '1'};
delete env.ANTHROPIC_API_KEY;
delete env.CLAUDE_CODE_OAUTH_TOKEN;
delete env.OPENAI_API_KEY;
delete env.CODEX_API_KEY;
if (req.auth_mode !== 'codex_auth_json') {
  const {value} = JSON.parse(fs.readFileSync('/auth/credential.json', 'utf8'));
  env[req.auth_mode === 'claude_oauth' ? 'CLAUDE_CODE_OAUTH_TOKEN' : req.harness === 'claude' ? 'ANTHROPIC_API_KEY' : 'CODEX_API_KEY'] = value;
}
let args;
if (req.harness === 'claude') {
  env.CLAUDE_CONFIG_DIR = '/home/agent/.claude';
  args = ['-p', '--output-format', 'json', '--json-schema', schema,
    '--no-session-persistence', '--permission-mode', 'dontAsk',
    '--allowedTools', 'Read,Edit,Write,Bash,Glob,Grep',
    '--setting-sources', 'user', '--strict-mcp-config', '--mcp-config', '/input/mcp.json'];
} else if (req.harness === 'codex') {
  env.CODEX_HOME = '/auth/codex';
  fs.mkdirSync(env.CODEX_HOME, {recursive: true});
  args = ['exec', '--json', '--ephemeral', '--ignore-user-config',
    '--sandbox', 'danger-full-access', '-c', 'approval_policy="never"',
    '-c', 'cli_auth_credentials_store="file"',
    '--output-schema', '/input/schema.json', '-o', '/out/report.json', '-'];
} else { throw new Error('Harness não suportado'); }
if (req.model) args.splice(args.length - (req.harness === 'codex' ? 1 : 0), 0, '--model', req.model);
const child = spawn(req.harness, args, {cwd: '/workspace', env, stdio: ['pipe', 'pipe', 'pipe']});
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
      fs.writeFileSync('/out/report.json', JSON.stringify(data.structured_output));
    } else {
      const events=output.split('\n').filter(Boolean).map(line=>{try{return JSON.parse(line)}catch{return {}}});
      if(events.some(e=>e.type==='turn.failed'||e.type==='error')) throw new Error('Codex reportou falha');
      JSON.parse(fs.readFileSync('/out/report.json','utf8'));
    }
  } catch(e) {console.error(e.message);process.exitCode=1;}
});
