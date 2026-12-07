// What the device pane says when a click in it does not reach the app, and what that means for a recording. Nothing here touches the DOM, so the
// node tests run it directly. The sentences are fixed text, never built from anything the device sent.

/** What the pane knows about the way it is connected. */
export interface PaneInput {
  /** Why this connection got the screenshot pane and not the device view (from Studio), or "" (the device view is used, or it was turned off). */
  fallbackReason: string;
  /** The device view is mounted for this connection. */
  viewMounted: boolean;
  /** The state the view reports: "connected", "taken" (another window took it over) or anything else (connecting, closed, an error). */
  status: string;
  /** The hub says the agent has the input calls (taps, swipes, typing); null until the hub has said. */
  input: boolean | null;
}

/** The sentence that says why clicks here are not sent to the app, or "" when they are. */
export function paneNote(p: PaneInput): string {
  if (p.fallbackReason) return p.fallbackReason;
  if (!p.viewMounted) return "";
  if (p.status === "taken") {
    return "Another window took the device view over: clicks here are not sent to the app until you press Reconnect in the pane.";
  }
  if (p.status !== "connected") {
    return "The device view lost its connection: clicks here are not sent to the app until it is back.";
  }
  if (p.input === false) {
    return "This pane only shows the device: the app's flutter_probe_agent is older than 0.26.0, so clicks are not sent. Update the agent to click here.";
  }
  return "";
}

/**
 * The line shown while a recording is on and clicks in the pane do not reach the app. The pane has no signal for whether the app's connection is up,
 * so it never says taps on the device are recorded: it says when they are. "ending": Studio ends the recording (the connection cannot be recorded).
 */
export function recordingNote(note: string, ending = false): string {
  if (ending) {
    return `Recording: ${note} This connection cannot be recorded from Studio, so the recording ends and what was recorded so far is kept.`;
  }
  return `Recording: ${note} Clicks in this pane are not recorded; taps made on the device itself are recorded while the app's connection is up.`;
}

/** What the window does when Studio says a recording ended: nothing if none is on here; otherwise it takes the recorded steps and says why, in words. */
export async function handleRecorderEnded(recording: boolean, reason: string, deps: { finish: () => Promise<void>; say: (message: string) => void }): Promise<void> {
  if (!recording) return;
  await deps.finish();
  deps.say(recordingEndedNote(reason));
}

/** The line shown when a recording ended without a Stop from the person (Studio says why with a short reason; "http" is a restart that reconnected over HTTP). */
export function recordingEndedNote(reason: string): string {
  if (reason === "http") {
    return "Recording stopped: the app was restarted and the connection is now over HTTP, which Studio cannot record from. What was recorded so far is kept in the editor.";
  }
  return "Recording stopped: the connection can no longer be recorded. What was recorded so far is kept in the editor.";
}
