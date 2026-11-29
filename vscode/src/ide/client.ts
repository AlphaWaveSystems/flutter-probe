// The client of `probe ide serve`, the editor transport: JSON-RPC 2.0, one JSON object per line on stdin and one response line per request
// on stdout (docs/proposals/ide-transport.md). This module has no vscode import, so the tests can load it.
import * as cp from 'child_process';

// The limits of the transport (internal/ide/serve.go and devices.go): a line is at most 2 MiB, a device listing is cut off at 60 s.
export const MAX_LINE = 2 * 1024 * 1024;
export const LINT_TIMEOUT_MS = 20_000;
export const DEVICES_TIMEOUT_MS = 60_000;
export const STOP_GRACE_MS = 2000;

// The transport answered with an error. -32602 and -32603 are answers, not a missing transport, so they are not a reason to use the CLI.
export class RpcError extends Error {
  constructor(readonly code: number, message: string) {
    super(message);
    this.name = 'RpcError';
  }
}

// The transport cannot answer: its process cannot start, it exited before it answered, or the client was stopped. The CLI is used instead.
export class TransportUnavailableError extends Error {
  constructor(message: string, readonly exited = false) {
    super(message);
    this.name = 'TransportUnavailableError';
  }
}

// One request failed on the wire: no answer in time, or an answer that is not one (not JSON, over 2 MiB, no result). It is shown as an error.
export class TransportProtocolError extends Error {
  constructor(message: string) {
    super(message);
    this.name = 'TransportProtocolError';
  }
}

export interface ClientOptions {
  command: string;
  args?: string[]; // default: ide serve
  cwd?: string;
  env?: Record<string, string | undefined>;
  killGraceMs?: number;
}

interface Pending {
  resolve: (value: unknown) => void;
  reject: (err: Error) => void;
  timer: NodeJS.Timeout;
}

export class IdeClient {
  private proc?: cp.ChildProcess;
  private nextId = 1;
  private pending = new Map<number, Pending>(); // in the order the requests were sent
  private parts: Buffer[] = [];
  private size = 0;
  private tooLong = false;
  private stopped = false;
  private exitWaiters: (() => void)[] = [];

  constructor(private readonly opts: ClientOptions) {}

  // request sends one request and returns its result. A process that exits before it answers is started again, once for this request.
  async request(method: string, params: unknown, timeoutMs: number): Promise<unknown> {
    for (let attempt = 0; ; attempt++) {
      try {
        return await this.send(method, params, timeoutMs);
      } catch (err) {
        if (err instanceof TransportUnavailableError && err.exited && attempt === 0 && !this.stopped) { continue; }
        throw err;
      }
    }
  }

  private send(method: string, params: unknown, timeoutMs: number): Promise<unknown> {
    if (this.stopped) { return Promise.reject(new TransportUnavailableError('the client was stopped')); }
    const id = this.nextId++;
    const line = JSON.stringify({ jsonrpc: '2.0', id, method, params }) + '\n';
    if (Buffer.byteLength(line) > MAX_LINE) {
      return Promise.reject(new RpcError(-32600, 'the request is larger than 2 MiB'));
    }
    let proc: cp.ChildProcess;
    try {
      proc = this.ensureProcess();
    } catch (err) {
      return Promise.reject(new TransportUnavailableError(`cannot start: ${(err as Error).message}`));
    }
    return new Promise<unknown>((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pending.delete(id);
        reject(new TransportProtocolError(`no answer to ${method} in ${Math.round(timeoutMs / 1000)} s`));
      }, timeoutMs);
      this.pending.set(id, { resolve, reject, timer });
      proc.stdin?.write(line);
    });
  }

  private ensureProcess(): cp.ChildProcess {
    if (this.proc) { return this.proc; }
    const proc = cp.spawn(this.opts.command, this.opts.args ?? ['ide', 'serve'], {
      cwd: this.opts.cwd,
      env: this.opts.env as NodeJS.ProcessEnv | undefined,
      shell: false,
      windowsHide: true,
      stdio: 'pipe',
    });
    this.proc = proc;
    this.parts = [];
    this.size = 0;
    this.tooLong = false;
    proc.stdin?.on('error', () => undefined); // a process that ended: the 'close' event says so
    proc.stderr?.on('data', () => undefined); // the transport writes nothing there; never let the pipe fill
    proc.stdout?.on('data', (chunk: Buffer) => { if (this.proc === proc) { this.onData(chunk); } });
    proc.on('error', (err) => this.onGone(proc, `cannot start: ${err.message}`, false));
    proc.on('close', (code, signal) => this.onGone(proc, `exited before it answered (${signal ?? 'code ' + code})`, true));
    return proc;
  }

  private onGone(proc: cp.ChildProcess, reason: string, exited: boolean): void {
    if (this.proc === proc) {
      this.proc = undefined;
      for (const [id, p] of this.pending) {
        clearTimeout(p.timer);
        this.pending.delete(id);
        p.reject(new TransportUnavailableError(reason, exited));
      }
    }
    const waiters = this.exitWaiters;
    this.exitWaiters = [];
    for (const w of waiters) { w(); }
  }

  // onData splits stdout into lines. A line over the limit is dropped as it arrives (the memory is bounded) and fails the oldest request
  // when its end is seen: the transport answers in the order it was asked, and a line that is not an answer has no id to name its request.
  private onData(chunk: Buffer): void {
    let start = 0;
    for (;;) {
      const nl = chunk.indexOf(0x0a, start);
      const end = nl < 0 ? chunk.length : nl;
      if (!this.tooLong) {
        this.size += end - start;
        if (this.size > MAX_LINE) {
          this.tooLong = true;
          this.parts = [];
        } else {
          this.parts.push(chunk.subarray(start, end));
        }
      }
      if (nl < 0) { return; }
      this.endLine();
      start = nl + 1;
    }
  }

  private endLine(): void {
    const tooLong = this.tooLong;
    const text = tooLong ? '' : Buffer.concat(this.parts).toString('utf8').trim();
    this.parts = [];
    this.size = 0;
    this.tooLong = false;
    if (tooLong) { this.failOldest(new TransportProtocolError('an answer line is larger than 2 MiB')); return; }
    if (text === '') { return; }
    let msg: unknown;
    try {
      msg = JSON.parse(text);
    } catch {
      this.failOldest(new TransportProtocolError('an answer line is not JSON'));
      return;
    }
    if (typeof msg !== 'object' || msg === null || Array.isArray(msg)) {
      this.failOldest(new TransportProtocolError('an answer line is not a JSON object'));
      return;
    }
    const m = msg as { id?: unknown; result?: unknown; error?: { code?: unknown; message?: unknown } };
    if (m.id === null && m.error) {
      // The transport could not tell which request it was (its line was unreadable to it): it is the oldest one.
      this.failOldest(rpcErrorOf(m.error));
      return;
    }
    const p = typeof m.id === 'number' ? this.pending.get(m.id) : undefined;
    if (!p) { return; } // an id this client did not send, or one that already timed out: it answers nothing
    clearTimeout(p.timer);
    this.pending.delete(m.id as number);
    if (m.error) { p.reject(rpcErrorOf(m.error)); return; }
    if (!('result' in m)) { p.reject(new TransportProtocolError('an answer has neither result nor error')); return; }
    p.resolve(m.result);
  }

  private failOldest(err: Error): void {
    const first = this.pending.entries().next();
    if (first.done) { return; }
    const [id, p] = first.value;
    clearTimeout(p.timer);
    this.pending.delete(id);
    p.reject(err);
  }

  // stop closes stdin, which ends `probe ide serve`, and kills the process when it has not exited after the grace time. It returns when the
  // process has ended, so none outlives the extension host.
  stop(): Promise<void> {
    this.stopped = true;
    const proc = this.proc;
    for (const [id, p] of this.pending) {
      clearTimeout(p.timer);
      this.pending.delete(id);
      p.reject(new TransportUnavailableError('the client was stopped'));
    }
    if (!proc) { return Promise.resolve(); }
    return new Promise<void>((resolve) => {
      const kill = setTimeout(() => { proc.kill('SIGKILL'); }, this.opts.killGraceMs ?? STOP_GRACE_MS);
      this.exitWaiters.push(() => { clearTimeout(kill); resolve(); });
      try { proc.stdin?.end(); } catch { /* already closed */ }
    });
  }
}

function rpcErrorOf(e: { code?: unknown; message?: unknown }): RpcError {
  return new RpcError(typeof e.code === 'number' ? e.code : -32603, typeof e.message === 'string' ? e.message : 'the transport reported an error');
}

export const METHOD_NOT_FOUND = -32601;

// viaTransport asks the transport and returns its result. When the transport is not there (it cannot start, it exited before it answered,
// or it is an older probe without the method: -32601) it writes one line to log and returns what the CLI path gives. Any other error is an
// answer and is thrown: an RpcError (-32600, -32602, -32603) or a TransportProtocolError.
export async function viaTransport<T>(
  client: IdeClient,
  method: string,
  params: unknown,
  timeoutMs: number,
  fallback: () => Promise<T>,
  log: (line: string) => void,
  parse: (result: unknown) => T,
): Promise<T> {
  let result: unknown;
  try {
    result = await client.request(method, params, timeoutMs);
  } catch (err) {
    if (err instanceof TransportUnavailableError || (err instanceof RpcError && err.code === METHOD_NOT_FOUND)) {
      log(`FlutterProbe: the editor transport (probe ide serve) is unavailable for ${method} (${oneLine(err.message)}); the CLI is used.`);
      return fallback();
    }
    throw err;
  }
  return parse(result);
}

// oneLine keeps a message to one short line for the output channel: control characters and the two Unicode line separators become a space.
// The pattern is built from code points, so no raw line separator is in this file or in the compiled one.
const LINE_BREAKERS = new RegExp('[\\u0000-\\u001f\\u007f-\\u009f' + String.fromCodePoint(0x2028) + String.fromCodePoint(0x2029) + ']+', 'g');
export function oneLine(s: string): string {
  return s.replace(LINE_BREAKERS, ' ').slice(0, 160);
}
