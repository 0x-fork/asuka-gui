// Views' effects (src/effect.js, src/effectfit.js): the Effect prop's
// bytes, and how the fallback (no HTML-in-Canvas) tells what a program
// does from its outputs: a color matrix, a resampling (a distortion,
// cells) or neither. Programs are simulated here as the GPU runs them on
// the synthetic content: outputs the bottom row first, as readPixels
// returns them.
import { test } from "node:test";
import assert from "node:assert/strict";
import { decodeEffect, htmlInCanvas } from "../src/effect.js";
import { Lanes } from "../src/glprogram.js";
import { probes, fitMatrix, matrixFilter, isIdentity, pattern, checkMatrix, checkResample, displacementMap, sample } from "../src/effectfit.js";

/** code encodes a program as shadercode's Encode does, with its trailing Layer lane. */
function code({ lanes = 12, size = 8, scale = 10, time = 11, layer = 6, uniforms = [["amount", 0, 1, 1]], glsl = "#version 300 es\n" } = {}) {
  const parts = [];
  const u32 = (v) => { const b = new Uint8Array(4); new DataView(b.buffer).setUint32(0, v, true); parts.push(b); };
  const str = (s) => { const b = new TextEncoder().encode(s); u32(b.length); parts.push(b); };
  str("kage"); str("metal"); str("agsl");
  u32(lanes); u32(size); u32(scale); u32(time + 1);
  u32(64); // Metal's buffer size
  for (let i = 0; i < lanes; i++) u32(i * 4);
  u32(uniforms.length);
  for (const [name, lane, n, kind] of uniforms) { str(name); u32(lane); u32(n); parts.push(new Uint8Array([kind])); }
  str(glsl);
  str("hlsl"); u32(64); for (let i = 0; i < lanes; i++) u32(i * 4);
  str("gl"); u32(64); for (let i = 0; i < lanes; i++) u32(i * 4);
  u32(layer);
  const n = parts.reduce((a, b) => a + b.length, 0);
  const out = new Uint8Array(n);
  let p = 0;
  for (const b of parts) { out.set(b, p); p += b.length; }
  return out;
}

test("an Effect prop: its flags, then its program's code and the layer's lane", () => {
  const c = code();
  const b = new Uint8Array(c.length + 1);
  b[0] = 1;
  b.set(c, 1);
  const e = decodeEffect(b);
  assert.equal(e.animated, true);
  assert.equal(e.code.layer, 6);
  assert.equal(e.code.size, 8);
  assert.equal(e.code.time, 11);
  assert.equal(e.code.glsl, "#version 300 es\n");
  assert.deepEqual(e.code.uniforms, [{ name: "amount", lane: 0, lanes: 1, kind: 1 }]);
  b[0] = 0;
  assert.equal(decodeEffect(b).animated, false);
  assert.equal(decodeEffect(new Uint8Array(0)), null); // none
});

test("the host's lanes: size, scale, time and the layer's size, around the core's", () => {
  const e = decodeEffect(new Uint8Array([0, ...code()]));
  const l = new Lanes(e.code);
  const core = new Float32Array(12);
  core[0] = 0.25;
  l.set(new Uint8Array(core.buffer));
  l.host(100, 50, 2, 1.5, 200, 100);
  assert.deepEqual(Array.from(l.f32), [0.25, 0, 0, 0, 0, 0, 200, 100, 100, 50, 2, 1.5]);
});

test("no HTML-in-Canvas in Node", () => {
  assert.equal(htmlInCanvas(), "");
});

const pw = 24, ph = 16;

/** run is the program's output, the bottom row first, from shade(x, y, content) for each pixel (x, y from the top left). */
function run(content, shade) {
  const out = new Float32Array(pw * ph * 4);
  const c = [0, 0, 0, 0];
  for (let y = 0; y < ph; y++) {
    for (let x = 0; x < pw; x++) {
      const v = shade(x + 0.5, y + 0.5, content, c);
      out.set(v, ((ph - 1 - y) * pw + x) * 4);
    }
  }
  return out;
}

/** uniform is content all one color. */
const uniform = (col) => { const a = new Float32Array(pw * ph * 4); for (let i = 0; i < pw * ph; i++) a.set(col, i * 4); return a; };
/** coords is content whose texel (i, j) is its center's position. */
const coords = () => { const a = new Float32Array(pw * ph * 4); for (let j = 0; j < ph; j++) for (let i = 0; i < pw; i++) a.set([i + 0.5, j + 0.5, 0, 1], (j * pw + i) * 4); return a; };
/** texel is the content at the pixel (layerAt: a color effect's input). */
const texel = (content, x, y) => Array.from(content.subarray((Math.floor(y) * pw + Math.floor(x)) * 4, (Math.floor(y) * pw + Math.floor(x)) * 4 + 4));

/** classify does what effect.js's FilterEffect.classify does, on the CPU. */
function classify(shade) {
  const outs = probes.map((c) => { const o = run(uniform(c), shade); const i = (((ph - 1) - (ph >> 1)) * pw + (pw >> 1)) * 4; return Array.from(o.subarray(i, i + 4)); });
  const m = fitMatrix(outs);
  const values = matrixFilter(m);
  const pat = pattern(new Float32Array(pw * ph * 4), pw, ph);
  const out = run(pat, shade);
  if (values && checkMatrix(pat, out, pw, ph, m)) return { kind: isIdentity(values) ? "identity" : "matrix", values };
  const co = run(coords(), shade);
  if (checkResample(pat, out, co, pw, ph)) return { kind: "distort", coords: co };
  return { kind: "none" };
}

const gray = (amount) => (x, y, content) => {
  const [r, g, b, a] = texel(content, x, y);
  const l = 0.299 * r + 0.587 * g + 0.114 * b;
  return [r + (l - r) * amount, g + (l - g) * amount, b + (l - b) * amount, a];
};

test("a color effect that's a matrix (grayscale) is an feColorMatrix's", () => {
  const r = classify(gray(1));
  assert.equal(r.kind, "matrix");
  const v = r.values;
  for (let i = 0; i < 3; i++) {
    assert.ok(Math.abs(v[i * 5] - 0.299) < 1e-6 && Math.abs(v[i * 5 + 1] - 0.587) < 1e-6 && Math.abs(v[i * 5 + 2] - 0.114) < 1e-6, `row ${i}: ${v.slice(i * 5, i * 5 + 5)}`);
    assert.equal(v[i * 5 + 3], 0);
  }
  assert.deepEqual(v.slice(15), [0, 0, 0, 1, 0]);
  assert.equal(classify(gray(0)).kind, "identity");
});

test("a tint that adds a constant to opaque colors becomes the matrix's offset", () => {
  // Premultiplied: out.rgb = c.rgb + 0.2·a (brighter), alpha as it is.
  const r = classify((x, y, content) => { const [cr, cg, cb, a] = texel(content, x, y); return [cr + 0.2 * a, cg, cb + 0.1 * a, a]; });
  assert.equal(r.kind, "matrix");
  assert.ok(Math.abs(r.values[4] - 0.2) < 1e-6 && Math.abs(r.values[14] - 0.1) < 1e-6);
});

test("a color effect that depends on where (a vignette) or isn't linear (posterize) is neither", () => {
  // Darker toward the right, alpha as it is (a fade, alpha too, is a resampling's: below).
  const vignette = (x, y, content) => { const c = texel(content, x, y), f = 1 - x / pw; return [c[0] * f, c[1] * f, c[2] * f, c[3]]; };
  assert.equal(classify(vignette).kind, "none");
  const posterize = (x, y, content) => { const c = texel(content, x, y); return [Math.floor(c[0] * 3) / 3, Math.floor(c[1] * 3) / 3, Math.floor(c[2] * 3) / 3, c[3]]; };
  assert.equal(classify(posterize).kind, "none");
  // Paints where the content is transparent: no filter on the content does.
  const fill = (x, y, content) => { const c = texel(content, x, y); return [c[0] + (1 - c[3]) * 0.5, c[1], c[2], 1]; };
  assert.equal(classify(fill).kind, "none");
});

const wave = (amp) => (x, y, content, c) => sample(content, pw, ph, x + Math.sin(y / 3) * amp, y, c).slice();

test("a distortion (a wave) is a resampling: its map holds the offsets, to whole pixels", () => {
  const r = classify(wave(2.5));
  assert.equal(r.kind, "distort");
  const k = 2; // pixels a point
  const map = new Uint8ClampedArray(pw * ph * 4);
  const scale = displacementMap(r.coords, pw, ph, k, map);
  assert.ok(scale > 0);
  const trunc = (v) => (v < 0 ? Math.ceil(v) : Math.floor(v));
  for (let y = 0; y < ph; y++) {
    for (let x = 0; x < pw; x++) {
      const i = (y * pw + x) * 4;
      const q = Math.min(Math.max(x + 0.5 + Math.sin((y + 0.5) / 3) * 2.5, 0.5), pw - 0.5); // clamped at the edge texels
      const inside = x + 0.5 + Math.sin((y + 0.5) / 3) * 2.5 >= 0 && x + 0.5 + Math.sin((y + 0.5) / 3) * 2.5 < pw;
      assert.equal(map[i + 3], 255);
      assert.equal(map[i + 2], inside ? 255 : 0, `mask at ${x},${y}`);
      if (!inside) continue;
      // feDisplacementMap's offset: scale·(R/255 − 0.5) points, k pixels each;
      // truncated (Skia's CPU filter) or sampled nearest from the pixel's center (its GPU one), the texel q falls in.
      const got = scale * k * (map[i] / 255 - 0.5);
      const want = Math.floor(q) - x;
      assert.equal(x + trunc(got), x + want, `truncated at ${x},${y}: ${got} for ${want}`);
      assert.equal(Math.floor(x + 0.5 + got), x + want, `nearest at ${x},${y}: ${got} for ${want}`);
      assert.equal(trunc(scale * k * (map[i + 1] / 255 - 0.5)), 0);
    }
  }
});

test("cells (a layer effect sampling each cell's center) are a resampling too", () => {
  const cell = 4;
  const cells = (x, y, content, c) => sample(content, pw, ph, (Math.floor(x / cell) + 0.5) * cell, (Math.floor(y / cell) + 0.5) * cell, c).slice();
  assert.equal(classify(cells).kind, "distort");
});

test("a resampling times an alpha (a fade at an edge) keeps the alpha in the map", () => {
  const fade = (x, y, content, c) => { const v = sample(content, pw, ph, x + 1, y, c); const f = x < pw / 2 ? 1 : 0.5; return [v[0] * f, v[1] * f, v[2] * f, v[3] * f]; };
  const r = classify(fade);
  assert.equal(r.kind, "distort");
  const map = new Uint8ClampedArray(pw * ph * 4);
  displacementMap(r.coords, pw, ph, 1, map);
  assert.equal(map[2], 255);
  assert.equal(map[(pw - 3) * 4 + 2], 128);
});

test("a blur (more than one sample) is neither", () => {
  const blur = (x, y, content) => {
    const a = sample(content, pw, ph, x - 1, y, [0, 0, 0, 0]), b = sample(content, pw, ph, x + 1, y, [0, 0, 0, 0]);
    return a.map((v, i) => (v + b[i]) / 2);
  };
  assert.equal(classify(blur).kind, "none");
});

test("no offsets: a scale of 0", () => {
  const same = (x, y, content, c) => sample(content, pw, ph, x, y, c).slice();
  const co = run(coords(), same);
  const map = new Uint8ClampedArray(pw * ph * 4);
  assert.equal(displacementMap(co, pw, ph, 2, map), 0);
  assert.equal(map[0], 128);
});
