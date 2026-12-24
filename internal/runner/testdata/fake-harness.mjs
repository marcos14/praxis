// Replays a recorded harness output for the adapter tests. It never calls a model.
// PRAXIS_FAKE_FIXTURE: recorded stdout ({{WORK}} becomes the workspace path)
// PRAXIS_FAKE_REPORT:  report written to the path after -o (Codex)
// PRAXIS_FAKE_ARGS:    file that receives the arguments, for inspection
// PRAXIS_FAKE_EXIT:    exit code
// PRAXIS_FAKE_ENV:     file that receives the subagent and effort settings (CLAUDE_CODE_*) in the environment
// PRAXIS_FAKE_AUTH:    credential Codex "renews": the one found in CODEX_HOME is copied beside
//                      the adapter (seen-auth.json) and replaced by this one
// PRAXIS_FAKE_HANG:    file written when the harness started; it then never ends by itself
// PRAXIS_FAKE_CALLS:   file that receives one line per call: the arguments and the prompt
// PRAXIS_FAKE_RESUME_EXIT: a resumption (--resume, exec resume) fails with this code before any event
// PRAXIS_FAKE_NEW_EXIT:    a new conversation fails with this code before any work (an account
//                          refused: an init event, then nothing)
// PRAXIS_FAKE_RUN:     script the "agent" runs before it answers, as a call of its shell tool would
import fs from 'node:fs';
import {spawnSync} from 'node:child_process';
const args = process.argv.slice(2);
if (process.env.PRAXIS_FAKE_ARGS) fs.writeFileSync(process.env.PRAXIS_FAKE_ARGS, JSON.stringify(args));
const resuming = args.includes('--resume') || args[1] === 'resume';
if (process.env.PRAXIS_FAKE_ENV) fs.writeFileSync(process.env.PRAXIS_FAKE_ENV, JSON.stringify(Object.fromEntries(Object.entries(process.env).filter(([k]) => /^CLAUDE_CODE_.*(SUBAGENT|BACKGROUND_TASKS|EFFORT)|^PRAXIS_LEITOR_VIGIA$/.test(k)).sort())));
if (process.env.PRAXIS_FAKE_AUTH) {
  const file = process.env.CODEX_HOME + '/auth.json';
  fs.copyFileSync(file, new URL('../seen-auth.json', import.meta.url));
  fs.writeFileSync(file, process.env.PRAXIS_FAKE_AUTH);
}
let prompt = '';
for await (const chunk of process.stdin) prompt += chunk;
if (!prompt) throw new Error('prompt not received on stdin');
if (process.env.PRAXIS_FAKE_CALLS) fs.appendFileSync(process.env.PRAXIS_FAKE_CALLS, JSON.stringify({args, prompt}) + '\n');
if (process.env.PRAXIS_FAKE_RUN && !resuming) {
  process.platform === 'win32' ? spawnSync('cmd', ['/d', '/c', process.env.PRAXIS_FAKE_RUN], {stdio: 'ignore'}) : spawnSync('sh', [process.env.PRAXIS_FAKE_RUN], {stdio: 'ignore'});
}
if (resuming && process.env.PRAXIS_FAKE_RESUME_EXIT) {
  process.stderr.write('No conversation found to resume\n');
  process.exit(Number(process.env.PRAXIS_FAKE_RESUME_EXIT));
}
if (!resuming && process.env.PRAXIS_FAKE_NEW_EXIT) {
  process.stdout.write('{"type":"system","subtype":"init","session_id":"00000000-0000-4000-8000-00000000000a"}\n');
  process.stderr.write('account refused\n');
  process.exit(Number(process.env.PRAXIS_FAKE_NEW_EXIT));
}
// The fake conversation: a file the harness writes in its folder, so a test sees which one is kept.
const home = process.env.CLAUDE_CONFIG_DIR || process.env.CODEX_HOME;
if (process.env.PRAXIS_SESSION && home) {
  fs.mkdirSync(home, {recursive: true});
  fs.appendFileSync(home + '/fake-conversation.jsonl', JSON.stringify({resuming, prompt: prompt.slice(0, 40)}) + '\n');
}
if (process.env.PRAXIS_FAKE_HANG) {
  process.stdout.write('{"type":"system","subtype":"init"}\n');
  fs.writeFileSync(process.env.PRAXIS_FAKE_HANG, String(process.pid));
  await new Promise(() => setInterval(() => {}, 1000));
}
const work = JSON.stringify(process.env.PRAXIS_WORKSPACE).slice(1, -1);
const text = fs.readFileSync(process.env.PRAXIS_FAKE_FIXTURE, 'utf8').replaceAll('{{WORK}}', work);
const o = args.indexOf('-o');
if (o >= 0 && process.env.PRAXIS_FAKE_REPORT) fs.writeFileSync(args[o + 1], process.env.PRAXIS_FAKE_REPORT);
process.stderr.write('fake harness stderr line\n');
// Odd-sized chunks: lines reach the adapter split between reads.
for (let i = 0; i < text.length; i += 37) process.stdout.write(text.slice(i, i + 37));
process.exitCode = Number(process.env.PRAXIS_FAKE_EXIT || 0);
