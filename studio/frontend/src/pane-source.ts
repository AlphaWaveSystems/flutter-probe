// Which frame source the device pane uses for the connection, decided from what Studio answers (GetDeviceView). Nothing here touches the DOM, so the
// node tests run it directly. Studio asks again whenever the connection's client changes (a run's reconnect), so the same function also says when
// a mounted view has to go.

/** What GetDeviceView answers (the fields the pane reads). */
export interface ViewAnswer {
  enabled: boolean;
  url?: string;
  token?: string;
  /** Why this connection got the screenshot pane and not the device view, or "". */
  reason?: string;
  /** Why this connection cannot be recorded from Studio, or "". */
  recordBlock?: string;
}

/** The view that is mounted now, or null. */
export interface MountedView {
  url: string;
  token: string;
}

export interface PanePlan {
  /** "keep": leave the pane as it is. "mount": (re)mount the device view at `view`. "screenshots": no device view; the pane shows the frames Studio pushes. */
  action: "keep" | "mount" | "screenshots";
  view: MountedView | null;
  /** The line the pane shows for why clicks are not sent to the app, or "". */
  fallbackReason: string;
  /** Why Record is off for this connection, or "". */
  recordBlock: string;
}

/** Shown when Studio could not be asked, or said the view is on without saying where: the pane must not stay empty and silent. */
export const VIEW_UNAVAILABLE_NOTE =
  "Studio could not start the device view for this connection: clicks here are not sent to the app. Disconnect and connect again to try once more.";

/**
 * planPane decides what the pane does with Studio's answer. `answer` is null when the call itself failed.
 * A failed call while a view is mounted changes nothing (the view keeps working, or says itself that it lost its connection).
 */
export function planPane(answer: ViewAnswer | null, mounted: MountedView | null): PanePlan {
  if (!answer) {
    // recordBlock is "" here on purpose: when Studio could not be asked, nothing says the connection cannot be recorded, and Record stays on. That is
    // safe, because the recorder does not depend on the pane or on its source: StartRecording reads the connection's own client and refuses one that is
    // not a WebSocket client with the reason, before anything is recorded (studio/app.go, StartRecording; TestStartRecordingOverHTTPIsRefusedWhateverThePaneKnows).
    if (mounted) return { action: "keep", view: mounted, fallbackReason: "", recordBlock: "" };
    return { action: "screenshots", view: null, fallbackReason: VIEW_UNAVAILABLE_NOTE, recordBlock: "" };
  }
  const recordBlock = answer.recordBlock ?? "";
  if (!answer.enabled) {
    return { action: "screenshots", view: null, fallbackReason: answer.reason ?? "", recordBlock };
  }
  if (!answer.url || !answer.token) {
    return { action: "screenshots", view: null, fallbackReason: VIEW_UNAVAILABLE_NOTE, recordBlock };
  }
  if (mounted && mounted.url === answer.url && mounted.token === answer.token) {
    return { action: "keep", view: mounted, fallbackReason: "", recordBlock };
  }
  return { action: "mount", view: { url: answer.url, token: answer.token }, fallbackReason: "", recordBlock };
}

/** True when the window has to be told: the line under the toolbar or the reason Record is off changed. */
export function paneChanged(before: { note: string; recordBlock: string }, after: { note: string; recordBlock: string }): boolean {
  return before.note !== after.note || before.recordBlock !== after.recordBlock;
}

/**
 * latestAnswer asks Studio and hands the answer to `apply`, but only when no newer question was asked and `cancel` was not called while the
 * answer was on its way (a disconnect): the answer to an older question describes a connection that may be gone. `answer` is null when the call failed.
 */
export function latestAnswer(ask: () => Promise<ViewAnswer>, apply: (answer: ViewAnswer | null) => void): { sync: () => Promise<void>; cancel: () => void } {
  let seq = 0;
  return {
    sync: async () => {
      const mine = ++seq;
      let answer: ViewAnswer | null = null;
      try {
        answer = await ask();
      } catch (err) {
        console.warn("device view unavailable:", err);
      }
      if (mine !== seq) return;
      apply(answer);
    },
    cancel: () => {
      seq++;
    },
  };
}

/** What the pane does with a plan; each is DOM work, so it stays in device-stream.ts. */
export interface PaneActions {
  /** The window is connected and has a pane to put things in. An answer that comes after a disconnect is not applied. */
  ready: () => boolean;
  /** The view that is mounted now, or null. */
  mounted: () => MountedView | null;
  /** "keep": leave the pane. `answer` is null when Studio could not be asked (then nothing about the connection is learned). */
  keep: (plan: PanePlan, answer: ViewAnswer | null) => void;
  /** Takes the mounted view (if any) out of the pane. */
  drop: () => void;
  /** No device view: the pane shows the frames Studio pushes, with the reason in `plan.fallbackReason`. */
  showScreenshots: (plan: PanePlan) => void;
  /** Mounts the device view at `plan.view`. Runs after `drop`. */
  mount: (plan: PanePlan, view: MountedView) => void;
  /** After the connection ended: nothing is mounted any more and the pane says nothing. Runs after `drop`. */
  cleared: () => void;
}

/**
 * The pane's controller: `sync` asks Studio which frame source the connection has and applies the answer (only the newest answer, and none after
 * `unmount`); `unmount` ends the pane's view when the connection ends. The order matters and is tested here: a view is dropped before another is
 * mounted, and an answer to a question asked before the disconnect is dropped, not applied to the next connection.
 */
export function createPaneSync(ask: () => Promise<ViewAnswer>, actions: PaneActions): { sync: () => Promise<void>; unmount: () => void } {
  const latest = latestAnswer(ask, (answer) => {
    if (!actions.ready()) return; // disconnected while waiting
    const plan = planPane(answer, actions.mounted());
    if (plan.action === "keep") {
      actions.keep(plan, answer);
      return;
    }
    actions.drop();
    if (plan.action === "screenshots" || !plan.view) {
      actions.showScreenshots(plan);
      return;
    }
    actions.mount(plan, plan.view);
  });
  return {
    sync: latest.sync,
    unmount: () => {
      latest.cancel(); // an answer still on its way belongs to the connection that ended
      actions.drop();
      actions.cleared();
    },
  };
}
