import { test } from 'node:test';
import * as assert from 'node:assert/strict';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { IdeClient, RpcError, TransportProtocolError, TransportUnavailableError, viaTransport } from '../ide/client';
import { devicesFromResult, findingsFromResult, lintErrorResult, lintRange, lintResultsFromFindings } from '../ide/map';
import { LintResult } from '../types';

// A fake `probe ide serve` (src/test/fixtures/fake-probe.js): no real probe binary is used.
const FAKE = path.join(__dirname, '..', '..', 'src', 'test', 'fixtures', 'fake-probe.js');
const sleep = (ms: number): Promise<void> => new Promise(r => setTimeout(r, ms));
const alive = (pid: number): boolean => { try { process.kill(pid, 0); return true; } catch { return false; } };

function newClient(env: Record<string, string> = {}, killGraceMs?: number): IdeClient {
  return new IdeClient({ command: process.execPath, args: [FAKE, 'ide', 'serve'], env: { ...process.env, ...env }, killGraceMs });
}

const lint = (c: IdeClient, text: string, timeoutMs = 5000): Promise<unknown> =>
  c.request('lint_text', { root: '/ws', path: '/ws/a.probe', text }, timeoutMs);

// ask runs one lint_text through viaTransport, as probe.ts does, with a CLI path that answers "cli" and a log that is collected.
async function ask(c: IdeClient, text: string): Promise<{ result?: LintResult[]; error?: Error; log: string[]; cliCalls: number }> {
  const log: string[] = [];
  let cliCalls = 0;
  const cli = async (): Promise<LintResult[]> => { cliCalls++; return [{ file: 'a.probe', line: 1, column: 1, severity: 'warning', message: 'cli' }]; };
  try {
    const result = await viaTransport(c, 'lint_text', { root: '/ws', path: '/ws/a.probe', text }, 5000, cli, l => log.push(l),
      r => lintResultsFromFindings(findingsFromResult(r), 'a.probe'));
    return { result, log, cliCalls };
  } catch (error) {
    return { error: error as Error, log, cliCalls };
  }
}

test('answers are matched by id: two requests in flight, answered in the opposite order', async () => {
  const c = newClient();
  try {
    const a = lint(c, 'hold:A');
    const b = lint(c, 'hold:B');
    const [ra, rb] = await Promise.all([a, b]);
    assert.deepEqual(ra, { findings: [{ line: 1, severity: 'error', message: 'A' }] });
    assert.deepEqual(rb, { findings: [{ line: 2, severity: 'warning', message: 'B' }] });
  } finally { await c.stop(); }
});

test('an answer with an id this client did not send answers nothing', async () => {
  const c = newClient();
  try {
    const r = await lint(c, 'stray');
    assert.deepEqual(r, { findings: [{ line: 1, severity: 'error', message: 'real' }] });
  } finally { await c.stop(); }
});

test('a request that gets no answer times out, and the next request still works', async () => {
  const c = newClient();
  try {
    await assert.rejects(lint(c, 'hang', 150), (e: Error) => e instanceof TransportProtocolError && /no answer to lint_text/.test(e.message));
    assert.deepEqual(await lint(c, 'ok'), { findings: [] });
  } finally { await c.stop(); }
});

test('a line that is not JSON fails one request, and the other request in flight is answered', async () => {
  const c = newClient();
  try {
    const bad = lint(c, 'malformed');
    const good = lint(c, 'ok');
    await assert.rejects(bad, (e: Error) => e instanceof TransportProtocolError && /not JSON/.test(e.message));
    assert.deepEqual(await good, { findings: [] });
    assert.deepEqual(await lint(c, 'ok'), { findings: [] });
  } finally { await c.stop(); }
});

test('a line over 2 MiB fails one request, is not kept, and the next request works', async () => {
  const c = newClient();
  try {
    await assert.rejects(lint(c, 'big'), (e: Error) => e instanceof TransportProtocolError && /larger than 2 MiB/.test(e.message));
    assert.deepEqual(await lint(c, 'ok'), { findings: [] });
  } finally { await c.stop(); }
});

test('a process that exits before answering: the request falls back, with one line in the output', async () => {
  const c = newClient();
  try {
    const r = await ask(c, 'die');
    assert.equal(r.error, undefined);
    assert.equal(r.cliCalls, 1);
    assert.equal(r.result?.[0].message, 'cli');
    assert.equal(r.log.length, 1, r.log.join('\n'));
    assert.match(r.log[0], /editor transport \(probe ide serve\) is unavailable for lint_text .*the CLI is used/);
    assert.ok(!r.log[0].includes('\n'));
  } finally { await c.stop(); }
});

test('a process that exits once is started again for the request, without the CLI', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'probe-ide-'));
  const c = newClient({ FAKE_STATE: path.join(dir, 'died') });
  try {
    const r = await ask(c, 'die-once');
    assert.equal(r.cliCalls, 0);
    assert.deepEqual(r.result, []);
    assert.deepEqual(r.log, []);
  } finally { await c.stop(); }
});

test('a probe that cannot be started falls back, with one line', async () => {
  const c = new IdeClient({ command: path.join(os.tmpdir(), 'no-such-probe-binary'), env: process.env });
  try {
    const r = await ask(c, 'ok');
    assert.equal(r.cliCalls, 1);
    assert.equal(r.log.length, 1);
    assert.match(r.log[0], /cannot start/);
  } finally { await c.stop(); }
});

test('-32601 (an older probe) falls back; -32602 and -32603 are answers, shown as errors, and do not', async () => {
  const c = newClient();
  try {
    const log: string[] = [];
    let cli = 0;
    const old = await viaTransport(c, 'no_such_method', {}, 5000, async () => { cli++; return 'cli'; }, l => log.push(l), () => 'transport');
    assert.equal(old, 'cli');
    assert.equal(cli, 1);
    assert.equal(log.length, 1);

    for (const code of [-32602, -32603]) {
      const r = await ask(c, `err:${code}`);
      assert.equal(r.cliCalls, 0, String(code));
      assert.deepEqual(r.log, [], String(code));
      assert.ok(r.error instanceof RpcError && r.error.code === code, String(code));
      // what probe.ts shows for it: one error on line 1, not a clean file
      const shown = lintErrorResult('a.probe', r.error.message);
      assert.equal(shown.severity, 'error');
      assert.match(shown.message, /error -3260[23]/);
    }
  } finally { await c.stop(); }
});

test('the findings map to the severities and ranges of the lint results the CLI path gives', async () => {
  const c = newClient();
  try {
    const found = findingsFromResult(await lint(c, 'findings'));
    const results = lintResultsFromFindings(found, 'a.probe');
    // the reference error, the program warning and the reference warning, in the order probe lint prints them
    assert.deepEqual(results.map(r => [r.line, r.column, r.severity]), [[3, 1, 'error'], [5, 1, 'warning'], [7, 1, 'warning']]);
    assert.equal(results[0].message, 'unknown recipe "login"');
    assert.equal(results[2].message, 'no value defines ${user}');
    // the range is the whole line, zero-based, as the diagnostics provider has always drawn it
    assert.deepEqual(results.map(lintRange), [2, 4, 6].map(line => ({ line, startCol: 0, endCol: Number.MAX_SAFE_INTEGER })));
    // a finding without a line is on the first line
    assert.equal(lintResultsFromFindings([{ line: 0, severity: 'error', message: 'm' }], 'a.probe')[0].line, 1);
    assert.deepEqual(lintRange({ file: 'a', line: 0, column: 0, severity: 'error', message: '' }), { line: 0, startCol: 0, endCol: Number.MAX_SAFE_INTEGER });
    assert.throws(() => findingsFromResult({ findings: [{ line: 1, severity: 'info', message: 'x' }] }), TransportProtocolError);
    assert.throws(() => findingsFromResult({}), TransportProtocolError);
  } finally { await c.stop(); }
});

test('the device list maps to the devices of the CLI path: states, platform, no watches', async () => {
  const c = newClient();
  try {
    const devices = devicesFromResult(await c.request('list_devices', {}, 5000));
    assert.deepEqual(devices, [
      { serial: 'emulator-5554', name: 'sdk gphone64 x86 64', platform: 'android', state: 'booted' },
      { serial: 'A1B2C3D4-0000-4000-8000-123456789ABC', name: 'iPhone 16 Pro', platform: 'ios', state: 'booted' },
    ]);
    const odd = devicesFromResult({ devices: [
      { id: 'X1', name: 'Pixel', platform: 'android', state: 'offline' },
      { id: 'X2', name: 'Pixel 2', platform: 'android', state: 'Shutdown' },
      { id: 'X3', name: 'Phone', platform: 'android', state: 'online' }, // a state the table parser never accepted
    ] });
    assert.deepEqual(odd.map(d => d.state), ['offline', 'unknown']);
  } finally { await c.stop(); }
});

test('stop closes stdin and the process exits; no child is left running', async () => {
  const c = newClient();
  const pid = ((await c.request('pid', {}, 5000)) as { pid: number }).pid;
  assert.equal(alive(pid), true);
  const started = Date.now();
  await c.stop();
  assert.ok(Date.now() - started < 1500, 'stdin closing ends it; no waiting for the kill');
  assert.equal(alive(pid), false);
  await assert.rejects(lint(c, 'ok'), TransportUnavailableError);
});

test('stop kills a process that ignores the closed stdin after the grace time', async () => {
  const c = newClient({ FAKE_IGNORE_STDIN_END: '1' }, 200);
  const pid = ((await c.request('pid', {}, 5000)) as { pid: number }).pid;
  const started = Date.now();
  await c.stop();
  const waited = Date.now() - started;
  assert.equal(alive(pid), false);
  assert.ok(waited >= 150, `killed after the grace, not before: ${waited} ms`);
  await sleep(10);
});

test('stop with requests in flight rejects them as unavailable', async () => {
  const c = newClient();
  const rejected = assert.rejects(lint(c, 'hang', 10_000), TransportUnavailableError);
  await sleep(50);
  await c.stop();
  await rejected;
});

// probe.ts and extension.ts import vscode, so their wiring is checked in their source.
test('the transport is started without a shell, with the same environment as the CLI calls, and stopped on deactivate', () => {
  const root = path.join(__dirname, '..', '..', 'src');
  const client = fs.readFileSync(path.join(root, 'ide', 'client.ts'), 'utf8');
  assert.match(client, /shell: false,/);
  assert.match(client, /this\.opts\.args \?\? \['ide', 'serve'\]/);
  assert.match(client, /proc\.stdin\?\.end\(\)/);
  const probe = fs.readFileSync(path.join(root, 'probe.ts'), 'utf8');
  assert.match(probe, /new IdeClient\(\{ command: probePath, cwd: root, env: childEnv\(process\.env\) \}\)/);
  assert.doesNotMatch(probe, /IdeClient\([^)]*(cloudKey|cloudSecret|relayToken|secretEnv)/);
  const ext = fs.readFileSync(path.join(root, 'extension.ts'), 'utf8');
  assert.match(ext, /stopIdeClient\(\)/);
});
