import * as fs from 'fs';
import * as path from 'path';
import * as vscode from 'vscode';
import {
  AnnotatedItem,
  findAnnotatedItems,
  findPackageRoot,
  generatedPathFor,
  generatedState,
  GeneratedState,
  planGeneratedLenses,
} from '../annotations/annotatedTests';

// Two code lens providers for annotation-driven tests (flutter_probe_annotation, flutter_probe_gen):
//   - over the @ProbeTest / ProbeTest( / @ProbeSuite / @ProbeCompositeTest of a Dart file: Run (the generated file), Regenerate and Open generated;
//     over a ProbeRecipe: Open generated;
//   - over each block of a generated .probe file: the Dart place it comes from (Go to source), and a line that says the file is generated.
// The decisions are in annotations/annotatedTests.ts (tested under node); this file only turns them into CodeLens objects and reads two file times.
// It has not been run in a real VS Code window (see the extension's README).

function stat(file: string): fs.Stats | undefined {
  try {
    return fs.statSync(file);
  } catch {
    return undefined;
  }
}

/** The Dart package that owns a file: the nearest folder with a pubspec.yaml, not above the workspace folder it is in. */
export function packageRootOf(file: string): string | undefined {
  const ws = vscode.workspace.getWorkspaceFolder(vscode.Uri.file(file))?.uri.fsPath;
  return findPackageRoot(path.dirname(file), p => stat(p) !== undefined, ws);
}

export class AnnotatedDartCodeLensProvider implements vscode.CodeLensProvider {
  private readonly changed = new vscode.EventEmitter<void>();
  readonly onDidChangeCodeLenses = this.changed.event;

  constructor(context: vscode.ExtensionContext) {
    // A build writes the generated files; the lenses show "stale" or "missing" from their times, so they are asked again.
    const watcher = vscode.workspace.createFileSystemWatcher('**/tests/generated/**/*.probe');
    watcher.onDidCreate(() => this.changed.fire());
    watcher.onDidChange(() => this.changed.fire());
    watcher.onDidDelete(() => this.changed.fire());
    context.subscriptions.push(watcher, this.changed, vscode.workspace.onDidSaveTextDocument(() => this.changed.fire()));
  }

  provideCodeLenses(document: vscode.TextDocument): vscode.CodeLens[] {
    if (document.languageId !== 'dart' || document.uri.scheme !== 'file') {
      return [];
    }
    const text = document.getText();
    if (!text.includes('Probe')) {
      return [];
    }
    const items = findAnnotatedItems(text);
    if (items.length === 0) {
      return [];
    }
    const file = document.uri.fsPath;
    const root = packageRootOf(file);
    const rel = root ? path.relative(root, file).split(path.sep).join('/') : undefined;
    const generatedRel = rel ? generatedPathFor(rel) : undefined;
    const state = generatedRel && root ? stateOf(file, path.join(root, ...generatedRel.split('/'))) : undefined;

    const lenses: vscode.CodeLens[] = [];
    for (const item of items) {
      const range = new vscode.Range(item.line, 0, item.line, 0);
      lenses.push(...lensesFor(item, range, document.uri, state, generatedRel !== undefined));
    }
    return lenses;
  }
}

function stateOf(source: string, generated: string): GeneratedState | undefined {
  const s = stat(source);
  if (!s) {
    return undefined;
  }
  return generatedState(s.mtimeMs, stat(generated)?.mtimeMs);
}

function lensesFor(
  item: AnnotatedItem,
  range: vscode.Range,
  uri: vscode.Uri,
  state: GeneratedState | undefined,
  buildable: boolean,
): vscode.CodeLens[] {
  if (!buildable) {
    // A Dart file outside lib/ is not built by flutter_probe_gen: the annotation does nothing there.
    return [new vscode.CodeLens(range, {
      title: '$(warning) Not generated: only files under lib/ are built',
      command: '',
      tooltip: 'flutter_probe_gen reads the Dart files below lib/ and writes tests/generated/<path>.probe',
    })];
  }
  const lenses: vscode.CodeLens[] = [];
  const regenerate = (title: string, tooltip: string) =>
    new vscode.CodeLens(range, { title, command: 'flutterprobe.regenerateAnnotatedTests', arguments: [uri], tooltip });
  const open = new vscode.CodeLens(range, {
    title: '$(go-to-file) Open generated',
    command: 'flutterprobe.openGeneratedTest',
    arguments: [uri, item.kind, item.name],
    tooltip: 'Open the .probe file flutter_probe_gen wrote for this file, at this block (read-only: edit the Dart source)',
  });

  if (item.kind === 'recipe') {
    lenses.push(open);
    return lenses;
  }
  if (state === 'missing') {
    lenses.push(regenerate('$(sync) Regenerate (not generated yet)', 'Run dart run build_runner build to write the .probe file'));
    return lenses;
  }
  lenses.push(new vscode.CodeLens(range, {
    title: '$(play) Run generated',
    command: 'flutterprobe.runAnnotatedTest',
    arguments: [uri, item.name],
    tooltip: 'Run the generated .probe file of this Dart file (probe test has no per-test filter, so every test of the file runs)',
  }));
  lenses.push(regenerate(
    state === 'stale' ? '$(sync) Regenerate (the Dart file is newer)' : '$(sync) Regenerate',
    'Run dart run build_runner build to write the .probe files from the annotations',
  ));
  lenses.push(open);
  return lenses;
}

export class GeneratedProbeCodeLensProvider implements vscode.CodeLensProvider {
  private readonly changed = new vscode.EventEmitter<void>();
  readonly onDidChangeCodeLenses = this.changed.event;

  constructor(context: vscode.ExtensionContext) {
    context.subscriptions.push(this.changed, vscode.workspace.onDidChangeTextDocument(() => this.changed.fire()));
  }

  provideCodeLenses(document: vscode.TextDocument): vscode.CodeLens[] {
    if (document.languageId !== 'probescript' || document.uri.scheme !== 'file') {
      return [];
    }
    return planGeneratedLenses(document.getText(), document.uri.fsPath).map(l => {
      const range = new vscode.Range(l.line, 0, l.line, 0);
      if (l.dartFile !== undefined && l.dartLine !== undefined) {
        return new vscode.CodeLens(range, {
          title: l.title,
          command: 'flutterprobe.openDartSource',
          arguments: [document.uri, l.dartFile, l.dartLine],
          tooltip: l.tooltip,
        });
      }
      return new vscode.CodeLens(range, {
        title: l.title,
        command: 'flutterprobe.regenerateAnnotatedTests',
        arguments: [document.uri],
        tooltip: l.tooltip,
      });
    });
  }
}
