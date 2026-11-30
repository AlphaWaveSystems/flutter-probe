#!/usr/bin/env node
// Records website/public/media/studio-pairing.html (the motion graphic of pairing a phone with Studio by a code) to video.
//
//   node scripts/studio-pairing-video.mjs
//
// Needs Playwright (the one in studio/e2e-web: run `npm ci` there once, then `npx playwright install chromium`) and ffmpeg.
// Writes next to the page: studio-pairing.mp4 (H.264, for the website), studio-pairing.gif (for the README and places that cannot play a video)
// and studio-pairing-poster.png (the frame shown before the video plays).
import { createRequire } from "node:module";
import { execFileSync } from "node:child_process";
import { mkdtempSync, copyFileSync, readdirSync, rmSync, existsSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const root = resolve(here, "..");
const mediaDir = join(root, "website", "public", "media");
const page = join(mediaDir, "studio-pairing.html");
const requireFromE2E = createRequire(join(root, "studio", "e2e-web", "package.json"));

let chromium;
try {
  ({ chromium } = requireFromE2E("@playwright/test"));
} catch {
  console.error("Playwright was not found. Run `npm ci` in studio/e2e-web, then `npx playwright install chromium`.");
  process.exit(1);
}
try {
  execFileSync("ffmpeg", ["-version"], { stdio: "ignore" });
} catch {
  console.error("ffmpeg was not found on the PATH.");
  process.exit(1);
}

const work = mkdtempSync(join(tmpdir(), "studio-pairing-"));
try {
  const browser = await chromium.launch();
  const context = await browser.newContext({ viewport: { width: 1280, height: 720 }, recordVideo: { dir: work, size: { width: 1280, height: 720 } } });
  const p = await context.newPage();
  await p.goto(pathToFileURL(page).href);
  const seconds = await p.evaluate(() => window.__duration);
  await p.waitForTimeout(Math.ceil((seconds + 0.8) * 1000));
  await context.close(); // the video is written when the context closes
  await browser.close();

  const webm = readdirSync(work).find((f) => f.endsWith(".webm"));
  if (!webm) throw new Error("no video was recorded");
  const src = join(work, webm);
  const mp4 = join(mediaDir, "studio-pairing.mp4");
  const gif = join(mediaDir, "studio-pairing.gif");
  const poster = join(mediaDir, "studio-pairing-poster.png");

  // The recording starts a moment before the page draws its first frame: cut that off, so the video begins on the title card.
  execFileSync("ffmpeg", ["-y", "-loglevel", "error", "-ss", "0.5", "-i", src, "-t", String(seconds), "-c:v", "libx264", "-pix_fmt", "yuv420p", "-crf", "22", "-r", "30", "-movflags", "+faststart", "-an", mp4]);
  execFileSync("ffmpeg", ["-y", "-loglevel", "error", "-i", mp4, "-vf", "fps=12,scale=800:-1:flags=lanczos,split[s0][s1];[s0]palettegen=max_colors=96[p];[s1][p]paletteuse=dither=bayer:bayer_scale=4", "-loop", "0", gif]);
  execFileSync("ffmpeg", ["-y", "-loglevel", "error", "-ss", "11.9", "-i", mp4, "-frames:v", "1", poster]);
  for (const f of [mp4, gif, poster]) if (!existsSync(f)) throw new Error(`missing output ${f}`);
  console.log("wrote", mp4, gif, poster);
} finally {
  rmSync(work, { recursive: true, force: true });
}
