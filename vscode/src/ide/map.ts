// What the transport answers, in the shapes the extension already uses (LintResult and Device). No vscode import, so the tests can load it.
import { Device, LintResult } from '../types';
import { TransportProtocolError } from './client';

export interface Finding {
  line: number; // 1-based; 0 means the finding has no line
  severity: 'error' | 'warning';
  message: string;
}

// findingsFromResult checks the result of lint_text: {findings: [{line, severity, message}]}.
export function findingsFromResult(result: unknown): Finding[] {
  const list = (result as { findings?: unknown } | null)?.findings;
  if (!Array.isArray(list)) { throw new TransportProtocolError('the answer to lint_text has no findings list'); }
  return list.map((f): Finding => {
    const o = f as Partial<Finding> | null;
    if (!o || typeof o.line !== 'number' || typeof o.message !== 'string' || (o.severity !== 'error' && o.severity !== 'warning')) {
      throw new TransportProtocolError('the answer to lint_text has a finding that is not {line, severity, message}');
    }
    return { line: o.line, severity: o.severity, message: o.message };
  });
}

// lintResultsFromFindings gives the findings as the CLI path's LintResult: a finding without a line is on line 1, and there is no column,
// so the diagnostic covers the whole line, as the CLI path's does (column 1).
export function lintResultsFromFindings(findings: Finding[], file: string): LintResult[] {
  return findings.map(f => ({ file, line: f.line > 0 ? f.line : 1, column: 1, severity: f.severity, message: f.message }));
}

// lintErrorResult shows an error of the transport (an answer that is not findings) as one error on line 1, so it is not taken for a clean file.
export function lintErrorResult(file: string, message: string): LintResult {
  return { file, line: 1, column: 1, severity: 'error', message: `FlutterProbe lint: ${message}` };
}

// lintRange is the zero-based range of a result: from its column to the end of its line. The diagnostics provider uses it for both paths.
export function lintRange(r: LintResult): { line: number; startCol: number; endCol: number } {
  return { line: Math.max(0, r.line - 1), startCol: Math.max(0, r.column - 1), endCol: Number.MAX_SAFE_INTEGER };
}

const UUID = /^[0-9A-F]{8}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{12}$/i;
const CLI_STATES = /^(device|booted|offline|shutdown|unknown)$/;

// devicesFromResult turns the result of list_devices into the devices the CLI path gives for the same listing: only the states the table
// parser accepts, no watches, and the state names the extension uses.
export function devicesFromResult(result: unknown): Device[] {
  const list = (result as { devices?: unknown } | null)?.devices;
  if (!Array.isArray(list)) { throw new TransportProtocolError('the answer to list_devices has no devices list'); }
  const out: Device[] = [];
  for (const d of list) {
    const o = d as { id?: unknown; name?: unknown; platform?: unknown; state?: unknown } | null;
    if (!o || typeof o.id !== 'string' || typeof o.name !== 'string' || typeof o.state !== 'string') {
      throw new TransportProtocolError('the answer to list_devices has a device that is not {id, name, platform, state}');
    }
    const rawState = o.state.toLowerCase();
    const name = o.name.trim();
    if (!o.id || !name || !CLI_STATES.test(rawState)) { continue; }
    if (name.toLowerCase().includes('watch')) { continue; }
    const platform: Device['platform'] = o.platform === 'ios' || o.platform === 'android' ? o.platform : (UUID.test(o.id) ? 'ios' : 'android');
    const state: Device['state'] = rawState === 'device' || rawState === 'booted' ? 'booted' : rawState === 'offline' ? 'offline' : 'unknown';
    out.push({ serial: o.id, name, platform, state });
  }
  return out;
}
