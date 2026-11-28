package dev.asuka

import android.graphics.Canvas
import android.graphics.Matrix
import android.graphics.Path
import android.graphics.RecordingCanvas
import android.graphics.RenderEffect
import android.graphics.RenderNode
import android.graphics.Shader
import android.os.Build
import android.view.View
import android.view.ViewGroup
import android.view.ViewTreeObserver
import androidx.annotation.RequiresApi

/** A material's blur radius in dp: the thinner, the less it blurs (a bar's is a regular one's). */
fun materialBlur(m: Int): Float = when (m) {
    AsukaMaterial.ULTRA_THIN -> 10f
    AsukaMaterial.THIN -> 16f
    AsukaMaterial.THICK -> 32f
    else -> 24f // Regular, Bar
}

/**
 * What a material view blurs: what its window draws behind it, as
 * Android 12's RenderEffect blurs it (the way Dimezis's BlurView and Haze
 * do): before each frame the window draws (a pre-draw, so only when
 * something changed, never a loop), it records into a RenderNode of its
 * own what the window draws under the view: the root's background, then
 * down the view's ancestors each one's background and the children it
 * draws before the next ancestor, and before the view at last. The view
 * itself, its children and whatever comes after it (what's over it) are
 * left out, so it never reads itself. The children are recorded as their
 * RenderNodes (an Asuka view's), which the frame then draws as they are,
 * or drawn again (another ViewGroup's). Recorded in the view's own
 * coordinates, its size, the node blurs it (RenderEffect.createBlurEffect,
 * its edges clamped) and the view's background draws it, clipped to its
 * shape, under the material's tint and its children.
 *
 * What another window shows (behind a dialog, a sheet's or a popover's
 * window) isn't the view's window's: it isn't blurred.
 */
@RequiresApi(Build.VERSION_CODES.S)
class AsukaBackdrop(val view: View) : ViewTreeObserver.OnPreDrawListener, View.OnAttachStateChangeListener {
    private val node = RenderNode("AsukaMaterial")
    private var observer: ViewTreeObserver? = null
    private val path = ArrayList<View>()
    private val t = Matrix()
    private val inv = Matrix()
    private var radius = -1f
    private var recorded = false

    init {
        view.addOnAttachStateChangeListener(this)
        if (view.isAttachedToWindow) listen()
    }

    /** Its blur, in px. */
    fun setRadius(px: Float) {
        if (px == radius) return
        radius = px
        node.setRenderEffect(if (px > 0f) RenderEffect.createBlurEffect(px, px, Shader.TileMode.CLAMP) else null)
        view.invalidate()
    }

    fun dispose() {
        view.removeOnAttachStateChangeListener(this)
        unlisten()
        node.discardDisplayList()
        recorded = false
    }

    override fun onViewAttachedToWindow(v: View) = listen()
    override fun onViewDetachedFromWindow(v: View) = unlisten()

    private fun listen() {
        if (observer != null) return
        observer = view.viewTreeObserver.also { it.addOnPreDrawListener(this) }
    }

    private fun unlisten() {
        observer?.let { if (it.isAlive) it.removeOnPreDrawListener(this) }
        observer = null
    }

    override fun onPreDraw(): Boolean {
        record()
        return true
    }

    /** Draws the blurred backdrop on c, within shape (the view's background's). */
    fun draw(c: Canvas, shape: Path) {
        if (!recorded || c !is RecordingCanvas) return
        c.save()
        c.clipPath(shape)
        c.drawRenderNode(node)
        c.restore()
    }

    private fun record() {
        val w = view.width
        val h = view.height
        if (w <= 0 || h <= 0 || !view.isHardwareAccelerated) {
            recorded = false
            return
        }
        // The views from the view up to the root.
        path.clear()
        var v: View = view
        while (true) {
            path.add(v)
            v = v.parent as? View ?: break
        }
        val root = path[path.size - 1]
        // The view's place in the root: each ancestor's offset and transform.
        t.reset()
        for (i in path.size - 2 downTo 0) {
            val c = path[i]
            val p = path[i + 1]
            t.preTranslate((c.left - p.scrollX).toFloat(), (c.top - p.scrollY).toFloat())
            val m = c.matrix
            if (!m.isIdentity) t.preConcat(m)
        }
        if (!t.invert(inv)) {
            recorded = false
            return
        }
        node.setPosition(0, 0, w, h)
        val canvas = node.beginRecording(w, h)
        try {
            canvas.concat(inv)
            root.background?.draw(canvas)
            for (i in path.size - 1 downTo 1) {
                val g = path[i] as? ViewGroup ?: break
                val next = path[i - 1]
                drawBefore(canvas, g, next)
                if (next === view) break
                canvas.translate((next.left - g.scrollX).toFloat(), (next.top - g.scrollY).toFloat())
                val m = next.matrix
                if (!m.isIdentity) canvas.concat(m)
                if (g.clipChildren || next.clipToOutline) canvas.clipRect(0, 0, next.width, next.height)
                next.background?.draw(canvas)
            }
        } finally {
            node.endRecording()
        }
        recorded = true
    }

    /** g's children drawn before stop (at g's frame's origin): what's under stop among them. */
    private fun drawBefore(canvas: RecordingCanvas, g: ViewGroup, stop: View) {
        canvas.save()
        canvas.translate(-g.scrollX.toFloat(), -g.scrollY.toFloat())
        canvas.enableZ()
        for (i in 0 until g.childCount) {
            val c = g.getChildAt(i)
            if (c === stop) break
            if (c.visibility != View.VISIBLE && c.animation == null) continue
            if (g is AsukaContainer) {
                g.drawChildInto(canvas, c) // its RenderNode, with its shadow
                continue
            }
            canvas.save()
            canvas.translate(c.left.toFloat(), c.top.toFloat())
            val m = c.matrix
            if (!m.isIdentity) canvas.concat(m)
            if (g.clipChildren) canvas.clipRect(0, 0, c.width, c.height)
            if (c.alpha < 1f) canvas.saveLayerAlpha(0f, 0f, c.width.toFloat(), c.height.toFloat(), Math.round(c.alpha * 255))
            canvas.translate(-c.scrollX.toFloat(), -c.scrollY.toFloat())
            c.draw(canvas)
            canvas.restore()
        }
        canvas.disableZ()
        canvas.restore()
    }
}
