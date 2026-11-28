// A compiled shader's code (internal/shadercode) as WebGL 2 draws it: its
// GLSL ES 3.00 program, linked, and its uniforms U0, U1... set from the
// lanes (u32s: the core's values, the host's size, scale, time and
// layer). The Shader element (shader.js) and views' effects (effect.js)
// share it.

import { Reader } from "./ops.js";

/** vertex is the one triangle that covers the viewport. */
export const vertex = `#version 300 es
void main() {
  vec2 p = vec2(float((gl_VertexID << 1) & 2), float(gl_VertexID & 2));
  gl_Position = vec4(p * 2.0 - 1.0, 0.0, 1.0);
}`;

/**
 * decodeCode reads shadercode's Encode: the lanes the host sets (size,
 * scale, time: -1 for none; layer: the content image's size, -1 for
 * none), the uniforms and the GLSL. Bytes the web doesn't draw with
 * (Kage, Metal, AGSL, HLSL, desktop GL) are skipped.
 */
export function decodeCode(b) {
  const r = new Reader(b);
  r.bytes(); r.bytes(); r.bytes(); // Kage, Metal, AGSL
  const lanes = r.u32(), size = r.u32(), scale = r.u32(), time = r.u32() - 1;
  r.u32(); // Metal's buffer size
  for (let i = 0; i < lanes; i++) r.u32();
  const n = r.u32();
  const uniforms = [];
  for (let i = 0; i < n; i++) uniforms.push({ name: r.string(), lane: r.u32(), lanes: r.u32(), kind: r.atEnd ? 0 : r.u8() });
  const glsl = r.atEnd ? "" : r.string();
  let layer = -1;
  if (!r.atEnd) { // HLSL, its buffer's size and offsets
    r.bytes(); r.u32();
    for (let i = 0; i < lanes; i++) r.u32();
  }
  if (!r.atEnd) { // desktop GL, likewise
    r.bytes(); r.u32();
    for (let i = 0; i < lanes; i++) r.u32();
  }
  if (!r.atEnd) layer = r.u32();
  return { lanes, size, scale, time, uniforms, glsl, layer };
}

/**
 * compile links code's program in gl: { program, setters, samplers },
 * where each setter sets an active uniform from its lanes. It throws
 * with the compiler's log if it doesn't compile.
 */
export function compile(gl, code) {
  const sh = (type, src) => {
    const s = gl.createShader(type);
    gl.shaderSource(s, src);
    gl.compileShader(s);
    if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) {
      const log = gl.getShaderInfoLog(s);
      gl.deleteShader(s);
      throw new Error(log);
    }
    return s;
  };
  const vs = sh(gl.VERTEX_SHADER, vertex), fs = sh(gl.FRAGMENT_SHADER, code.glsl);
  const program = gl.createProgram();
  gl.attachShader(program, vs);
  gl.attachShader(program, fs);
  gl.linkProgram(program);
  gl.deleteShader(vs);
  gl.deleteShader(fs);
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
    const log = gl.getProgramInfoLog(program);
    gl.deleteProgram(program);
    throw new Error(log);
  }
  // Where each active uniform's values come from: its uniform's lanes;
  // and the images it reads (T0...T3), by unit.
  const setters = [];
  const samplers = [];
  const count = gl.getProgramParameter(program, gl.ACTIVE_UNIFORMS);
  for (let i = 0; i < count; i++) {
    const info = gl.getActiveUniform(program, i);
    const t = /^T(\d)$/.exec(info.name);
    if (t) {
      samplers.push({ loc: gl.getUniformLocation(program, info.name), image: Number(t[1]) });
      continue;
    }
    const m = /^U(\d+)(\[0\])?$/.exec(info.name);
    if (!m) continue;
    const u = code.uniforms[Number(m[1])];
    if (!u) continue;
    setters.push({ loc: gl.getUniformLocation(program, info.name), type: info.type, lane: u.lane, lanes: u.lanes });
  }
  return { program, setters, samplers };
}

/**
 * Lanes are a program's lane values, kept between draws: u32 (as the
 * core sends them), float and int views of the same memory, and each
 * setter's views of its lanes, made once.
 */
export class Lanes {
  constructor(code) {
    this.code = code;
    this.u32 = new Uint32Array(Math.max(code.lanes, 1));
    this.f32 = new Float32Array(this.u32.buffer);
    this.i32 = new Int32Array(this.u32.buffer);
    this.views = null;
  }

  /** set takes the core's lanes (the Uniforms bytes). */
  set(bytes) {
    const k = Math.min(Math.floor(bytes.length / 4), this.u32.length);
    new Uint8Array(this.u32.buffer).set(bytes.subarray(0, k * 4));
  }

  /** host sets the host's lanes: the box in points, the scale, the time (seconds) and the layer's size in pixels (an effect's: a Shader has none). */
  host(w, h, scale, time, lw, lh) {
    const c = this.code, f = this.f32;
    f[c.size] = w;
    f[c.size + 1] = h;
    f[c.scale] = scale;
    if (c.time >= 0) f[c.time] = time;
    if (c.layer >= 0 && lw !== undefined) {
      f[c.layer] = lw;
      f[c.layer + 1] = lh;
    }
  }

  /** apply sets the program's uniforms (it's in use). */
  apply(gl, linked) {
    if (this.views?.linked !== linked) {
      this.views = { linked, list: linked.setters.map((s) => ({ f: this.f32.subarray(s.lane, s.lane + s.lanes), i: this.i32.subarray(s.lane, s.lane + s.lanes), u: this.u32.subarray(s.lane, s.lane + s.lanes) })) };
    }
    const list = this.views.list;
    for (let k = 0; k < linked.setters.length; k++) setUniform(gl, linked.setters[k], list[k]);
  }
}

function setUniform(gl, s, v) {
  switch (s.type) {
    case gl.FLOAT: gl.uniform1fv(s.loc, v.f); break;
    case gl.FLOAT_VEC2: gl.uniform2fv(s.loc, v.f); break;
    case gl.FLOAT_VEC3: gl.uniform3fv(s.loc, v.f); break;
    case gl.FLOAT_VEC4: gl.uniform4fv(s.loc, v.f); break;
    case gl.FLOAT_MAT2: gl.uniformMatrix2fv(s.loc, false, v.f); break;
    case gl.FLOAT_MAT3: gl.uniformMatrix3fv(s.loc, false, v.f); break;
    case gl.FLOAT_MAT4: gl.uniformMatrix4fv(s.loc, false, v.f); break;
    case gl.INT: case gl.BOOL: gl.uniform1iv(s.loc, v.i); break;
    case gl.INT_VEC2: case gl.BOOL_VEC2: gl.uniform2iv(s.loc, v.i); break;
    case gl.INT_VEC3: case gl.BOOL_VEC3: gl.uniform3iv(s.loc, v.i); break;
    case gl.INT_VEC4: case gl.BOOL_VEC4: gl.uniform4iv(s.loc, v.i); break;
    case gl.UNSIGNED_INT: gl.uniform1uiv(s.loc, v.u); break;
    case gl.UNSIGNED_INT_VEC2: gl.uniform2uiv(s.loc, v.u); break;
    case gl.UNSIGNED_INT_VEC3: gl.uniform3uiv(s.loc, v.u); break;
    case gl.UNSIGNED_INT_VEC4: gl.uniform4uiv(s.loc, v.u); break;
  }
}
