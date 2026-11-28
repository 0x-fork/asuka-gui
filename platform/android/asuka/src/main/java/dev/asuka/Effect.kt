package dev.asuka

import android.graphics.RenderEffect
import android.graphics.RuntimeShader
import android.os.Build
import android.util.Log
import android.view.Choreographer
import android.view.View
import androidx.annotation.RequiresApi
import java.nio.ByteBuffer
import java.nio.ByteOrder

/**
 * A view's Effect: a shader over what the view draws (its background, its
 * children and all), as Android 13's RenderEffect.createRuntimeShaderEffect
 * runs one: the AGSL reads the view's own pixels as its child shader T3.
 * The view keeps its touches, its children and what TalkBack reads; its
 * shadow, which the parent draws from its outline, is as without the
 * effect, and its opacity and transform apply to the effect's output.
 *
 * The view is clipped to its bounds (its clip bounds): the filter's output
 * is the bounds' pixels, never past them.
 *
 * Uniforms change on the same RuntimeShader (the AGSL compiled once); a
 * RenderEffect, which copies the uniforms it's made with, is made again
 * when they, the view's size or Time change. Animated, a Choreographer
 * frame callback while the view is attached moves Time each frame.
 *
 * Before Android 13 there's no RuntimeShader: the view shows its content
 * unaffected.
 */
class AsukaEffect(private val rt: AsukaRuntime) : View.OnLayoutChangeListener, View.OnAttachStateChangeListener, Choreographer.FrameCallback {
    private var view: View? = null
    private var code: AsukaShaderCode? = null
    private var words = IntArray(0)
    private var animated = false
    private var shader: Any? = null // a RuntimeShader
    private var agsl = ""
    private var failed = false
    private var start = 0L
    private var posted = false
    private val bounds = android.graphics.Rect()

    /** Puts the effect on v (the node's view, again when it's made again). */
    fun attach(v: View) {
        if (view === v) return
        detach()
        view = v
        bounds.setEmpty()
        v.addOnLayoutChangeListener(this)
        v.addOnAttachStateChangeListener(this)
        apply()
        if (v.isAttachedToWindow) post()
    }

    /** Takes it off its view: the view draws as without it. */
    fun detach() {
        val v = view ?: return
        view = null
        v.removeOnLayoutChangeListener(this)
        v.removeOnAttachStateChangeListener(this)
        unpost()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) v.setRenderEffect(null)
        v.clipBounds = null
    }

    /** The Effect prop past its flags byte: the compiled program. */
    fun setCode(flags: Int, b: ByteBuffer) {
        val c = AsukaShaderCode.decode(b)
        code = c
        animated = flags and 1 != 0
        if (c != null && words.size != c.lanes) words = IntArray(c.lanes)
        if (c == null || c.agsl != agsl) {
            agsl = c?.agsl ?: ""
            shader = null
            failed = false
        }
        start = System.nanoTime()
        apply()
        if (animated) post() else unpost()
    }

    /** EffectUniforms: the lanes, as a Shader's Uniforms. */
    fun setUniforms(b: ByteBuffer) {
        val r = b.duplicate().order(ByteOrder.LITTLE_ENDIAN)
        val n = r.remaining() / 4
        if (words.size != n) words = IntArray(maxOf(n, code?.lanes ?: 0))
        for (i in 0 until n) words[i] = r.int
        apply()
    }

    private fun apply(now: Long = System.nanoTime()) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) applyShader(now)
    }

    @RequiresApi(Build.VERSION_CODES.TIRAMISU)
    private fun applyShader(now: Long) {
        val v = view ?: return
        val c = code
        if (c == null || agsl.isEmpty() || failed) {
            v.setRenderEffect(null)
            v.clipBounds = null
            bounds.setEmpty()
            return
        }
        if (v.width == 0 || v.height == 0) return
        var s = shader as RuntimeShader?
        if (s == null) {
            try {
                s = RuntimeShader(agsl)
                shader = s
            } catch (e: IllegalArgumentException) {
                failed = true
                Log.e("asuka", "an effect's AGSL doesn't compile: ${e.message}")
                v.setRenderEffect(null)
                v.clipBounds = null
                bounds.setEmpty()
                return
            }
        }
        c.setHostLanes(words, v.width, v.height, rt.density, (now - start) / 1e9f)
        c.pack(words)
        c.setOn(s)
        v.setRenderEffect(RenderEffect.createRuntimeShaderEffect(s, "T3"))
        // The output is the view's bounds' pixels: a filter draws past them
        // (a cell sampled inside, over the edge) unless the view's clipped.
        if (bounds.right != v.width || bounds.bottom != v.height) {
            bounds.set(0, 0, v.width, v.height)
            v.clipBounds = bounds
        }
    }

    private fun post() {
        if (posted || !animated || Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) return
        posted = true
        Choreographer.getInstance().postFrameCallback(this)
    }

    private fun unpost() {
        if (!posted) return
        posted = false
        Choreographer.getInstance().removeFrameCallback(this)
    }

    override fun doFrame(frameTimeNanos: Long) {
        posted = false
        val v = view ?: return
        if (!animated || !v.isAttachedToWindow) return
        apply(frameTimeNanos)
        post()
    }

    override fun onLayoutChange(v: View, l: Int, t: Int, r: Int, b: Int, ol: Int, ot: Int, or: Int, ob: Int) {
        if (r - l != or - ol || b - t != ob - ot) apply()
    }

    override fun onViewAttachedToWindow(v: View) { post() }
    override fun onViewDetachedFromWindow(v: View) { unpost() }
}

/** Style.Effect: u8 flags (1: animated), then the program; empty: none. */
fun AsukaRuntime.setEffect(n: AsukaNode, b: ByteBuffer) {
    if (!b.hasRemaining()) {
        n.effect?.detach()
        n.effect = null
        return
    }
    val r = b.duplicate()
    val flags = r.get().toInt() and 0xff
    val e = n.effect ?: AsukaEffect(this).also { n.effect = it }
    e.setCode(flags, r.slice())
    e.attach(n.view)
}

/** Style.EffectUniforms. */
fun AsukaRuntime.setEffectUniforms(n: AsukaNode, b: ByteBuffer) {
    n.effect?.setUniforms(b)
}
