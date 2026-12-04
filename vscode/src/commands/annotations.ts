import * as fs from 'fs';
import * as path from 'path';
import * as vscode from 'vscode';
import {
  AnnotationKind,
  enclosingBlock,
  findGeneratedBlockLine,
  generatedPathFor,
  missingGenerator,
  parseSourceMap,
  REGENERATE_ARGS,
  REGENERATE_COMMAND,
  resolveInside,
} from '../annotations/annotatedTests';
import { getWorkspaceRoot } from '../config';
import { buildTestRun, getProbeCommand } from '../probe';
import { packageRootOf } from '../providers/annotationCodeLens';
import { runInTerminal } from '../terminal/probeTerminal';

// The commands behind the code lenses of annotation-driven tests. Not run in a real VS Code window yet (see the extension's README).

export function registerAnnotationCommands(context: vscode.ExtensionContext): void {
  context.subscriptions.push(
    vscode.commands.registerCommand('flutterprobe.runAnnotatedTest', runAnnotatedTest),
    vscode.commands.registerCommand('flutterprobe.regenerateAnnotatedTests', regenerateAnnotatedTests),
    vscode.commands.registerCommand('flutterprobe.openGeneratedTest', openGeneratedTest),
    vscode.commands.registerCommand('flutterprobe.openDartSource', openDartSource),
  );
}

// generatedFileOf is the generated file of a Dart file, and the package root it lives under.
function generatedFileOf(dartUri: vscode.Uri): { root: string; absolute: string } | undefined {
  const root = packageRootOf(dartUri.fsPath);
  if (!root) {
    return undefined;
  }
  const rel = generatedPathFor(path.relative(root, dartUri.fsPath).split(path.sep).join('/'));
  return rel ? { root, absolute: path.join(root, ...rel.split('/')) } : undefined;
}

async function offerRegenerate(message: string, dartUri: vscode.Uri): Promise<void> {
  const pick = await vscode.window.showWarningMessage(message, 'Regenerate');
  if (pick === 'Regenerate') {
    await regenerateAnnotatedTests(dartUri);
  }
}

// probe test has no per-test filter in this version: this runs the generated file that holds the test.
async function runAnnotatedTest(dartUri?: vscode.Uri): Promise<void> {
  const uri = dartUri ?? vscode.window.activeTextEditor?.document.uri;
  if (!uri) {
    vscode.window.showWarningMessage('Open a Dart file with a @ProbeTest.');
    return;
  }
  const generated = generatedFileOf(uri);
  if (!generated) {
    vscode.window.showWarningMessage('Only a Dart file below lib/ of a Dart package (a folder with pubspec.yaml) is built into tests.');
    return;
  }
  if (!fs.existsSync(generated.absolute)) {
    await offerRegenerate('The generated test file does not exist yet.', uri);
    return;
  }
  const run = buildTestRun(generated.absolute);
  runInTerminal('Probe: Test', getProbeCommand(), run.args, getWorkspaceRoot() ?? generated.root, run.env);
}

// regenerateAnnotatedTests runs the fixed build (dart run build_runner build) in the Dart package of the file. Nothing from a file reaches the command.
async function regenerateAnnotatedTests(uri?: vscode.Uri): Promise<void> {
  const target = uri ?? vscode.window.activeTextEditor?.document.uri;
  const root = target ? packageRootOf(target.fsPath) : undefined;
  if (!root) {
    vscode.window.showWarningMessage('No Dart package found: open a file of the Flutter project (the folder with pubspec.yaml).');
    return;
  }
  let missing: string[];
  try {
    missing = missingGenerator(fs.readFileSync(path.join(root, 'pubspec.yaml'), 'utf-8'));
  } catch (err) {
    vscode.window.showErrorMessage(`Cannot read pubspec.yaml: ${err instanceof Error ? err.message : String(err)}`);
    return;
  }
  if (missing.length > 0) {
    vscode.window.showWarningMessage(
      `Nothing was run: pubspec.yaml does not list ${missing.join(', ')} (flutter_probe_annotation is a dependency; flutter_probe_gen and build_runner are dev_dependencies).`,
    );
    return;
  }
  runInTerminal('Probe: Generate', REGENERATE_COMMAND, [...REGENERATE_ARGS], root, {});
}

async function openGeneratedTest(uri?: vscode.Uri, kind?: AnnotationKind, name?: string): Promise<void> {
  const dartUri = uri ?? vscode.window.activeTextEditor?.document.uri;
  const generated = dartUri ? generatedFileOf(dartUri) : undefined;
  if (!dartUri) {
    vscode.window.showWarningMessage('Open a Dart file with a @ProbeTest.');
    return;
  }
  if (!generated) {
    vscode.window.showWarningMessage('Only a Dart file below lib/ of a Dart package is built into tests.');
    return;
  }
  if (!fs.existsSync(generated.absolute)) {
    await offerRegenerate('The generated test file does not exist yet.', dartUri);
    return;
  }
  const doc = await vscode.workspace.openTextDocument(vscode.Uri.file(generated.absolute));
  const line = kind ? findGeneratedBlockLine(doc.getText(), kind, name) : undefined;
  const pos = new vscode.Position(line ?? 0, 0);
  await vscode.window.showTextDocument(doc, { selection: new vscode.Range(pos, pos), preview: false });
}

// openDartSource opens the Dart place a block of a generated file comes from. With no arguments (the command palette) it uses the block under the cursor.
async function openDartSource(probeUri?: vscode.Uri, dartFile?: string, dartLine?: number): Promise<void> {
  let uri = probeUri;
  let file = dartFile;
  let line = dartLine;
  if (!uri || !file || !line) {
    const editor = vscode.window.activeTextEditor;
    if (!editor || editor.document.languageId !== 'probescript') {
      vscode.window.showWarningMessage('Put the cursor in a block of a generated .probe file.');
      return;
    }
    uri = editor.document.uri;
    const block = enclosingBlock(parseSourceMap(editor.document.getText()), editor.selection.active.line);
    if (!block) {
      vscode.window.showWarningMessage('This block has no "# Source:" comment: it is not generated from Dart annotations.');
      return;
    }
    file = block.file;
    line = block.dartLine;
  }
  const root = packageRootOf(uri.fsPath) ?? getWorkspaceRoot();
  const target = root ? resolveInside(root, file) : undefined;
  if (!target || !fs.existsSync(target)) {
    vscode.window.showWarningMessage(`The Dart source ${file} was not found in the package.`);
    return;
  }
  const doc = await vscode.workspace.openTextDocument(vscode.Uri.file(target));
  const pos = new vscode.Position(Math.max(0, Math.min(line - 1, doc.lineCount - 1)), 0);
  await vscode.window.showTextDocument(doc, { selection: new vscode.Range(pos, pos), preview: false });
}
