import * as cp from 'child_process';
import * as path from 'path';
import * as vscode from 'vscode';
import { getProbePath, getConvertPath, getSetting, getWorkspaceRoot } from './config';
import { SecretValues, childEnv, secretEnv, withoutSecrets } from './secretArgs';
import { CommandResult, Device, LintResult } from './types';
import { DEVICES_TIMEOUT_MS, IdeClient, LINT_TIMEOUT_MS, oneLine, viaTransport } from './ide/client';
import { devicesFromResult, findingsFromResult, lintErrorResult, lintResultsFromFindings } from './ide/map';

// The editor transport (`probe ide serve`): one process for the workspace, started when the first lint or device list needs it, and
// stopped when the extension is deactivated. The tool is the same probe as the CLI path's, with the same environment (no secrets).
let ideClient: { client: IdeClient; key: string } | undefined;
let ideChannel: vscode.OutputChannel | undefined;

function ideLog(line: string): void {
  ideChannel ??= vscode.window.createOutputChannel('FlutterProbe');
  ideChannel.appendLine(line);
}

let ideStopped = false;

function getIdeClient(probePath: string, root: string): IdeClient {
  if (ideStopped) {
    // After deactivation nothing may start a process: a stopped client answers "unavailable", and the CLI path runs.
    const dead = new IdeClient({ command: probePath });
    void dead.stop();
    return dead;
  }
  const key = `${probePath}\0${root}`;
  if (ideClient && ideClient.key !== key) {
    void ideClient.client.stop(); // the setting or the folder changed
    ideClient = undefined;
  }
  ideClient ??= { key, client: new IdeClient({ command: probePath, cwd: root, env: childEnv(process.env) }) };
  return ideClient.client;
}

// stopIdeClient ends the transport's process (stdin closed, then killed after 2 s) and returns when it has ended.
export function stopIdeClient(): Promise<void> {
  ideStopped = true;
  const c = ideClient;
  ideClient = undefined;
  return c ? c.client.stop() : Promise.resolve();
}

export function runCommand(
  command: string,
  args: string[],
  cwd?: string
): Promise<CommandResult> {
  return new Promise((resolve) => {
    const proc = cp.spawn(command, args, {
      cwd: cwd ?? getWorkspaceRoot(),
      env: childEnv(process.env), // device list and lint: not a test run, so no secrets
    });

    let stdout = '';
    let stderr = '';

    proc.stdout.on('data', (data: Buffer) => { stdout += data.toString(); });
    proc.stderr.on('data', (data: Buffer) => { stderr += data.toString(); });

    proc.on('close', (code) => {
      resolve({ stdout, stderr, code: code ?? 1 });
    });

    proc.on('error', (err) => {
      resolve({ stdout, stderr: err.message, code: 1 });
    });
  });
}

export async function listDevices(): Promise<Device[]> {
  let probePath: string;
  try {
    probePath = getProbePath();
  } catch {
    return []; // probe was not found (see toolPath.ts); the commands that run it say so
  }
  const root = getWorkspaceRoot();
  if (!root) { return listDevicesCli(probePath); }
  try {
    return await viaTransport(
      getIdeClient(probePath, root), 'list_devices', {}, DEVICES_TIMEOUT_MS,
      () => listDevicesCli(probePath), ideLog, devicesFromResult,
    );
  } catch (err) {
    // An answer of the transport that is an error (not a missing transport): it is shown, and the list is empty.
    void vscode.window.showErrorMessage(`FlutterProbe: the device list failed: ${oneLine((err as Error).message)}`);
    return [];
  }
}

async function listDevicesCli(probePath: string): Promise<Device[]> {
  const result = await runCommand(probePath, ['device', 'list']);
  if (result.code !== 0) {
    return [];
  }

  // Parse table output:
  //   SERIAL                 STATE        NAME
  //   ------                 -----        ----
  //   emulator-5554          device       sdk gphone64 x86 64
  //   A1B2C3D4-...           booted       iPhone 16 Pro
  const devices: Device[] = [];
  const lines = result.stdout.split('\n');

  for (const line of lines) {
    const trimmed = line.trim();
    // Skip header, separator, and empty lines
    if (!trimmed || trimmed.startsWith('SERIAL') || trimmed.startsWith('---')) {
      continue;
    }

    // Split into: serial, state, name (columns are whitespace-separated)
    const match = trimmed.match(/^(\S+)\s+(device|booted|offline|shutdown|unknown)\s+(.+)$/i);
    if (!match) { continue; }

    const serial = match[1];
    const rawState = match[2].toLowerCase();
    const name = match[3].trim();

    // Infer platform: UUIDs (8-4-4-4-12) = iOS, otherwise Android
    const isIOS = /^[0-9A-F]{8}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{12}$/i.test(serial);
    const platform: Device['platform'] = isIOS ? 'ios' : 'android';

    // Normalize state: "device" (adb term) = "booted"
    const state: Device['state'] = (rawState === 'device' || rawState === 'booted') ? 'booted' :
                                    rawState === 'offline' ? 'offline' : 'unknown';

    // Skip watches
    if (name.toLowerCase().includes('watch')) { continue; }

    devices.push({ serial, name, platform, state });
  }

  return devices;
}

// runLint lints a file. With the text of the editor's buffer, it asks `probe ide serve` to lint that text (lint_text); without it, or when
// the transport is not there, or the file is outside the workspace or over the transport's 1 MiB, it runs `probe lint <file>`.
export async function runLint(filePath: string, text?: string): Promise<LintResult[]> {
  let probePath: string;
  try {
    probePath = getProbePath();
  } catch {
    return []; // lint on save stays quiet when probe is not found
  }
  const root = getWorkspaceRoot();
  if (text === undefined || !root || !isInside(root, filePath)) { return runLintCli(probePath, filePath); }
  if (Buffer.byteLength(text) > MAX_LINT_TEXT) {
    ideLog('FlutterProbe: the text is over the 1 MiB limit of the editor transport (probe ide serve); the CLI is used.');
    return runLintCli(probePath, filePath);
  }
  try {
    return await viaTransport(
      getIdeClient(probePath, root), 'lint_text', { root, path: filePath, text }, LINT_TIMEOUT_MS,
      () => runLintCli(probePath, filePath), ideLog,
      (result) => lintResultsFromFindings(findingsFromResult(result), filePath),
    );
  } catch (err) {
    return [lintErrorResult(filePath, oneLine((err as Error).message))];
  }
}

const MAX_LINT_TEXT = 1 << 20;

function isInside(root: string, file: string): boolean {
  const rel = path.relative(root, file);
  return rel !== '' && rel !== '..' && !rel.startsWith('..' + path.sep) && !path.isAbsolute(rel);
}

async function runLintCli(probePath: string, filePath: string): Promise<LintResult[]> {
  const result = await runCommand(probePath, ['lint', filePath]);
  const results: LintResult[] = [];
  const output = result.stdout + result.stderr;

  for (const line of output.split('\n')) {
    // Parse error lines like: "file.probe:10:5: error message"
    const errorMatch = line.match(/^(.+?):(\d+):(\d+):\s*(.+)$/);
    if (errorMatch) {
      results.push({
        file: errorMatch[1],
        line: parseInt(errorMatch[2], 10),
        column: parseInt(errorMatch[3], 10),
        severity: line.toLowerCase().includes('warning') ? 'warning' : 'error',
        message: errorMatch[4],
      });
      continue;
    }

    // Parse warning lines like: "⚠ file.probe\n  warning message"
    const warnMatch = line.match(/^\s*[⚠!]\s*(.+\.probe)/);
    if (warnMatch) {
      results.push({
        file: warnMatch[1],
        line: 1,
        column: 1,
        severity: 'warning',
        message: line.trim(),
      });
    }

    // Parse general error without position
    if (result.code !== 0 && line.includes('error') && !line.includes('✓')) {
      const genMatch = line.match(/^\s*(?:error|Error):\s*(.+)/);
      if (genMatch) {
        results.push({
          file: filePath,
          line: 1,
          column: 1,
          severity: 'error',
          message: genMatch[1],
        });
      }
    }
  }

  return results;
}

export function buildTestArgs(
  filePath: string,
  options?: {
    device?: string;
    timeout?: string;
    port?: number;
    tags?: string[];
    format?: string;
    outputPath?: string;
    video?: boolean;
    videoResolution?: string;
    videoFramerate?: number;
    visualThreshold?: number;
    visualPixelDelta?: number;
    autoConfirm?: boolean;
    verbose?: boolean;
    dialTimeout?: string;
    tokenTimeout?: string;
    reconnectDelay?: string;
    adbPath?: string;
    flutterPath?: string;
    config?: string;
    cloudProvider?: string;
    cloudDevice?: string;
    cloudApp?: string;
    relayUrl?: string;
  }
): string[] {
  const args = ['test', filePath];
  const o = options ?? {};

  // Cloud provider flags
  const cloudProvider = o.cloudProvider ?? getSetting<string>('cloudProvider');
  if (cloudProvider) { args.push('--cloud-provider', cloudProvider); }

  const cloudDevice = o.cloudDevice ?? getSetting<string>('cloudDevice');
  if (cloudDevice) { args.push('--cloud-device', cloudDevice); }

  const cloudApp = o.cloudApp ?? getSetting<string>('cloudApp');
  if (cloudApp) { args.push('--cloud-app', cloudApp); }

  // The cloud key, the cloud secret and the relay token are not arguments: buildTestRun passes them as environment variables.

  const relayUrl = o.relayUrl ?? getSetting<string>('relayUrl');
  if (relayUrl) { args.push('--relay-url', relayUrl); }

  // Local device flags (only when not using cloud provider)
  if (!cloudProvider) {
    const device = o.device ?? getSetting<string>('defaultDevice');
    if (device) { args.push('--device', device); }
  }

  const timeout = o.timeout ?? getSetting<string>('defaultTimeout');
  if (timeout) { args.push('--timeout', timeout); }

  const port = o.port ?? getSetting<number>('agentPort');
  if (port && port !== 48686) { args.push('--port', String(port)); }

  if (o.tags?.length) {
    for (const tag of o.tags) { args.push('--tag', tag); }
  }

  const format = o.format ?? getSetting<string>('outputFormat');
  if (format && format !== 'terminal') { args.push('--format', format); }

  const outputPath = o.outputPath ?? getSetting<string>('outputPath');
  if (outputPath) { args.push('-o', outputPath); }

  const video = o.video ?? getSetting<boolean>('video');
  if (video) { args.push('--video'); }

  if (o.videoResolution) { args.push('--video-resolution', o.videoResolution); }
  if (o.videoFramerate) { args.push('--video-framerate', String(o.videoFramerate)); }

  if (o.visualThreshold !== undefined) { args.push('--visual-threshold', String(o.visualThreshold)); }
  if (o.visualPixelDelta !== undefined) { args.push('--visual-pixel-delta', String(o.visualPixelDelta)); }

  const autoConfirm = o.autoConfirm ?? getSetting<boolean>('autoConfirm');
  if (autoConfirm) { args.push('-y'); }

  if (o.verbose !== false) { args.push('-v'); }

  const dialTimeout = o.dialTimeout ?? getSetting<string>('dialTimeout');
  if (dialTimeout && dialTimeout !== '30s') { args.push('--dial-timeout', dialTimeout); }

  const tokenTimeout = o.tokenTimeout ?? getSetting<string>('tokenTimeout');
  if (tokenTimeout && tokenTimeout !== '30s') { args.push('--token-timeout', tokenTimeout); }

  const reconnectDelay = o.reconnectDelay ?? getSetting<string>('reconnectDelay');
  if (reconnectDelay && reconnectDelay !== '2s') { args.push('--reconnect-delay', reconnectDelay); }

  const adbPath = o.adbPath ?? getSetting<string>('adbPath');
  if (adbPath) { args.push('--adb', adbPath); }

  const flutterPath = o.flutterPath ?? getSetting<string>('flutterPath');
  if (flutterPath) { args.push('--flutter', flutterPath); }

  if (o.config) { args.push('--config', o.config); }

  return args;
}

// settingsSecretEnv is the environment for the secrets in the settings, for a test run that is not started through buildTestRun.
export function settingsSecretEnv(): Record<string, string> {
  return secretEnv({
    cloudKey: getSetting<string>('cloudKey'),
    cloudSecret: getSetting<string>('cloudSecret'),
    relayToken: getSetting<string>('relayToken'),
  });
}

// A test run: the command line, and the environment that carries its secrets (see secretArgs.ts).
export interface TestRun {
  args: string[];
  env: Record<string, string>;
}

// buildTestRun is the command line of `probe test` and the environment of its terminal. The cloud key, the cloud secret and the relay
// token, from the options or the settings, are in env and never in args.
export function buildTestRun(filePath: string, options?: Parameters<typeof buildTestArgs>[1] & SecretValues): TestRun {
  const o = options ?? {};
  return {
    args: buildTestArgs(filePath, withoutSecrets(o)),
    env: secretEnv({
      cloudKey: o.cloudKey ?? getSetting<string>('cloudKey'),
      cloudSecret: o.cloudSecret ?? getSetting<string>('cloudSecret'),
      relayToken: o.relayToken ?? getSetting<string>('relayToken'),
    }),
  };
}

export function getProbeCommand(): string {
  return getProbePath();
}

export function getConvertCommand(): string {
  return getConvertPath();
}
