// What a view is drawn at most (src/host.js's measure, asuka_measure_max):
// a spinner at its 20 and a ring at the square it measured, whatever the
// frame the core gives them, so a stretched or grown one is centered at
// that size; a view that draws at its frame says nothing.
import { test } from "node:test";
import assert from "node:assert/strict";
import { Host } from "../src/host.js";
import { kinds } from "../src/views.js";
import { Kind } from "../src/ops.js";

// measure runs the host's measure of a view of kind within the
// constraints (NaN: none), as the core asks it through the shared
// buffer, and returns what it measured and what it said it's drawn at
// most (null: nothing).
function measure(kind, c = {}) {
  globalThis.window ??= {};
  const h = Object.create(Host.prototype);
  h.mem = { buffer: new ArrayBuffer(64) };
  h.ioPtr = 0;
  const said = [];
  h.core = { measureMax: (w, hh) => said.push([w, hh]) };
  h.nodes = new Map([[7, { id: 7, kind, impl: kinds[kind], el: null }]]);
  const { u32, f32 } = h.views();
  u32[2] = 7;
  f32[3] = c.width ?? NaN;
  f32[4] = c.height ?? NaN;
  f32[5] = c.availW ?? Infinity;
  f32[6] = c.availH ?? Infinity;
  h.measure();
  assert.ok(said.length <= 1, `said ${said.length} times`);
  return { size: [f32[3], f32[4]], max: said[0] ?? null };
}

test("a spinner is drawn at its 20, whatever its frame", () => {
  assert.deepEqual(measure(Kind.Activity), { size: [20, 20], max: [20, 20] });
  // A width of its own: its frame is that wide, the spinner still 20.
  assert.deepEqual(measure(Kind.Activity, { width: 50 }), { size: [50, 20], max: [20, 20] });
});

test("a ring is drawn at the square it measured", () => {
  assert.deepEqual(measure(Kind.ProgressRing), { size: [32, 32], max: [32, 32] });
  assert.deepEqual(measure(Kind.ProgressRing, { width: 60 }), { size: [60, 60], max: [60, 60] });
  assert.deepEqual(measure(Kind.ProgressRing, { height: 24 }), { size: [24, 24], max: [24, 24] });
});

test("a view drawn at its frame says nothing", () => {
  assert.equal(measure(Kind.View).max, null);
});
