// Where the editor gets the screen's selectors from (FP-270). The editor asks when a suggestion list opens, and a list can open on every
// keystroke, so one answer is kept for a moment and one request is shared by every caller waiting for it. A screen that cannot be read (no device,
// an older agent, a timeout) is no suggestions, never an error in the editor.

import type { ScreenItems } from "./screen-completions.ts";

export const SCREEN_TTL_MS = 1500;

export function screenItemsSource(
  fetchItems: () => Promise<ScreenItems>,
  options: { ttlMs?: number; now?: () => number } = {},
): { get(): Promise<ScreenItems | undefined>; forget(): void } {
  const ttl = options.ttlMs ?? SCREEN_TTL_MS;
  const now = options.now ?? Date.now;
  let cached: { at: number; items: ScreenItems } | undefined;
  let pending: Promise<ScreenItems | undefined> | undefined;
  let generation = 0; // bumped by forget(): an answer that was asked for before it is not kept
  return {
    get() {
      if (cached && now() - cached.at < ttl) return Promise.resolve(cached.items);
      if (pending) return pending;
      const mine = generation;
      pending = fetchItems().then(
        (items) => {
          if (mine !== generation) return undefined; // forget() ran meanwhile: this answer is of the old screen, and `pending` is not ours any more
          cached = { at: now(), items };
          pending = undefined;
          return items;
        },
        () => {
          if (mine === generation) pending = undefined;
          return undefined;
        },
      );
      return pending;
    },
    /** The screen changed under the cache (a connection ended or a device was picked): the next ask reads it again. */
    forget() {
      generation++;
      cached = undefined;
      pending = undefined;
    },
  };
}
