// A stand-in for `probe ide serve`, for the tests: JSON-RPC 2.0, one JSON object per line on stdin and one answer per line on stdout. What it
// does is chosen by the text of a lint_text request (or the method), so a test needs no real probe binary.
//   hold:A / hold:B   held; when both have come, B is answered first, then A (answers in the opposite order)
//   hang              never answered
//   malformed         a line that is not JSON is written, and nothing else
//   big               a line of 3 MiB is written, and nothing else
//   stray             an answer with an id nobody asked for, then the real answer
//   die               the process exits without answering
//   die-once          the process exits without answering the first time (FAKE_STATE names a file that remembers it), then answers
//   err:CODE          an error answer with that code
//   findings          three findings: a reference error, a program warning, a reference warning
// The method list_devices answers two devices and a watch; the method pid answers the process id.
// FAKE_IGNORE_STDIN_END=1 keeps the process running when stdin closes (to check that it is killed).
const fs = require('fs');
const readline = require('readline');

const out = (obj) => process.stdout.write(JSON.stringify(obj) + '\n');
const ok = (id, result) => out({ jsonrpc: '2.0', id, result });
const fail = (id, code, message) => out({ jsonrpc: '2.0', id, error: { code, message } });

const held = {};
const rl = readline.createInterface({ input: process.stdin });

rl.on('line', (line) => {
  let req;
  try { req = JSON.parse(line); } catch { return fail(null, -32700, 'parse error'); }
  const { id, method, params } = req;
  if (method === 'pid') { return ok(id, { pid: process.pid }); }
  if (method === 'list_devices') {
    return ok(id, { devices: [
      { id: 'emulator-5554', name: 'sdk gphone64 x86 64', platform: 'android', state: 'device' },
      { id: 'A1B2C3D4-0000-4000-8000-123456789ABC', name: 'iPhone 16 Pro', platform: 'ios', state: 'booted' },
      { id: 'W1', name: 'Apple Watch', platform: 'ios', state: 'booted' },
    ] });
  }
  if (method !== 'lint_text') { return fail(id, -32601, 'method not found: ' + method); }
  const text = String((params && params.text) || '');
  if (text.startsWith('hold:')) {
    held[text] = id;
    if (held['hold:A'] !== undefined && held['hold:B'] !== undefined) {
      ok(held['hold:B'], { findings: [{ line: 2, severity: 'warning', message: 'B' }] });
      ok(held['hold:A'], { findings: [{ line: 1, severity: 'error', message: 'A' }] });
    }
    return undefined;
  }
  if (text === 'hang') { return undefined; }
  if (text === 'malformed') { process.stdout.write('this is not json\n'); return undefined; }
  if (text === 'big') { process.stdout.write('x'.repeat(3 * 1024 * 1024) + '\n'); return undefined; }
  if (text === 'stray') { ok(9999, { findings: [] }); return ok(id, { findings: [{ line: 1, severity: 'error', message: 'real' }] }); }
  if (text === 'die') { process.exit(0); }
  if (text === 'die-once') {
    if (!fs.existsSync(process.env.FAKE_STATE)) { fs.writeFileSync(process.env.FAKE_STATE, '1'); process.exit(0); }
    return ok(id, { findings: [] });
  }
  if (text.startsWith('err:')) { return fail(id, Number(text.slice(4)), 'error ' + text.slice(4)); }
  if (text === 'findings') {
    return ok(id, { findings: [
      { line: 3, severity: 'error', message: 'unknown recipe "login"' },
      { line: 5, severity: 'warning', message: 'test "a" has no assertion' },
      { line: 7, severity: 'warning', message: 'no value defines ${user}' },
    ] });
  }
  return ok(id, { findings: [] });
});

rl.on('close', () => {
  if (process.env.FAKE_IGNORE_STDIN_END === '1') { setInterval(() => undefined, 1000); return; }
  process.exit(0);
});
