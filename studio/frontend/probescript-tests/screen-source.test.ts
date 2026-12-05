import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { screenItemsSource } from "../src/probescript/screen-source.ts";

const items = (n: number) => ({ texts: [`t${n}`], keys: [] });

describe("screenItemsSource", () => {
  it("keeps one answer for the ttl and shares one request between callers", async () => {
    let calls = 0;
    let t = 0;
    const src = screenItemsSource(async () => items(++calls), { ttlMs: 1000, now: () => t });
    const [a, b] = await Promise.all([src.get(), src.get()]);
    assert.deepEqual(a, items(1));
    assert.deepEqual(b, items(1));
    t = 999;
    assert.deepEqual(await src.get(), items(1));
    t = 1000;
    assert.deepEqual(await src.get(), items(2));
    assert.equal(calls, 2);
  });
  it("an unreadable screen is undefined, and the next ask tries again", async () => {
    let calls = 0;
    const src = screenItemsSource(async () => {
      if (++calls === 1) throw new Error("not connected");
      return items(calls);
    });
    assert.equal(await src.get(), undefined);
    assert.deepEqual(await src.get(), items(2));
  });
  it("forget drops the answer, and an answer asked for before it is not kept", async () => {
    let release: (v: ReturnType<typeof items>) => void = () => {};
    let calls = 0;
    const src = screenItemsSource(() => {
      calls++;
      return calls === 1 ? new Promise((r) => (release = r)) : Promise.resolve(items(calls));
    });
    const first = src.get();
    src.forget();
    release(items(1));
    assert.equal(await first, undefined); // the device it was read from is gone
    assert.deepEqual(await src.get(), items(2));
    assert.equal(calls, 2);
  });
});
