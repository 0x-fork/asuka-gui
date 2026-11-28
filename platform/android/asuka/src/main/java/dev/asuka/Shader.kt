package dev.asuka

import android.annotation.SuppressLint
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.RuntimeShader
import android.os.Build
import android.util.Log
import androidx.annotation.RequiresApi
import java.nio.ByteBuffer
import java.nio.ByteOrder

/**
 * A compiled shader (internal/shadercode's Encode) as Android reads it: its
 * AGSL, its lanes, the lanes the host sets (the box's size in points, the
 * pixels a point, Time, and an effect's content's size in pixels) and its
 * uniforms, U0, U1... in AGSL, each its lanes' arrays kept to set them
 * from (no allocation as they change).
 */
class AsukaShaderCode private constructor(
    val agsl: String,
    val lanes: Int,
    val sizeLane: Int,
    val scaleLane: Int,
    /** -1: the program has no float Time. */
    val timeLane: Int,
    /** -1: the code doesn't say (an older encoding). */
    val layerLane: Int,
    private val uniforms: Array<Uniform>,
) {
    /** A uniform: its lanes, and whether they're ints (AGSL has no uints or bools). */
    private class Uniform(val name: String, val lane: Int, val lanes: Int, val int: Boolean) {
        val floats = FloatArray(if (int) 0 else lanes)
        val ints = IntArray(if (int) lanes else 0)
        /** The program doesn't read it: AGSL dropped it, and setting it throws. */
        var dropped = false
    }

    val uniformCount: Int get() = uniforms.size

    /** Uniform i's values, as words would set them (floats; null: an int uniform). */
    fun floats(i: Int): FloatArray? = uniforms[i].let { if (it.int) null else it.floats }
    fun ints(i: Int): IntArray? = uniforms[i].let { if (it.int) it.ints else null }

    /** The lanes the host sets into words: the box w by h px at scale px a point, time in seconds (Time's lane, if any). */
    fun setHostLanes(words: IntArray, w: Int, h: Int, scale: Float, time: Float) {
        fun put(lane: Int, v: Float) { if (lane in words.indices) words[lane] = java.lang.Float.floatToRawIntBits(v) }
        put(sizeLane, w / scale)
        put(sizeLane + 1, h / scale)
        put(scaleLane, scale)
        if (timeLane >= 0) put(timeLane, time)
        if (layerLane >= 0) {
            // An effect's content is the view's own pixels: the box at its scale.
            put(layerLane, w.toFloat())
            put(layerLane + 1, h.toFloat())
        }
    }

    /** Copies words into each uniform's array. */
    fun pack(words: IntArray) {
        for (u in uniforms) {
            for (k in 0 until u.lanes) {
                val w = if (u.lane + k < words.size) words[u.lane + k] else 0
                if (u.int) u.ints[k] = w else u.floats[k] = java.lang.Float.intBitsToFloat(w)
            }
        }
    }

    /** Sets the uniforms pack filled on s. */
    @RequiresApi(Build.VERSION_CODES.TIRAMISU)
    fun setOn(s: RuntimeShader) {
        for (u in uniforms) {
            if (u.dropped || u.lanes == 0) continue
            try {
                if (u.int) s.setIntUniform(u.name, u.ints) else s.setFloatUniform(u.name, u.floats)
            } catch (_: IllegalArgumentException) {
                u.dropped = true
            }
        }
    }

    companion object {
        /** Reads Encode's bytes; null when they're cut short. */
        fun decode(b: ByteBuffer): AsukaShaderCode? {
            val r = b.duplicate().order(ByteOrder.LITTLE_ENDIAN)
            return try {
                fun str(): String = ByteArray(r.int).also { r.get(it) }.toString(Charsets.UTF_8)
                str() // the Kage source: the CPU's
                str() // Metal: Apple's
                val agsl = str()
                val lanes = r.int
                val size = r.int
                val scale = r.int
                val time = r.int - 1
                r.int // the Metal buffer's size
                repeat(lanes) { r.int } // the Metal offsets
                val n = r.int
                val us = Array(n) { i ->
                    str()
                    val lane = r.int
                    val count = r.int
                    Uniform("U$i", lane, count, r.get().toInt() != 0) // 0 float
                }
                var layer = -1
                if (r.hasRemaining()) {
                    str() // GLSL: the web's
                    str() // HLSL: Windows'
                    r.int
                    repeat(lanes) { r.int }
                    str() // GL: Linux's
                    r.int
                    repeat(lanes) { r.int }
                    if (r.remaining() >= 4) layer = r.int
                }
                AsukaShaderCode(agsl, lanes, size, scale, time, layer, us)
            } catch (_: java.nio.BufferUnderflowException) {
                null
            } catch (_: NegativeArraySizeException) {
                null
            }
        }
    }
}

/**
 * A Shader: its box drawn by the shader's AGSL program (package shadercode
 * compiles it from the app's Kage source) as a RuntimeShader, under its
 * children. Its uniforms are U0, U1..., set from the lanes the core sends;
 * the host sets the size, the scale and Time. Animated, it draws again at
 * each frame (postInvalidateOnAnimation).
 */
@SuppressLint("ViewConstructor")
class AsukaShaderView(private val rt: AsukaRuntime) : AsukaContainer(rt.themed) {
    private var code: AsukaShaderCode? = null
    private var words = IntArray(0)
    var animated = false
        set(v) { field = v; invalidate() }

    private var shader: android.graphics.Shader? = null // a RuntimeShader
    private var failed = false
    private val paint = Paint()
    private val start = System.nanoTime()

    init { setWillNotDraw(false) }

    /** The compiled shader (internal/shadercode's Encode). */
    fun setCode(b: ByteBuffer) {
        val c = AsukaShaderCode.decode(b)
        code = c
        if (c != null && words.size != c.lanes) words = IntArray(c.lanes)
        shader = null
        failed = false
        invalidate()
    }

    /** The uniforms' lanes. */
    fun setUniforms(b: ByteBuffer) {
        val r = b.duplicate().order(ByteOrder.LITTLE_ENDIAN)
        val n = r.remaining() / 4
        if (words.size != n) words = IntArray(n)
        for (i in 0 until n) words[i] = r.int
        invalidate()
    }

    override fun onDraw(canvas: Canvas) {
        super.onDraw(canvas)
        // Before Android 13 there's no AGSL: the view draws without its shader, its children over its background.
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) drawShader(canvas)
    }

    @RequiresApi(Build.VERSION_CODES.TIRAMISU)
    private fun drawShader(canvas: Canvas) {
        val c = code ?: return
        if (c.agsl.isEmpty() || width == 0 || height == 0 || words.isEmpty()) return
        var s = shader as RuntimeShader?
        if (s == null && !failed) {
            try {
                s = RuntimeShader(c.agsl)
                shader = s
            } catch (e: IllegalArgumentException) {
                failed = true
                Log.e("asuka", "a ui.Shader's AGSL doesn't compile: ${e.message}")
            }
        }
        s ?: return
        c.setHostLanes(words, width, height, rt.density, (System.nanoTime() - start) / 1e9f)
        c.pack(words)
        c.setOn(s)
        paint.shader = s
        canvas.drawRect(0f, 0f, width.toFloat(), height.toFloat(), paint)
        if (animated && isAttachedToWindow) postInvalidateOnAnimation()
    }
}
