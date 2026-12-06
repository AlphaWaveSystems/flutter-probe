import { expect, test } from "@playwright/test";
import { app, openStudio, workspace } from "./helpers";

// The device pane checks an insert with the parser: the text with the new step must hold exactly one step more than before (FP-312 review). The count
// comes from the Go parser through the bound method StepCount, so a step that the parser drops (outside every body) does not count.

test.describe("StepCount, the parser's count behind the device pane's insert check", () => {
  test.skip(!workspace, "STUDIO_WORKSPACE is not set (run scripts/studio-e2e-web.sh)");

  test("sc-01 the steps the parser keeps are counted, and the ones it drops are not", async ({ page }) => {
    await openStudio(page);
    const count = (src: string) => app<number>(page, "StepCount", src);
    expect(await count('test "t"\n  tap "A"\n  tap "B"\n')).toBe(2);
    expect(await count('TEST "t"\n  tap "A"\n')).toBe(1);
    expect(await count('test "t"\n  tap "A"\ntap "lost"\n')).toBe(1); // a step outside every body is dropped
    expect(await count('test "t"\n  repeat 2 times\n    tap "A"\n')).toBe(2);
    expect(await count('test "t"\n  tap "unterminated\n')).toBe(-1);
  });
});
