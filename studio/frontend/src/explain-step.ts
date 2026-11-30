// Explain this failed step: advice from the AI provider on the one failed step of the last run. The decisions are here, as plain
// functions, so they can be tested without a browser; main.ts only wires them to the page.
//
// The contract is Studio's, not the window's: the preview call returns an id for the exact request it showed, and the send takes that id
// and nothing else (no text and no destination from this side). Whether the preview must be shown first is also Studio's answer
// (needsConfirm): always for a hosted destination, once per session for one on this machine. This side keeps no confirmation of its own.

export interface ExplainStepPreview {
  id: string;
  destination: string; // "qwen3-coder:30b, on this machine": the provider and model, never an endpoint
  hosted: boolean; // not this machine
  needsConfirm: boolean; // show the preview and ask before sending
  step: string;
  text: string;
}

export interface ExplainStepResult {
  destination: string;
  hosted: boolean;
  step: string; // the step the answer is for
  advice?: string;
  stopped?: string; // a fixed sentence from Studio, never the provider's own text
  file?: string; // where the step is, for the jump to its line
  line?: number;
}

export type ExplainStepOutcome = { kind: "cancelled" } | { kind: "stale" } | { kind: "result"; result: ExplainStepResult };

export interface ExplainStepDeps {
  preview(): Promise<ExplainStepPreview>;
  /** Shows the preview and resolves true on Send, false on Cancel. */
  confirm(p: ExplainStepPreview): Promise<boolean>;
  /** Asks the provider. It is given the id of the preview and nothing else. */
  send(id: string): Promise<ExplainStepResult>;
}

/**
 * One explanation at a time. An explanation belongs to the state it was started in: a new run, a change of workspace, settings or key,
 * or a newer explanation makes an older one stale, and a stale one shows nothing and, if it has not been sent yet, is never sent.
 */
export class ExplainStepSession {
  private busy = false;
  private generation = 0;

  /** Drops the explanation in flight, if any, and makes the next one possible at once. */
  invalidate(): void {
    this.generation++;
    this.busy = false;
  }

  get running(): boolean {
    return this.busy;
  }

  /**
   * Preview first, then the request, and the request only after Send when Studio asks for the preview to be shown. A second call while
   * one is running does nothing, so one press cannot make two previews or two requests. After every wait the explanation checks that it
   * is still the current one: when it is not, it returns "stale", and nothing more is sent.
   */
  async run(deps: ExplainStepDeps): Promise<ExplainStepOutcome | null> {
    if (this.busy) return null;
    const mine = ++this.generation;
    this.busy = true;
    try {
      const p = await deps.preview();
      if (mine !== this.generation) return { kind: "stale" };
      if (p.needsConfirm) {
        const sent = await deps.confirm(p);
        if (mine !== this.generation) return { kind: "stale" };
        if (!sent) return { kind: "cancelled" };
      }
      const result = await deps.send(p.id);
      if (mine !== this.generation) return { kind: "stale" };
      return { kind: "result", result };
    } catch (err) {
      if (mine !== this.generation) return { kind: "stale" }; // an error for an explanation that was dropped is not shown
      throw err;
    } finally {
      if (mine === this.generation) this.busy = false;
    }
  }
}

export type StepCardRow = { kind: "step" | "advice" | "stopped" | "empty"; label?: string; text: string };

export interface StepCardModel {
  title: string; // always "Advisory"
  destination: string;
  place: "local" | "hosted";
  disclaimer: string;
  rows: StepCardRow[];
  file?: string; // only for the jump to the line
  line?: number;
}

export const STEP_ADVISORY_DISCLAIMER = "Advice written by a model from this step's failure text. It changes nothing: the step stays failed, and nothing was edited, saved or run.";

/** What the card shows. Every string in it is set with textContent. A result with a stopped sentence shows that sentence and no advice. */
export function explainStepCardModel(r: ExplainStepResult): StepCardModel {
  const rows: StepCardRow[] = [];
  if (r.step) rows.push({ kind: "step", label: "Step", text: r.step });
  if (r.stopped) rows.push({ kind: "stopped", text: r.stopped });
  else if (r.advice) rows.push({ kind: "advice", label: "Why it probably failed", text: r.advice });
  else rows.push({ kind: "empty", text: "The model gave no advice." });
  return { title: "Advisory", destination: r.destination, place: r.hosted ? "hosted" : "local", disclaimer: STEP_ADVISORY_DISCLAIMER, rows, file: r.file, line: r.line };
}

/** The wording of the preview dialog: where it goes, and whether it is shown every time. */
export function explainStepPreviewNote(p: { destination: string; hosted: boolean }): string {
  const base = `This is what Explain this step would send to ${p.destination} (${p.hosted ? "hosted, not this machine" : "on this machine"}), with credentials redacted. Nothing is sent until you press Send.`;
  return p.hosted ? base + " This destination is not this machine, so you see this before every Explain this step." : base + " You see this again when the destination changes.";
}
