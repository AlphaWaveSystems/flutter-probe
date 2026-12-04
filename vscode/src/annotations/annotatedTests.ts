// Pure helpers for annotation-driven tests (flutter_probe_annotation / flutter_probe_gen). Nothing here imports vscode, so the unit tests run under
// node --test. The editor side (code lenses, commands) is in providers/annotationCodeLens.ts and commands/annotations.ts.
//
// The annotations are found by reading the Dart text, not by the Dart analyzer: a comment is skipped, a string is read as a literal, and a name built
// from anything but a plain string literal (a constant, an interpolation) has no name here and gets a lens without one. The generator, which uses the
// analyzer, has the last word on what it emits.

import * as path from 'path';

export type AnnotationKind = 'suite' | 'test' | 'recipe' | 'composite';

export interface AnnotatedItem {
  kind: AnnotationKind;
  /** The name given in the annotation, when it is a plain string literal. */
  name?: string;
  /** 0-based line of the annotation (VS Code positions are 0-based). */
  line: number;
  /** Whether the text is an `@Annotation(` (a declaration) or a `ProbeTest(` object inside a suite's list. */
  annotation: boolean;
}

const KINDS: Record<string, AnnotationKind> = {
  ProbeSuite: 'suite',
  ProbeTest: 'test',
  ProbeRecipe: 'recipe',
  ProbeCompositeTest: 'composite',
};

// maskComments returns the text with every comment replaced by spaces (a line break is kept, so offsets and lines do not move). A string literal
// is read through, so a // inside a URL is not a comment.
export function maskComments(src: string): string {
  const out: string[] = [];
  let i = 0;
  const n = src.length;
  while (i < n) {
    const c = src[i];
    if (c === '/' && src[i + 1] === '/') {
      while (i < n && src[i] !== '\n') { out.push(' '); i++; }
      continue;
    }
    if (c === '/' && src[i + 1] === '*') {
      // Dart block comments nest.
      let depth = 0;
      while (i < n) {
        if (src[i] === '/' && src[i + 1] === '*') { depth++; out.push('  '); i += 2; continue; }
        if (src[i] === '*' && src[i + 1] === '/') { depth--; out.push('  '); i += 2; if (depth === 0) { break; } continue; }
        out.push(src[i] === '\n' || src[i] === '\r' ? src[i] : ' ');
        i++;
      }
      continue;
    }
    const lit = stringAt(src, i);
    if (lit) {
      out.push(src.slice(i, lit.end));
      i = lit.end;
      continue;
    }
    out.push(c);
    i++;
  }
  return out.join('');
}

interface StringLiteral {
  /** The text of the literal, with simple escapes resolved (an interpolation is left as written). */
  value: string;
  /** Offset just after the closing quote. */
  end: number;
  /** Whether the literal has an interpolation ($name or ${...}), so its value is not the final text. */
  interpolated: boolean;
}

// stringAt reads a Dart string literal that starts at i (a quote, or r followed by a quote): single or double quoted, triple quoted, raw. It returns
// undefined when no literal starts there. An unterminated literal ends at the end of the text.
export function stringAt(src: string, i: number): StringLiteral | undefined {
  let p = i;
  let raw = false;
  if (src[p] === 'r' && (src[p + 1] === '"' || src[p + 1] === "'")) {
    raw = true;
    p++;
  }
  const q = src[p];
  if (q !== '"' && q !== "'") {
    return undefined;
  }
  // An identifier that ends in r (for example "other'x'") is not a raw prefix.
  if (raw && i > 0 && /[A-Za-z0-9_$]/.test(src[i - 1])) {
    return undefined;
  }
  const triple = src[p + 1] === q && src[p + 2] === q;
  p += triple ? 3 : 1;
  let value = '';
  let interpolated = false;
  const n = src.length;
  while (p < n) {
    const c = src[p];
    if (triple ? (c === q && src[p + 1] === q && src[p + 2] === q) : c === q) {
      return { value, end: p + (triple ? 3 : 1), interpolated };
    }
    if (!triple && c === '\n') {
      return { value, end: p, interpolated }; // an unterminated single-line literal stops at the line end
    }
    if (c === '\\' && !raw) {
      const next = src[p + 1];
      const map: Record<string, string> = { n: '\n', t: '\t', r: '\r', "'": "'", '"': '"', '\\': '\\', $: '$' };
      value += next in map ? map[next] : next ?? '';
      p += 2;
      continue;
    }
    if (c === '$' && !raw && (src[p + 1] === '{' || /[A-Za-z_]/.test(src[p + 1] ?? ''))) {
      interpolated = true;
    }
    value += c;
    p++;
  }
  return { value, end: n, interpolated };
}

// argumentName reads the name out of the arguments that start after the opening parenthesis at open: the first positional argument when it is a
// string literal, otherwise a `name:` argument at the top level of the argument list. It returns undefined for anything else.
function argumentName(masked: string, open: number): string | undefined {
  let depth = 1;
  let i = open + 1;
  let argStart = true;
  const n = masked.length;
  let first = true;
  while (i < n && depth > 0) {
    const c = masked[i];
    const lit = stringAt(masked, i);
    if (lit) {
      if (argStart && first && depth === 1) {
        return lit.interpolated ? undefined : lit.value;
      }
      argStart = false;
      first = false;
      i = lit.end;
      continue;
    }
    if (c === '(' || c === '[' || c === '{') { depth++; argStart = false; first = false; i++; continue; }
    if (c === ')' || c === ']' || c === '}') { depth--; i++; continue; }
    if (c === ',' && depth === 1) { argStart = true; first = false; i++; continue; }
    if (depth === 1 && argStart && /\s/.test(c)) { i++; continue; }
    if (depth === 1 && argStart) {
      const named = /^name\s*:\s*/.exec(masked.slice(i, i + 40));
      if (named) {
        const lit2 = stringAt(masked, i + named[0].length);
        return lit2 && !lit2.interpolated ? lit2.value : undefined;
      }
    }
    argStart = false;
    first = false;
    i++;
  }
  return undefined;
}

const USE = /(@?)\b(ProbeSuite|ProbeTest|ProbeRecipe|ProbeCompositeTest)\s*\(/g;

// findAnnotatedItems lists the annotations of one Dart file, in file order: @ProbeSuite, @ProbeTest, @ProbeRecipe and @ProbeCompositeTest, and the
// ProbeTest and ProbeRecipe objects inside a suite's lists. A mention in a comment is skipped; so is a type that merely ends in one of the names.
export function findAnnotatedItems(dart: string): AnnotatedItem[] {
  const masked = maskComments(dart);
  const items: AnnotatedItem[] = [];
  const lineStarts = [0];
  for (let i = 0; i < masked.length; i++) {
    if (masked[i] === '\n') { lineStarts.push(i + 1); }
  }
  const lineOf = (offset: number): number => {
    let lo = 0;
    let hi = lineStarts.length - 1;
    while (lo < hi) {
      const mid = (lo + hi + 1) >> 1;
      if (lineStarts[mid] <= offset) { lo = mid; } else { hi = mid - 1; }
    }
    return lo;
  };
  USE.lastIndex = 0;
  let m: RegExpExecArray | null;
  while ((m = USE.exec(masked)) !== null) {
    // The match must not sit inside a string literal: an annotation name in a string is text.
    if (insideString(masked, m.index)) { continue; }
    // A member access (x.ProbeTest() or a dotted name) is not the class.
    const prev = m.index > 0 ? masked[m.index - 1] : '';
    if (m[1] === '' && (prev === '.' || /[A-Za-z0-9_$]/.test(prev))) { continue; }
    const open = m.index + m[0].length - 1;
    items.push({
      kind: KINDS[m[2]],
      name: argumentName(masked, open),
      line: lineOf(m.index),
      annotation: m[1] === '@',
    });
  }
  return items;
}

// insideString tells whether offset is inside a string literal of the text, by reading the literals from the start of the line's enclosing
// top-level scan. It is a linear scan, used once per match, over text that is at most one Dart file.
function insideString(masked: string, offset: number): boolean {
  let i = 0;
  while (i < offset) {
    const lit = stringAt(masked, i);
    if (lit) {
      if (offset < lit.end) { return true; }
      i = lit.end;
      continue;
    }
    i++;
  }
  return false;
}

/** The ProbeScript block keyword a kind is written as in the generated file. */
export function blockKeyword(kind: AnnotationKind): string | undefined {
  switch (kind) {
    case 'test': return 'test';
    case 'recipe': return 'recipe';
    case 'composite': return 'composite test';
    default: return undefined; // a suite is a group, not a block
  }
}

// generatedPathFor is the file flutter_probe_gen writes for a Dart file: lib/screens/login.dart gives tests/generated/screens/login.probe. A file
// outside lib/ is not built, and gets undefined. The path is relative to the Dart package and uses forward slashes.
export function generatedPathFor(dartRelative: string): string | undefined {
  const rel = dartRelative.replace(/\\/g, '/').replace(/^\.\//, '');
  if (!rel.startsWith('lib/') || !rel.endsWith('.dart')) {
    return undefined;
  }
  return `tests/generated/${rel.slice('lib/'.length, -'.dart'.length)}.probe`;
}

/** Where a generated block is: the 0-based line of its header, or undefined when the file has no such block. */
export function findGeneratedBlockLine(generated: string, kind: AnnotationKind, name: string | undefined): number | undefined {
  const keyword = blockKeyword(kind);
  if (!keyword || name === undefined) {
    return undefined;
  }
  const lines = generated.split('\n');
  const want = `${keyword} "${escapeProbeName(name)}"`;
  for (let i = 0; i < lines.length; i++) {
    const t = lines[i].replace(/\r$/, '');
    if (t === want || t.startsWith(want + ' ') || t.startsWith(want + ':') || t.startsWith(want + '(')) {
      return i;
    }
  }
  return undefined;
}

// escapeProbeName writes a test name the way the generator writes it inside the quotes of a block header: a backslash and a quote are escaped.
function escapeProbeName(name: string): string {
  return name.replace(/\\/g, '\\\\').replace(/"/g, '\\"');
}

/** One entry of a generated file's source map: the 0-based line of the block header and the Dart place it comes from. */
export interface SourceBlock {
  line: number;
  file: string;
  /** 1-based, as the generator wrote it. */
  dartLine: number;
}

const MARKER = /^\s*#\s*Source:\s*(\S.*?):(\d+)\s*$/;

// parseSourceMap reads the "# Source: lib/x.dart:N" comments the generator writes above each block (the same rule as the runner's internal/srcmap): a
// marker belongs to the first line after it that is neither blank nor a comment. The bare "# Source: lib/x.dart" header has no line and is skipped.
export function parseSourceMap(generated: string): SourceBlock[] {
  const blocks: SourceBlock[] = [];
  let pending: { file: string; dartLine: number } | undefined;
  generated.split('\n').forEach((raw, i) => {
    const line = raw.replace(/\r$/, '');
    const mm = MARKER.exec(line);
    if (mm) {
      const n = Number(mm[2]);
      if (Number.isInteger(n) && n >= 1) {
        pending = { file: mm[1], dartLine: n };
      }
      return;
    }
    const t = line.trim();
    if (t === '' || t.startsWith('#')) {
      return;
    }
    if (pending) {
      blocks.push({ line: i, file: pending.file, dartLine: pending.dartLine });
      pending = undefined;
    }
  });
  return blocks;
}

/** The block that holds a 0-based line of a generated file: the last header at or above it. */
export function enclosingBlock(blocks: readonly SourceBlock[], line: number): SourceBlock | undefined {
  let best: SourceBlock | undefined;
  for (const b of blocks) {
    if (b.line <= line && (best === undefined || b.line > best.line)) {
      best = b;
    }
  }
  return best;
}

export type GeneratedState = 'missing' | 'stale' | 'current';

// generatedState compares the modification times: the generated file is missing, older than its Dart source (stale: regenerate before you trust a
// run) or at least as new (current). It is a hint; the build itself decides what to rewrite.
export function generatedState(sourceMtimeMs: number, generatedMtimeMs: number | undefined): GeneratedState {
  if (generatedMtimeMs === undefined) {
    return 'missing';
  }
  return sourceMtimeMs > generatedMtimeMs ? 'stale' : 'current';
}

/** Whether a path lies inside a tests/generated folder (any depth), whatever the separator or the case. */
export function isInGeneratedFolder(filePath: string): boolean {
  const parts = filePath.replace(/\\/g, '/').split('/');
  for (let i = 0; i + 1 < parts.length - 1; i++) {
    if (parts[i].toLowerCase() === 'tests' && parts[i + 1].toLowerCase() === 'generated') {
      return true;
    }
  }
  return false;
}

/** The arguments of the build that writes the generated files. The command is fixed; nothing a file contains reaches it. */
export const REGENERATE_COMMAND = 'dart';
export const REGENERATE_ARGS: readonly string[] = ['run', 'build_runner', 'build'];

// missingGenerator lists the packages pubspec.yaml lacks for the build (the same check as the MCP tool list_annotated_tests).
export function missingGenerator(pubspec: string): string[] {
  return ['flutter_probe_annotation', 'flutter_probe_gen', 'build_runner'].filter(
    pkg => !new RegExp(`^\\s*${pkg}\\s*:`, 'm').test(pubspec)
  );
}

// findPackageRoot walks up from a folder to the nearest one that holds a pubspec.yaml (the Dart package that owns lib/ and tests/generated), stopping at
// stopAt when it is given (the workspace folder) and at the top of the file system. It returns undefined when there is none. exists is a parameter so the
// walk is tested without a disk.
export function findPackageRoot(startDir: string, exists: (p: string) => boolean, stopAt?: string): string | undefined {
  let dir = path.resolve(startDir);
  const stop = stopAt ? path.resolve(stopAt) : undefined;
  for (;;) {
    if (exists(path.join(dir, 'pubspec.yaml'))) {
      return dir;
    }
    if (stop && dir === stop) {
      return undefined;
    }
    const parent = path.dirname(dir);
    if (parent === dir) {
      return undefined;
    }
    dir = parent;
  }
}

/** A code lens on a generated file: where it goes and what it says. line is 0-based. */
export interface GeneratedLens {
  line: number;
  title: string;
  tooltip: string;
  /** The Dart place a block comes from; absent for the lens on the first line. */
  dartFile?: string;
  dartLine?: number;
}

// planGeneratedLenses decides the lenses of a .probe file: one "Dart source" lens over each block that has a source map entry, and, for a file in
// tests/generated, one on the first line that says it is generated and offers Regenerate. A hand-written file outside tests/generated has none.
export function planGeneratedLenses(text: string, filePath: string): GeneratedLens[] {
  const blocks = parseSourceMap(text);
  const generated = isInGeneratedFolder(filePath);
  if (!generated && blocks.length === 0) {
    return [];
  }
  const lenses: GeneratedLens[] = [];
  if (generated) {
    lenses.push({
      line: 0,
      title: '$(lock) Generated: edit the Dart source, then Regenerate',
      tooltip: 'flutter_probe_gen writes this file from the annotations in your Dart code; the next build overwrites it.',
    });
  }
  for (const b of blocks) {
    lenses.push({
      line: b.line,
      title: `$(go-to-file) ${b.file}:${b.dartLine}`,
      tooltip: `Open the Dart source of this block (${b.file}, line ${b.dartLine})`,
      dartFile: b.file,
      dartLine: b.dartLine,
    });
  }
  return lenses;
}

// resolveInside joins a package-relative path the generator wrote and refuses one that leaves the package (an absolute path or a ".." segment).
export function resolveInside(root: string, relative: string): string | undefined {
  const parts = relative.split(/[\\/]/);
  if (relative === '' || path.isAbsolute(relative) || /^[A-Za-z]:/.test(relative) || parts.includes('..')) {
    return undefined;
  }
  return path.join(root, ...parts);
}
