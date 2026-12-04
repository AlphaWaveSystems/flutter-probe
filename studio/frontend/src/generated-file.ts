// What the window shows for a .probe file that flutter_probe_gen wrote from Dart annotations: a banner that says where it comes from, the Dart source
// of the block under the cursor, and what a regenerate answered. Pure: no DOM and no bindings, so the node tests run it. Every text is shown with
// textContent.

/** One block of a generated file, as GeneratedFileInfo answers. */
export interface GeneratedBlock {
  line: number; // 1-based line of the block header in the .probe file
  source: string; // "lib/screens/login.dart:12"
  file: string; // "lib/screens/login.dart"
  dartLine: number;
}

export interface GeneratedInfo {
  generated: boolean; // the file is in tests/generated: read-only, Save refuses it
  blocks: GeneratedBlock[];
}

/** The block that holds a line: the last header at or above it, or undefined above the first block (or when there are none). */
export function blockAtLine(blocks: readonly GeneratedBlock[], line: number): GeneratedBlock | undefined {
  let best: GeneratedBlock | undefined;
  for (const b of blocks) {
    if (b.line <= line && (best === undefined || b.line > best.line)) best = b;
  }
  return best;
}

/** The Dart place to jump to from a cursor line: the block that holds it, or the first block when the cursor is above all of them. */
export function jumpTarget(blocks: readonly GeneratedBlock[], line: number): GeneratedBlock | undefined {
  const at = blockAtLine(blocks, line);
  if (at) return at;
  return blocks.length > 0 ? [...blocks].sort((a, b) => a.line - b.line)[0] : undefined;
}

/** The distinct Dart files of a generated file, in the order they first appear. */
export function sourceFiles(blocks: readonly GeneratedBlock[]): string[] {
  const out: string[] = [];
  for (const b of blocks) if (!out.includes(b.file)) out.push(b.file);
  return out;
}

export interface Banner {
  /** Whether the banner is shown at all. */
  show: boolean;
  text: string;
  /** Whether "Open source" can do anything: there is a block to jump to. */
  canOpen: boolean;
}

/** The banner of the open file: nothing for a hand-written file; read-only text for a file in tests/generated; a plain pointer for a mapped file elsewhere. */
export function bannerFor(info: GeneratedInfo | undefined): Banner {
  if (!info || (!info.generated && info.blocks.length === 0)) return { show: false, text: "", canOpen: false };
  const files = sourceFiles(info.blocks);
  const from = files.length === 0 ? "the Dart annotations" : files.length === 1 ? files[0] : `${files[0]} and ${files.length - 1} more`;
  const text = info.generated
    ? `Generated from ${from}. Read-only: edit the @ProbeTest in the Dart file, then press Regenerate.`
    : `Blocks of this file come from ${from}. Open source jumps to the Dart line.`;
  return { show: true, text, canOpen: info.blocks.length > 0 };
}

/** The label of the Open source button: it names the Dart place the cursor's block comes from. */
export function openLabel(target: GeneratedBlock | undefined): string {
  return target ? `Open source (${target.source})` : "Open source";
}

export interface RegenerateAnswer {
  ok: boolean;
  output: string;
  message: string;
}

/** The toast for a finished regenerate: the message, and for a failure the last lines of the build output. */
export function regenerateToast(res: RegenerateAnswer, tailLines = 6): { kind: "success" | "error"; text: string } {
  if (res.ok) return { kind: "success", text: res.message || "Regenerated." };
  const tail = res.output
    .split("\n")
    .map((l) => l.trim())
    .filter((l) => l !== "")
    .slice(-tailLines)
    .join("\n");
  return { kind: "error", text: tail === "" ? res.message : `${res.message}\n${tail}` };
}
