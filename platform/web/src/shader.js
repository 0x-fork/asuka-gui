// Shader: a Kage program drawn with WebGL 2. The compiler translated it to
// GLSL ES 3.00 as it compiled the app (internal/shadercode), which comes
// last in its code; its uniforms are U0, U1... in the order of the
// code's, their values the core's lanes, and the size, scale and Time
// lanes the host's own (glprogram.js).

import { KindProp as P } from "./ops.js";
import { own } from "./views.js";
import { decodeCode, compile, Lanes } from "./glprogram.js";

const shader = {
  create(h, n) {
    const el = own(n, document.createElement("div"));
    el.className = "asuka-shader";
    const c = document.createElement("canvas");
    el.appendChild(c);
    n.canvas = c;
    n.uniformBytes = new Uint8Array(0);
    n.start = performance.now();
  },
  prop(h, n, p, v) {
    switch (p) {
      case P.Shader.Code:
        n.code = decodeCode(v);
        n.glsl = n.code.glsl;
        n.linked = null;
        n.lanes = new Lanes(n.code);
        n.lanes.set(n.uniformBytes);
        if (!n.glsl) console.warn("asuka: the web host can't draw this shader");
        break;
      case P.Shader.Uniforms:
        n.uniformBytes = v.slice();
        n.lanes?.set(v);
        break;
      case P.Shader.Animated:
        n.animated = !!v;
        if (v) tick(h, n);
        break;
    }
    draw(h, n);
  },
  resized(h, n) { draw(h, n); },
  destroy(h, n) { n.animated = false; n.dead = true; return false; },
  measure() { return [0, 0]; },
};

function tick(h, n) {
  if (n.ticking) return;
  n.ticking = true;
  const f = () => {
    if (!n.animated || n.dead) { n.ticking = false; return; }
    draw(h, n);
    requestAnimationFrame(f);
  };
  requestAnimationFrame(f);
}

function draw(h, n) {
  if (!n.glsl || !n.placed) return;
  const c = n.canvas;
  const k = window.devicePixelRatio || 1;
  const w = n.frame[2], hh = n.frame[3];
  const pw = Math.max(1, Math.round(w * k)), ph = Math.max(1, Math.round(hh * k));
  if (c.width !== pw) c.width = pw;
  if (c.height !== ph) c.height = ph;
  c.style.width = w + "px";
  c.style.height = hh + "px";
  if (!n.gl) n.gl = c.getContext("webgl2", { premultipliedAlpha: true, alpha: true, antialias: false });
  const gl = n.gl;
  if (!gl) return;
  if (!n.linked) {
    try { n.linked = compile(gl, n.code); } catch (e) { console.warn("asuka: shader:", e.message); n.glsl = null; return; }
  }
  n.lanes.host(w, hh, k, (performance.now() - n.start) / 1000);
  gl.viewport(0, 0, pw, ph);
  gl.useProgram(n.linked.program);
  n.lanes.apply(gl, n.linked);
  gl.clearColor(0, 0, 0, 0);
  gl.clear(gl.COLOR_BUFFER_BIT);
  gl.drawArrays(gl.TRIANGLES, 0, 3);
}

export const shaderKind = shader;
