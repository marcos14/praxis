// Replays a recorded harness output for the adapter tests. It never calls a model.
// PRAXIS_FAKE_FIXTURE: recorded stdout ({{WORK}} becomes the workspace path)
// PRAXIS_FAKE_REPORT:  report written to the path after -o (Codex)
// PRAXIS_FAKE_ARGS:    file that receives the arguments, for inspection
// PRAXIS_FAKE_EXIT:    exit code
// PRAXIS_FAKE_ENV:     file that receives the subagent and effort settings (CLAUDE_CODE_*) in the environment
// PRAXIS_FAKE_AUTH:    credential Codex "renews": the one found in CODEX_HOME is copied beside
//                      the adapter (seen-auth.json) and replaced by this one
// PRAXIS_FAKE_HANG:    file written when the harness started; it then never ends by itself
import fs from 'node:fs';
const args = process.argv.slice(2);
if (process.env.PRAXIS_FAKE_ARGS) fs.writeFileSync(process.env.PRAXIS_FAKE_ARGS, JSON.stringify(args));
if (process.env.PRAXIS_FAKE_ENV) fs.writeFileSync(process.env.PRAXIS_FAKE_ENV, JSON.stringify(Object.fromEntries(Object.entries(process.env).filter(([k]) => /^CLAUDE_CODE_.*(SUBAGENT|BACKGROUND_TASKS|EFFORT)/.test(k)).sort())));
if (process.env.PRAXIS_FAKE_AUTH) {
  const file = process.env.CODEX_HOME + '/auth.json';
  fs.copyFileSync(file, new URL('../seen-auth.json', import.meta.url));
  fs.writeFileSync(file, process.env.PRAXIS_FAKE_AUTH);
}
let prompt = '';
for await (const chunk of process.stdin) prompt += chunk;
if (!prompt) throw new Error('prompt not received on stdin');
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
