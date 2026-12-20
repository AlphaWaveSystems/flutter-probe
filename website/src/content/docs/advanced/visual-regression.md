---
title: Visual Regression Testing
description: Screenshot-based visual regression testing with configurable thresholds.
---

FlutterProbe includes screenshot-based visual regression testing that compares current screenshots against baseline images to detect unintended visual changes.

## How It Works

1. **Baseline capture** — On the first run, screenshots are saved as baseline images
2. **Comparison** — On subsequent runs, new screenshots are compared pixel-by-pixel against the baselines
3. **Diff reporting** — If the difference exceeds the configured threshold, the test fails with a visual diff

## Taking Screenshots

Use the `take screenshot` command in your tests:

```
test "checkout page looks correct"
  open the app
  tap "Cart"
  tap "Checkout"
  wait for the page to load
  take screenshot "checkout_page"
```

Screenshots are saved as PNG files in the `reports/screenshots/` directory.

## What a screenshot shows

The agent can only draw the Flutter surface: the on-screen keyboard, the status bar, a permission sheet or a system
dialog is a native layer on top of the app and is not in that picture. A test that failed because the keyboard covered
a button therefore used to leave a failure frame with the button in plain view. On a local simulator or emulator,
`take screenshot` and the failure frame of a failed test (and so the HTML report, the JSON report and the MCP
`take_screenshot` result) are now the **device's whole screen** (`xcrun simctl io <udid> screenshot`,
`adb exec-out screencap`), taken after the app has settled and its scheduled frames have run (a radio's dot, an ink ripple), within about 3 seconds in all; a screen that never stops animating is taken when that time is up. A device baseline recorded before this wait existed may hold a picture taken mid-animation; if a compare starts failing after the upgrade, record the device baselines again.

| `--screenshot-source` (`defaults.screenshot_source`) | `take screenshot`, failure frame | `compare screenshot` |
|---|---|---|
| `auto` (default) | simulator, emulator: the device's whole screen; physical device, cloud: the Flutter surface | the Flutter surface, unless the baseline was recorded from the device screen |
| `device` | the device's whole screen wherever a tool can take it (also an Android phone); a physical iPhone and a cloud run fall back to the surface and say so | the device's whole screen |
| `app` | the Flutter surface only (what every earlier version did) | the Flutter surface |

The Flutter surface is also the fallback when the device capture fails: a tool error, a timeout, or a picture that is
all black (a screen that is off or locked, or an app that marks its window secure, which Android captures as black). The
step still gets a picture and the output says why it is the surface. A surface-only picture taken while the keyboard is up
says that the keyboard is not in it (the agent reports the keyboard height; an older agent says nothing). `take screenshot ... of <selector>`
and the pictures sent to an AI provider (`with ai`, `--analyze`) are always the Flutter surface: a crop and a redaction work in the
surface's own coordinates, and `ai.redact` cannot mask a native layer.

Every `take screenshot` prints a line with the file and what it shows, the JSON report lists
`frames: [{path, source: "device" | "app", note}]` beside `artifacts`, and the HTML report prints the same under each picture.

A device picture has the status bar (a clock), the home indicator and, on a notched phone, the notch area, and its size is the
device's pixel size, not the Flutter view's. That is why `compare screenshot` does not switch by itself.

### Baselines and the capture source

A baseline is compared with a capture of the kind it was recorded from, so nothing mismatches silently:

- A baseline with no `<name>.png.meta.json` beside it (every baseline recorded before this setting existed, and any baseline you
  commit yourself) is the **app surface**. It keeps being compared with the surface, under `auto` and under `app`.
- A baseline recorded under `--screenshot-source device` has `{"source":"device","width":...,"height":...}` in that file. It is
  compared with the device screen, under `auto` as well.
- Asking for the other kind (`--screenshot-source device` against a surface baseline, `app` against a device baseline) fails the
  step and says so, instead of reporting a large pixel difference. So does running where the recorded kind cannot be captured (a
  device baseline on a physical iPhone or in a cloud run) or when the device capture fails.
- To switch a baseline, delete the `.png` (and its `.meta.json`) and run the step again with the source you want: the first run records it.
- `compare screenshot ... of <selector>` is a crop of the surface, so its baseline is a surface baseline.
- A failed comparison of two pictures of different sizes says so (the baseline is WxH and the capture is W2xH2). It is the sign of a baseline
  taken another way or on another device.
- Device pictures carry the clock of the status bar: a comparison across a minute change differs by a few pixels, well inside the default
  threshold, but a strict `within 100 percent` on a device baseline will fail. Set the simulator's status bar (`xcrun simctl status_bar`) or use the surface for pixel-exact checks.

## Comparing Screenshots

`compare screenshot` is the verb that actually runs the regression check. The first run
establishes the baseline; every later run compares against it and fails the step when the diff
exceeds the configured threshold:

```
test "checkout page has not changed"
  tap "Checkout"
  wait for the page to load
  compare screenshot "checkout_page"
```

### Element-scoped comparison

Add `of <selector>` to crop the comparison to one widget's on-screen bounds — both the baseline
and every later actual image are just that widget's region, not the full screen. Useful when the
rest of the screen legitimately changes (timestamps, feeds) but one component must stay
pixel-stable:

```
compare screenshot "total_price" of "Total"
compare screenshot "avatar" of #profile_avatar
```

`take screenshot "price" of "Price Label"` does the same for a plain screenshot: the full picture is saved as
always, and the picture cropped to the widget is saved next to it as `<name>_cropped.png`.

The agent measures a widget in logical pixels and the picture is in physical ones (a phone with a pixel
ratio of 3 has three picture pixels to a logical one, an Android phone often 2.625 or 2.75), so the crop scales the
widget's box onto the picture: the picture's size over the screen's logical size, both from the agent's answer to the
capture. The region is rounded outward to whole pixels, so it always holds the whole widget; a widget partly off the
screen gives its visible part, and one wholly off the screen, or with no size, fails the step. From `probe_agent` 0.35.0 the
box of a widget under a paint transform (a scale, a rotation) is the upright rectangle around where it is drawn; before, it
was the widget's untransformed size at its transformed corner. The agent has to report
the screen's size, which `probe_agent` does from 0.26.0: with an older one the step fails and says to update the
package, because a region cut at the wrong scale is another part of the screen. **Baselines of an `of` comparison
recorded before this fix** (0.34.0, on a device whose pixel ratio is not 1) hold the wrong region: delete them so the
next run records the widget's real picture.

### Match percentage

`within N percent` says how much of the picture must be unchanged for the step to pass, a number above 0 up to 100.
`within 95 percent` allows 5 percent of the pixels to differ (a pixel differs when its color moves by more than
`pixel_delta`); `within 100 percent` allows none. It replaces the `visual.threshold` of `probe.yaml` for that step only:

```
compare screenshot "home" within 95 percent
compare screenshot "banner" of #banner within 99 percent
```

A failed step says how much matched: `visual regression: "home" matches 93.00% of the pixels, needs at least 95%`.
(`within 5 seconds` is still the step timeout, on every step; only `within N percent` after a `compare screenshot` is a match percentage.)

### Explicit baseline path

By default the baseline is `visual-baselines/<name>.png`. `against "<path>"` names the reference image yourself, for
instance one per platform or one that is kept with the feature:

```
compare screenshot "home" against "baselines/ios/home.png"
compare screenshot "home" of "Header" against "baselines/header" within 98 percent
```

The path is relative to the project folder (where `probe test` runs) and ends in `.png`; `.png` is added when there
is no extension. An absolute path, a path that leaves the project folder with `..`, and any other extension are
errors, and a value read from a page cannot be used in it. Like a named baseline, the file is written on the first
run (with its folders) when it does not exist; delete it to take a new one. The clauses go in this order:
`of`, `against`, `within`.

Any comparison in which a pixel differs writes a diff image to `reports/visual-diff/` showing exactly which pixels
changed (a comparison with no differing pixel writes none). The image is listed with the test's screenshots, so the HTML
report shows it next to them, for a failed comparison and for one that passed under the threshold; the failure message
still names its path.

### A missing baseline

A baseline image that does not exist is created from the current screenshot, and the step passes because there is
nothing to compare with. Probe says so on every such step, on standard error (the MCP tools return it in `warnings`):

```
⚠  compare screenshot "home": there was no baseline image, so this screenshot was saved as visual-baselines/home.png and NOTHING WAS COMPARED; ...
```

That is the right behavior while you record baselines and the wrong one in CI, where a baseline nobody committed
makes every run pass. Maestro's `assertScreenshot` fails there. To get the same, set `visual.require_baseline` in
`probe.yaml` or pass `--visual-require-baseline`: a `compare screenshot` whose baseline file does not exist then fails
with `visual: no baseline image at <path>` and writes nothing. Record the baselines with a run without the setting and
commit them.

```yaml
visual:
  require_baseline: true   # default: false
```

```bash
probe test tests/ --visual-require-baseline
```

A migrated Maestro `assertScreenshot` becomes a `compare screenshot ... against "<path>"`, so a Maestro flow that relied
on the failure of a missing reference image needs this setting to behave the same.

## Configuration

### Threshold

The maximum allowed pixel difference as a percentage. If the diff exceeds this value, the test fails.

```yaml
# probe.yaml
visual:
  threshold: 0.5    # 0.5% — default
```

Or via CLI flag:

```bash
probe test tests/ --visual-threshold 0.5
```

### Pixel Delta

The per-pixel color delta tolerance. Small differences (e.g., anti-aliasing) below this value are ignored.

```yaml
visual:
  pixel_delta: 8    # default
```

Or via CLI flag:

```bash
probe test tests/ --visual-pixel-delta 8
```

## Typical Workflow

1. **Create baseline** — Run tests the first time to capture baseline screenshots
2. **Make changes** — Update your app UI
3. **Run tests** — Visual regression detects differences against the baseline
4. **Review diffs** — Check if changes are intentional
5. **Update baseline** — If changes are expected, re-run to update the baselines

## Tips

- Use a consistent device/simulator for baselines (different screen sizes produce different screenshots)
- Set a reasonable threshold — too low causes false positives from rendering differences, too high misses real regressions
- Run visual regression tests on a single platform first, then expand
- Screenshots are captured by the Dart agent directly (no external tools needed)
