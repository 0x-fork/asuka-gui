// What a view's effect does, found from its program's outputs, for a
// browser that can't hand the view's pixels to WebGL (no HTML-in-Canvas):
// there the effect is drawn by an SVG filter on the element, which it
// can be only when it is
//
//   - a color matrix: each pixel's color an affine function of its own
//     (grayscale, sepia, a tint, brightness, contrast, saturation), the
//     same everywhere: feColorMatrix; or
//   - a resampling: each pixel the content's (bilinear) at a point of its
//     own, times an alpha (a wave, a ripple, a zoom, a mirror, cells):
//     feDisplacementMap, its map the offsets to those points.
//
// effect.js runs the program on synthetic content (uniform colors, a
// random pattern, each texel's own coordinates) and these functions read
// the outputs: they fit the matrix or the offsets, then check the fit
// against the program's output on the pattern, so a program that is
// neither (a blur, a vignette, a posterize) is found out, and its
// content shows unaffected. The program's output is premultiplied, as
// what it reads.
//
// Outputs are as WebGL's readPixels returns them: RGBA floats, the
// bottom row first. Patterns and the map are the top row first.

/** Probes are the content colors (premultiplied) fitMatrix wants the program's output for, in order. */
export const probes = [
  [0, 0, 0, 0],
  [0, 0, 0, 1],
  [1, 0, 0, 1],
  [0, 1, 0, 1],
  [0, 0, 1, 1],
];

const tol = 2e-3;

/**
 * fitMatrix takes the program's output (a premultiplied RGBA) for each
 * of probes and returns the affine map out = L·c + o they imply: L as
 * rows (L[i][j], j: r, g, b, a), o.
 */
export function fitMatrix(outs) {
  const [z, a, r, g, b] = outs;
  const L = [[], [], [], []];
  for (let i = 0; i < 4; i++) {
    L[i][0] = r[i] - a[i];
    L[i][1] = g[i] - a[i];
    L[i][2] = b[i] - a[i];
    L[i][3] = a[i] - z[i];
  }
  return { L, o: z.slice(0, 4) };
}

/**
 * matrixFilter is the feColorMatrix (its 20 values, on unpremultiplied
 * colors) that draws the premultiplied map {L, o}, or null if none can:
 * when it paints where the content is transparent (o not 0) or makes
 * alpha from color.
 */
export function matrixFilter({ L, o }) {
  if (o.some((v) => Math.abs(v) > tol)) return null;
  if (Math.abs(L[3][0]) > tol || Math.abs(L[3][1]) > tol || Math.abs(L[3][2]) > tol) return null;
  const aa = L[3][3];
  if (aa <= tol) return null;
  // Premultiplied: out.rgb = a·(L·rgb + L_a), out.a = aa·a; so the
  // unpremultiplied color is (L·rgb + L_a) / aa, alpha aa·a.
  const v = [];
  for (let i = 0; i < 3; i++) v.push(L[i][0] / aa, L[i][1] / aa, L[i][2] / aa, 0, L[i][3] / aa);
  v.push(0, 0, 0, aa, 0);
  return v;
}

/** isIdentity: the matrix filter's values change nothing. */
export function isIdentity(v) {
  const id = [1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0];
  return v.every((x, i) => Math.abs(x - id[i]) <= tol);
}

/**
 * pattern fills out (pw·ph RGBA floats, the top row first) with
 * premultiplied colors that tell positions and channels apart: a hash of
 * each texel's position, so no affine or resampled function of another
 * texel's matches it by chance.
 */
export function pattern(out, pw, ph) {
  let s = 0x9e3779b9;
  const next = () => {
    s ^= s << 13; s >>>= 0;
    s ^= s >>> 17;
    s ^= s << 5; s >>>= 0;
    return (s & 0xffffff) / 0x1000000;
  };
  for (let i = 0; i < pw * ph; i++) {
    const a = 0.25 + 0.75 * next();
    out[i * 4] = next() * a;
    out[i * 4 + 1] = next() * a;
    out[i * 4 + 2] = next() * a;
    out[i * 4 + 3] = a;
  }
  return out;
}

const clamp01 = (x) => (x < 0 ? 0 : x > 1 ? 1 : x);

/** checkMatrix: the program's output on the pattern (out) is the map {L, o} of it, at every pixel. */
export function checkMatrix(pat, out, pw, ph, { L, o }) {
  for (let y = 0; y < ph; y++) {
    const ro = (ph - 1 - y) * pw;
    for (let x = 0; x < pw; x++) {
      const p = (y * pw + x) * 4, q = (ro + x) * 4;
      for (let i = 0; i < 4; i++) {
        const e = L[i][0] * pat[p] + L[i][1] * pat[p + 1] + L[i][2] * pat[p + 2] + L[i][3] * pat[p + 3] + o[i];
        if (Math.abs(clamp01(e) - clamp01(out[q + i])) > tol) return false;
      }
    }
  }
  return true;
}

/**
 * sample is the content's color at q (pixels from its top left) as the
 * program reads it (shadercode's layerSample): bilinear between the
 * texels' centers, clamped to the edge, transparent outside; into c.
 */
export function sample(pat, pw, ph, qx, qy, c) {
  if (!(qx >= 0 && qx < pw && qy >= 0 && qy < ph)) {
    c[0] = c[1] = c[2] = c[3] = 0;
    return c;
  }
  const lx = qx - 0.5, ly = qy - 0.5;
  const bx = Math.floor(lx), by = Math.floor(ly);
  const fx = lx - bx, fy = ly - by;
  const x0 = Math.min(Math.max(bx, 0), pw - 1), x1 = Math.min(Math.max(bx + 1, 0), pw - 1);
  const y0 = Math.min(Math.max(by, 0), ph - 1), y1 = Math.min(Math.max(by + 1, 0), ph - 1);
  for (let i = 0; i < 4; i++) {
    const a = pat[(y0 * pw + x0) * 4 + i], b = pat[(y0 * pw + x1) * 4 + i];
    const d = pat[(y1 * pw + x0) * 4 + i], e = pat[(y1 * pw + x1) * 4 + i];
    const top = a + (b - a) * fx, bottom = d + (e - d) * fx;
    c[i] = top + (bottom - top) * fy;
  }
  return c;
}

/**
 * checkResample: the program's output on the pattern (out) is the
 * pattern sampled where its output on the coordinates (coords: the
 * content's texel (i, j) was (i + .5, j + .5, 0, 1), so it reads back
 * alpha·q) says, times that alpha, at every pixel.
 */
export function checkResample(pat, out, coords, pw, ph) {
  const c = [0, 0, 0, 0];
  for (let y = 0; y < ph; y++) {
    const ro = (ph - 1 - y) * pw;
    for (let x = 0; x < pw; x++) {
      const q = (ro + x) * 4;
      const a = coords[q + 3];
      if (Math.abs(coords[q + 2]) > tol) return false; // read something other than the content
      if (a > tol) sample(pat, pw, ph, coords[q] / a, coords[q + 1] / a, c);
      else c[0] = c[1] = c[2] = c[3] = 0;
      for (let i = 0; i < 4; i++) {
        if (Math.abs(c[i] * a - out[q + i]) > tol) return false;
      }
    }
  }
  return true;
}

/**
 * displacementMap writes feDisplacementMap's map from the output on the
 * coordinates into map (pw·ph RGBA bytes, the top row first): red and
 * green the offset to the pixel each pixel reads, in points (k pixels a
 * point), as 0.5 + offset / scale; blue its alpha (0 where it reads
 * nothing); alpha 1, so a map that hasn't loaded tells. It returns the
 * scale, 0 for no offsets.
 *
 * feDisplacementMap reads one pixel, not between them: Skia truncates
 * the offset toward zero (its CPU filter) or samples the nearest texel
 * (its GPU one). So each offset is a whole number of pixels, to the pixel
 * the point falls in, and a quarter pixel more away from zero: the map's
 * 8 bits round it by less than that (while the largest offset is under
 * 63 pixels) and both ways land on that pixel.
 */
export function displacementMap(coords, pw, ph, k, map) {
  let most = 0;
  for (let y = 0; y < ph; y++) {
    const ro = (ph - 1 - y) * pw;
    for (let x = 0; x < pw; x++) {
      const q = (ro + x) * 4, a = coords[q + 3];
      if (a <= tol) continue;
      const dx = Math.abs(offset(coords[q] / a, x)), dy = Math.abs(offset(coords[q + 1] / a, y));
      if (dx > most) most = dx;
      if (dy > most) most = dy;
    }
  }
  if (most <= 0.25) most = 0;
  const scale = most > 0 ? (2 * most) / k : 0;
  const per = scale > 0 ? 255 / (scale * k) : 0; // map units a pixel's offset
  for (let y = 0; y < ph; y++) {
    const ro = (ph - 1 - y) * pw;
    for (let x = 0; x < pw; x++) {
      const q = (ro + x) * 4, m = (y * pw + x) * 4, a = coords[q + 3];
      if (a <= tol) {
        map[m] = map[m + 1] = 128;
        map[m + 2] = 0;
      } else {
        map[m] = Math.round(127.5 + offset(coords[q] / a, x) * per);
        map[m + 1] = Math.round(127.5 + offset(coords[q + 1] / a, y) * per);
        map[m + 2] = Math.round(Math.min(a, 1) * 255);
      }
      map[m + 3] = 255;
    }
  }
  return scale;
}

/** offset is the pixels from pixel i to the one q falls in, a quarter more away from zero (0: a quarter). */
export function offset(q, i) {
  const d = Math.floor(q) - i;
  return d >= 0 ? d + 0.25 : d - 0.25;
}
