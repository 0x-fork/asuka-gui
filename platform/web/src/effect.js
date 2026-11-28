// Effects: a shader on what a view draws (Style.effect: the common props
// Effect and EffectUniforms). The program is a Shader's (glprogram.js)
// that reads image 3, T3: the view's content, at the display's pixels,
// premultiplied, the top row first; its output takes the content's
// place within the view's bounds, under the view's opacity and transform.
//
// Where the browser draws elements into WebGL (HTML-in-Canvas: Chrome's
// texElementSubImage2D, or texElementImage2D before Chrome 155), the
// view's element moves into a canvas of its own (<canvas layoutsubtree
// content="drawable">), in a wrapper that takes the element's place, its
// frame, transform, corners and shadow; the canvas's paint event, which
// fires whenever what the element draws changes, captures it and runs the
// program on it. The element stays where events and screen readers find
// it.
//
// Elsewhere the page's pixels never reach WebGL, so an effect is drawn
// only if an SVG filter on the element can draw it: effect.js runs the
// program on synthetic content in a WebGL context of its own and
// effectfit.js tells a color matrix (feColorMatrix) or a resampling (a
// distortion, cells: feDisplacementMap from a map of the offsets) from
// anything else, which shows its content unaffected, with a warning.

import { Reader } from "./ops.js";
import { decodeCode, compile, Lanes } from "./glprogram.js";
import * as fit from "./effectfit.js";

const SVG = "http://www.w3.org/2000/svg";

/**
 * htmlInCanvas is how this browser draws an element into WebGL: "sub"
 * (texElementSubImage2D, Chrome 155 on), "image" (texElementImage2D,
 * Chrome 150 to 154), or "" (it doesn't).
 */
export function htmlInCanvas() {
  if (typeof HTMLCanvasElement === "undefined" || typeof WebGL2RenderingContext === "undefined") return "";
  if (!("requestPaint" in HTMLCanvasElement.prototype)) return "";
  const p = WebGL2RenderingContext.prototype;
  if (typeof p.texElementSubImage2D === "function") return "sub";
  if (typeof p.texElementImage2D === "function" && p.texElementImage2D.length === 3) return "image";
  return "";
}

/** decodeEffect reads an Effect prop: its flags (animated) and its program's code; null for none. */
export function decodeEffect(b) {
  if (!b || b.length < 2) return null;
  return { animated: (b[0] & 1) !== 0, code: decodeCode(b.subarray(1)) };
}

function same(a, b) {
  if (!a || !b || a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
  return true;
}

export class Effects {
  constructor(h) {
    this.h = h;
    this.live = new Set(); // nodes with an effect
    this.hic = htmlInCanvas();
    this.lab = null; // the fallback's WebGL context
    this.defs = null; // the fallback's filters
    this.warned = new Set();
  }

  /** set: n's Effect prop. */
  set(n, bytes) {
    if (n.fx && same(n.fx.bytes, bytes)) return;
    this.forget(n);
    const e = decodeEffect(bytes);
    if (!e) return;
    const lanes = new Lanes(e.code);
    if (n.fxUniforms) lanes.set(n.fxUniforms);
    n.fx = { bytes: bytes.slice(), animated: e.animated, code: e.code, lanes, start: performance.now(), impl: null, w: -1, h: -1 };
    this.live.add(n);
  }

  /** uniforms: n's EffectUniforms prop (the program stays). */
  uniforms(n, bytes) {
    n.fxUniforms = bytes.slice();
    if (!n.fx) return;
    n.fx.lanes.set(bytes);
    n.fx.impl?.changed();
  }

  /** batched: a batch was applied. Effects set in it start; the others follow their views' frames. */
  batched() {
    for (const n of this.live) {
      const fx = n.fx;
      if (!fx || !n.el) continue;
      if (!fx.impl) {
        this.start(n);
        continue;
      }
      fx.impl.batched();
      if (n.frame[2] !== fx.w || n.frame[3] !== fx.h) {
        fx.w = n.frame[2];
        fx.h = n.frame[3];
        fx.impl.changed();
      }
    }
  }

  start(n) {
    const fx = n.fx;
    fx.w = n.frame[2];
    fx.h = n.frame[3];
    if (!fx.code.glsl) {
      this.warn(fx, "its program has no GLSL");
      fx.impl = idle;
      return;
    }
    try {
      fx.impl = this.hic ? new CanvasEffect(this, n) : new FilterEffect(this, n);
    } catch (e) {
      this.warn(fx, e.message);
      fx.impl = idle;
      return;
    }
    fx.impl.changed();
  }

  /** forget takes n's effect away: the element draws as without one, where it was. */
  forget(n) {
    if (!n.fx) return;
    n.fx.impl?.remove();
    n.fx = null;
    this.live.delete(n);
  }

  /** outer is the element that stands for n in its parent's: an effect's wrapper, or its own. */
  outer(n) { return n.fx?.impl?.wrap || n.el; }

  /** fallback: the effect can't be drawn here; its content shows as it is. */
  fallback(n, why) {
    const fx = n.fx;
    if (!fx) return;
    fx.impl?.remove();
    fx.impl = idle;
    this.warn(fx, why);
  }

  warn(fx, why) {
    const key = fx.code.glsl + "\0" + why;
    if (this.warned.has(key)) return;
    this.warned.add(key);
    console.warn(`asuka: a view's effect shows its content unaffected: ${why}`);
  }

  /** svgDefs is where the fallback's filters go. */
  svgDefs() {
    if (this.defs?.isConnected) return this.defs;
    const svg = document.createElementNS(SVG, "svg");
    svg.setAttribute("class", "asuka-fx-defs");
    svg.setAttribute("aria-hidden", "true");
    svg.setAttribute("width", "0");
    svg.setAttribute("height", "0");
    this.defs = document.createElementNS(SVG, "defs");
    svg.appendChild(this.defs);
    this.h.container.appendChild(svg);
    return this.defs;
  }
}

const idle = { wrap: null, changed() {}, batched() {}, remove() {} };

function scaleNow() { return window.devicePixelRatio || 1; }

// --- HTML-in-Canvas ---

class CanvasEffect {
  constructor(fxs, n) {
    this.fxs = fxs;
    this.n = n;
    const wrap = document.createElement("div");
    wrap.className = "asuka-fx";
    const c = document.createElement("canvas");
    c.className = "asuka-fx-canvas";
    // Its children are drawn into it: the attribute Chrome 155 and before
    // read, and the one after.
    c.setAttribute("layoutsubtree", "");
    c.setAttribute("content", "drawable");
    wrap.appendChild(c);
    const gl = c.getContext("webgl2", { premultipliedAlpha: true, alpha: true, antialias: false });
    if (!gl) throw new Error("no WebGL 2");
    this.wrap = wrap;
    this.canvas = c;
    this.gl = gl;
    this.linked = compile(gl, n.fx.code);
    this.tex = gl.createTexture();
    gl.bindTexture(gl.TEXTURE_2D, this.tex);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    this.pw = 0;
    this.ph = 0;
    this.placed = false; // the element's geometry in the canvas is set (its hit testing)
    this.config = { width: 0, height: 0 };
    this.anims = new Map();
    this.onPaint = () => this.draw();
    this.onLost = (e) => {
      e.preventDefault();
      this.fxs.fallback(n, "its WebGL context was lost");
    };
    c.addEventListener("paint", this.onPaint);
    c.addEventListener("webglcontextlost", this.onLost);
    this.observer = new MutationObserver(() => this.sync());
    n.el.asukaFxMirror = (prop, frames, opts) => this.mirror(prop, frames, opts);
    this.enclose();
  }

  /** enclose puts the wrapper where the element is, the element in its canvas. */
  enclose() {
    const el = this.n.el;
    if (el.parentNode) el.parentNode.insertBefore(this.wrap, el);
    this.canvas.appendChild(el);
    el.classList.add("asuka-fx-content");
    el.setAttribute("drawable", "");
    this.observer.observe(el, { attributes: true, attributeFilter: ["style", "class"] });
    this.sync();
    this.placed = false;
  }

  /** sync: the wrapper takes what the element's style places and shapes (the element itself is drawn untransformed, unshadowed). */
  sync() {
    const el = this.n.el, s = el.style, w = this.wrap.style;
    w.left = s.left;
    w.top = s.top;
    w.width = s.width;
    w.height = s.height;
    w.transform = s.transform;
    w.transformOrigin = s.transformOrigin;
    w.borderRadius = s.borderRadius;
    w.boxShadow = s.boxShadow;
    w.zIndex = s.zIndex;
    w.display = s.display;
    this.wrap.classList.toggle("asuka-hidden", el.classList.contains("asuka-hidden"));
  }

  /** mirror: an animation of the element's frame or transform (motion.js) runs on the wrapper too. */
  mirror(prop, frames, opts) {
    const keys = ["left", "top", "width", "height", "transform"];
    const fs = frames.map((f) => {
      const o = {};
      for (const k of keys) if (k in f) o[k] = f[k];
      return o;
    });
    if (!fs.some((f) => Object.keys(f).length)) return;
    this.anims.get(prop)?.cancel();
    const a = this.wrap.animate(fs, opts);
    this.anims.set(prop, a);
    a.onfinish = a.oncancel = () => { if (this.anims.get(prop) === a) this.anims.delete(prop); };
  }

  /** batched: the element is still in its canvas (a parent that moved it elsewhere: the wrapper follows). */
  batched() {
    const el = this.n.el;
    if (el.parentNode === this.canvas) return;
    this.observer.disconnect();
    this.wrap.remove();
    if (el.parentNode) this.enclose();
  }

  changed() {
    if (!this.gl.isContextLost()) this.canvas.requestPaint();
  }

  draw() {
    const n = this.n, fx = n.fx, gl = this.gl, c = this.canvas;
    if (!fx || gl.isContextLost() || n.el.parentNode !== c) return;
    const k = scaleNow(), w = n.frame[2], h = n.frame[3];
    const pw = Math.max(1, Math.round(w * k)), ph = Math.max(1, Math.round(h * k));
    if (c.width !== pw) c.width = pw;
    if (c.height !== ph) c.height = ph;
    gl.activeTexture(gl.TEXTURE0);
    gl.bindTexture(gl.TEXTURE_2D, this.tex);
    const mode = this.fxs.hic;
    if (pw !== this.pw || ph !== this.ph) {
      this.pw = pw;
      this.ph = ph;
      this.config.width = pw;
      this.config.height = ph;
      if (mode === "sub") gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, pw, ph, 0, gl.RGBA, gl.UNSIGNED_BYTE, null);
    }
    gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, true);
    try {
      if (mode === "sub") gl.texElementSubImage2D(gl.TEXTURE_2D, 0, 0, 0, n.el, this.config);
      else gl.texElementImage2D(gl.TEXTURE_2D, gl.RGBA8, n.el);
    } catch {
      // Not drawn yet (no snapshot): its paint event comes when it is.
      gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, false);
      return;
    }
    gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, false);
    if (!this.placed) {
      // Hit testing and focus rings: the element is where it's drawn untransformed (the wrapper's own transform applies).
      c.updateElementGeometry?.(n.el, { canvasTransform: new DOMMatrix() });
      this.placed = true;
    }
    fx.lanes.host(w, h, k, (performance.now() - fx.start) / 1000, pw, ph);
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    gl.viewport(0, 0, pw, ph);
    gl.useProgram(this.linked.program);
    fx.lanes.apply(gl, this.linked);
    for (const s of this.linked.samplers) gl.uniform1i(s.loc, 0);
    gl.clearColor(0, 0, 0, 0);
    gl.clear(gl.COLOR_BUFFER_BIT);
    gl.drawArrays(gl.TRIANGLES, 0, 3);
    if (fx.animated) c.requestPaint();
  }

  remove() {
    const el = this.n.el, c = this.canvas;
    this.observer.disconnect();
    c.removeEventListener("paint", this.onPaint);
    c.removeEventListener("webglcontextlost", this.onLost);
    for (const a of this.anims.values()) a.cancel();
    if (el.parentNode === c) {
      if (this.wrap.parentNode) this.wrap.parentNode.replaceChild(el, this.wrap);
      else c.removeChild(el);
    } else {
      this.wrap.remove();
    }
    el.classList.remove("asuka-fx-content");
    el.removeAttribute("drawable");
    delete el.asukaFxMirror;
    this.gl.getExtension("WEBGL_lose_context")?.loseContext();
    this.wrap = null;
  }
}

// --- The fallback: SVG filters ---

/**
 * Lab is a WebGL 2 context of the page's own where effects' programs run
 * on synthetic content (float textures: EXT_color_buffer_float), so what
 * they do can be read back. Its textures grow, never shrink.
 */
class Lab {
  constructor() {
    const c = document.createElement("canvas");
    c.width = c.height = 1;
    const gl = c.getContext("webgl2", { premultipliedAlpha: true, alpha: true, antialias: false });
    if (!gl) throw new Error("no WebGL 2");
    if (!gl.getExtension("EXT_color_buffer_float")) throw new Error("no float render targets (EXT_color_buffer_float)");
    this.gl = gl;
    this.programs = new Map(); // GLSL -> linked
    this.cw = 0;
    this.ch = 0;
    this.content = this.target();
    this.out = this.target();
    this.read = new Float32Array(0);
    this.read2 = new Float32Array(0);
    this.pixel = new Float32Array(4);
    this.patternKey = "";
    this.patternData = null;
    this.coords = compile(gl, { glsl: `#version 300 es
precision highp float;
out vec4 o;
void main() { o = vec4(gl_FragCoord.xy, 0.0, 1.0); }`, uniforms: [] });
  }

  target() {
    const gl = this.gl;
    const tex = gl.createTexture();
    gl.bindTexture(gl.TEXTURE_2D, tex);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST);
    return { tex, fb: gl.createFramebuffer() };
  }

  program(code) {
    let p = this.programs.get(code.glsl);
    if (!p) {
      p = compile(this.gl, code);
      this.programs.set(code.glsl, p);
    }
    return p;
  }

  /** size makes room for pw×ph pixels. */
  size(pw, ph) {
    if (pw <= this.cw && ph <= this.ch) return;
    const gl = this.gl;
    this.cw = Math.max(pw, this.cw);
    this.ch = Math.max(ph, this.ch);
    for (const t of [this.content, this.out]) {
      gl.bindTexture(gl.TEXTURE_2D, t.tex);
      gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA32F, this.cw, this.ch, 0, gl.RGBA, gl.FLOAT, null);
      gl.bindFramebuffer(gl.FRAMEBUFFER, t.fb);
      gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, t.tex, 0);
    }
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    this.read = new Float32Array(this.cw * this.ch * 4);
    this.read2 = new Float32Array(this.cw * this.ch * 4);
  }

  /** fill makes the content one color (premultiplied). */
  fill(c) {
    const gl = this.gl;
    gl.bindFramebuffer(gl.FRAMEBUFFER, this.content.fb);
    gl.clearColor(c[0], c[1], c[2], c[3]);
    gl.clear(gl.COLOR_BUFFER_BIT);
  }

  /** fillCoords makes each content texel its own center's position. */
  fillCoords(pw, ph) {
    const gl = this.gl;
    gl.bindFramebuffer(gl.FRAMEBUFFER, this.content.fb);
    gl.viewport(0, 0, pw, ph);
    gl.useProgram(this.coords.program);
    gl.drawArrays(gl.TRIANGLES, 0, 3);
  }

  /** fillPattern makes the content effectfit's pattern; it returns the pattern. */
  fillPattern(pw, ph) {
    const key = pw + "x" + ph;
    if (this.patternKey !== key) {
      this.patternKey = key;
      this.patternData = fit.pattern(new Float32Array(pw * ph * 4), pw, ph);
    }
    const gl = this.gl;
    gl.bindTexture(gl.TEXTURE_2D, this.content.tex);
    gl.pixelStorei(gl.UNPACK_ALIGNMENT, 1);
    gl.texSubImage2D(gl.TEXTURE_2D, 0, 0, 0, pw, ph, gl.RGBA, gl.FLOAT, this.patternData);
    return this.patternData;
  }

  /** run draws the program on the content into out. */
  run(linked, lanes, pw, ph) {
    const gl = this.gl;
    gl.bindFramebuffer(gl.FRAMEBUFFER, this.out.fb);
    gl.viewport(0, 0, pw, ph);
    gl.useProgram(linked.program);
    lanes.apply(gl, linked);
    gl.activeTexture(gl.TEXTURE0);
    gl.bindTexture(gl.TEXTURE_2D, this.content.tex);
    for (const s of linked.samplers) gl.uniform1i(s.loc, 0);
    gl.clearColor(0, 0, 0, 0);
    gl.clear(gl.COLOR_BUFFER_BIT);
    gl.drawArrays(gl.TRIANGLES, 0, 3);
  }

  /** readAll reads out's pw×ph pixels into buf (the bottom row first). */
  readAll(pw, ph, buf) {
    const gl = this.gl;
    gl.bindFramebuffer(gl.FRAMEBUFFER, this.out.fb);
    gl.readPixels(0, 0, pw, ph, gl.RGBA, gl.FLOAT, buf, 0);
    return buf;
  }

  /** readCenter reads out's pixel at the box's center. */
  readCenter(pw, ph) {
    const gl = this.gl;
    gl.bindFramebuffer(gl.FRAMEBUFFER, this.out.fb);
    gl.readPixels(pw >> 1, ph >> 1, 1, 1, gl.RGBA, gl.FLOAT, this.pixel);
    return [this.pixel[0], this.pixel[1], this.pixel[2], this.pixel[3]];
  }
}

const maskValues = "0 0 0 0 0  0 0 0 0 0  0 0 0 0 0  0 0 1 0 0";

class FilterEffect {
  constructor(fxs, n) {
    this.fxs = fxs;
    this.n = n;
    this.wrap = null;
    if (!fxs.lab) fxs.lab = new Lab(); // throws where it can't
    this.lab = fxs.lab;
    this.linked = this.lab.program(n.fx.code);
    this.kind = ""; // "", "identity", "matrix", "distort", "none"
    this.id = "asuka-fx-" + n.id;
    this.filter = null;
    this.parts = null;
    this.busy = false; // a map is on its way
    this.again = false; // and another is wanted after it
    this.url = "";
    this.map = null; // a canvas, and its ImageData
    this.ticking = false;
  }

  /** batched: the filter follows the element's shadow. */
  batched() {
    if (this.filter) this.build(this.filter.dataset.kind, this.n.frame[2], this.n.frame[3]);
  }

  /** changed: the uniforms, the size or the time changed: what the program does is found again. */
  changed() { this.update(true); }

  /** update runs the program again: classify finds out its kind too (else only its matrix or map are made again). */
  update(classify) {
    const n = this.n, fx = n.fx;
    if (!fx || !n.placed) return;
    const lab = this.lab, k = scaleNow(), w = n.frame[2], h = n.frame[3];
    const pw = Math.max(1, Math.round(w * k)), ph = Math.max(1, Math.round(h * k));
    if (w <= 0 || h <= 0) return;
    lab.size(pw, ph);
    fx.lanes.host(w, h, k, (performance.now() - fx.start) / 1000, pw, ph);
    if (classify || this.kind === "") {
      this.kind = this.classify(pw, ph);
      if (this.kind === "none") {
        this.fxs.warn(fx, "on the web, a view's effect needs HTML-in-Canvas unless it's a color matrix or a distortion");
        this.show(false);
        return;
      }
    }
    if (this.kind === "identity") {
      this.show(false);
    } else if (this.kind === "matrix") {
      const v = fit.matrixFilter(fit.fitMatrix(fit.probes.map((c) => { lab.fill(c); lab.run(this.linked, fx.lanes, pw, ph); return lab.readCenter(pw, ph); })));
      if (!v) return;
      this.build("matrix", w, h);
      this.parts.matrix.setAttribute("values", v.join(" "));
      this.show(true);
    } else if (this.kind === "distort") {
      this.distort(pw, ph, w, h, k, classify ? lab.read2 : null);
    }
    if (fx.animated && !this.ticking && this.kind !== "identity" && this.kind !== "none") this.tick();
  }

  /** classify runs the program on the probes and the pattern: what it does, for a filter. */
  classify(pw, ph) {
    const lab = this.lab, fx = this.n.fx;
    const outs = fit.probes.map((c) => {
      lab.fill(c);
      lab.run(this.linked, fx.lanes, pw, ph);
      return lab.readCenter(pw, ph);
    });
    const m = fit.fitMatrix(outs);
    const values = fit.matrixFilter(m);
    const pat = lab.fillPattern(pw, ph);
    lab.run(this.linked, fx.lanes, pw, ph);
    const out = lab.readAll(pw, ph, lab.read);
    if (values && fit.checkMatrix(pat, out, pw, ph, m)) return fit.isIdentity(values) ? "identity" : "matrix";
    lab.fillCoords(pw, ph);
    lab.run(this.linked, fx.lanes, pw, ph);
    const coords = lab.readAll(pw, ph, lab.read2);
    if (fit.checkResample(pat, out, coords, pw, ph)) return "distort";
    return "none";
  }

  /** distort makes the displacement map (coords: the output on the coordinates, if it was just read) and shows it once it's loaded. */
  distort(pw, ph, w, h, k, coords) {
    if (this.busy) {
      this.again = true;
      return;
    }
    const lab = this.lab;
    if (!coords) {
      lab.fillCoords(pw, ph);
      lab.run(this.linked, this.n.fx.lanes, pw, ph);
      coords = lab.readAll(pw, ph, lab.read2);
    }
    if (!this.map || this.map.canvas.width !== pw || this.map.canvas.height !== ph) {
      const c = document.createElement("canvas");
      c.width = pw;
      c.height = ph;
      const ctx = c.getContext("2d");
      this.map = { canvas: c, ctx, image: ctx.createImageData(pw, ph) };
    }
    const scale = fit.displacementMap(coords, pw, ph, k, this.map.image.data);
    this.map.ctx.putImageData(this.map.image, 0, 0);
    this.busy = true;
    this.map.canvas.toBlob((blob) => {
      if (!blob || this.n.fx?.impl !== this) { this.busy = false; return; }
      const url = URL.createObjectURL(blob);
      // Decoded first, so the filter has it when it's drawn (a map not
      // there yet shows the content as it is: never nothing).
      const img = new Image();
      img.src = url;
      img.decode().catch(() => {}).then(() => {
        this.busy = false;
        if (this.n.fx?.impl !== this) { URL.revokeObjectURL(url); return; }
        this.build("distort", w, h);
        const old = this.url;
        this.url = url;
        this.parts.image.setAttribute("href", url);
        this.parts.displace.setAttribute("scale", String(scale));
        this.show(true);
        if (old) requestAnimationFrame(() => requestAnimationFrame(() => URL.revokeObjectURL(old)));
        if (this.again) {
          this.again = false;
          this.update(false);
        }
      });
    }, "image/png");
  }

  tick() {
    this.ticking = true;
    const f = () => {
      const fx = this.n.fx;
      if (!fx || fx.impl !== this || !fx.animated) { this.ticking = false; return; }
      if (!this.busy && this.n.el.isConnected) this.update(false);
      requestAnimationFrame(f);
    };
    requestAnimationFrame(f);
  }

  /**
   * build makes the filter for kind at the box's size: the content
   * within the box drawn by kind's primitives; what the element draws
   * outside it (its shadow) as it is.
   */
  build(kind, w, h) {
    const sh = this.margin();
    const key = kind + " " + w + " " + h + " " + sh;
    if (this.filter && this.filter.dataset.key === key) return;
    if (this.filter && this.filter.dataset.kind === kind) {
      this.place(w, h, sh);
      this.filter.dataset.key = key;
      return;
    }
    this.filter?.remove();
    const el = (name, attrs, parent) => {
      const e = document.createElementNS(SVG, name);
      for (const k in attrs) e.setAttribute(k, attrs[k]);
      parent?.appendChild(e);
      return e;
    };
    const f = el("filter", { id: this.id, filterUnits: "userSpaceOnUse", primitiveUnits: "userSpaceOnUse", "color-interpolation-filters": "sRGB" });
    f.dataset.kind = kind;
    f.dataset.key = key;
    const box = el("feFlood", { "flood-color": "#000", "flood-opacity": "1", x: 0, y: 0, result: "box" }, f);
    el("feComposite", { in: "SourceGraphic", in2: "box", operator: "in", result: "content" }, f);
    el("feComposite", { in: "SourceGraphic", in2: "box", operator: "out", result: "outside" }, f);
    const parts = { box };
    if (kind === "matrix") {
      parts.matrix = el("feColorMatrix", { in: "content", type: "matrix", result: "drawn" }, f);
    } else {
      parts.image = el("feImage", { x: 0, y: 0, preserveAspectRatio: "none", result: "map" }, f);
      parts.displace = el("feDisplacementMap", { in: "content", in2: "map", scale: 0, xChannelSelector: "R", yChannelSelector: "G", result: "moved" }, f);
      el("feColorMatrix", { in: "map", type: "matrix", values: maskValues, result: "mask" }, f);
      el("feComposite", { in: "moved", in2: "mask", operator: "in", result: "shown" }, f);
      // Where the map isn't (not loaded yet): the content as it is.
      el("feComposite", { in: "content", in2: "map", operator: "out", result: "unmapped" }, f);
      const m = el("feMerge", { result: "drawn" }, f);
      el("feMergeNode", { in: "unmapped" }, m);
      el("feMergeNode", { in: "shown" }, m);
    }
    const all = el("feMerge", {}, f);
    el("feMergeNode", { in: "outside" }, all);
    el("feMergeNode", { in: "drawn" }, all);
    this.filter = f;
    this.parts = parts;
    this.place(w, h, sh);
    this.fxs.svgDefs().appendChild(f);
  }

  place(w, h, sh) {
    const f = this.filter, p = this.parts;
    f.setAttribute("x", -sh);
    f.setAttribute("y", -sh);
    f.setAttribute("width", w + 2 * sh);
    f.setAttribute("height", h + 2 * sh);
    p.box.setAttribute("width", w);
    p.box.setAttribute("height", h);
    if (p.image) {
      p.image.setAttribute("width", w);
      p.image.setAttribute("height", h);
    }
  }

  /** margin is how far the element's shadow reaches out of its box. */
  margin() {
    const b = this.n.shadow;
    if (!b) return 0;
    const r = new Reader(b);
    const c = r.u64(), blur = r.f32(), x = r.f32(), y = r.f32();
    return c ? Math.ceil(Math.abs(x) + Math.abs(y) + 2 * blur) + 2 : 0;
  }

  show(on) {
    const v = on && this.filter ? `url(#${this.id})` : "";
    if (this.n.el.style.filter !== v) this.n.el.style.filter = v;
  }

  remove() {
    this.n.el.style.filter = "";
    this.filter?.remove();
    this.filter = null;
    if (this.url) URL.revokeObjectURL(this.url);
    this.url = "";
  }
}
