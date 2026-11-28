package dev.asuka

import android.annotation.SuppressLint
import android.content.res.ColorStateList
import android.text.TextUtils
import android.view.Gravity
import android.view.MotionEvent
import android.view.VelocityTracker
import android.view.View
import android.view.ViewConfiguration
import android.view.ViewGroup
import android.widget.TextView
import androidx.core.widget.TextViewCompat
import com.google.android.material.button.MaterialButton
import com.google.android.material.color.MaterialColors

/*
 * A watch's navigation (Wear OS): a stack's screen has its title at the
 * top, under the time, in place of a phone's top app bar, and its first
 * bar button under the title (a watch has no room for more); a pushed
 * screen goes back with a swipe from the left, as Wear's swipe to dismiss
 * does (the system's dismisses the app from its first screen). Tabs are
 * pages side by side, swiped between, with Wear's page dots.
 */

/** A watch's stack header: the top screen's title, centered under the time, and its first bar button. */
@SuppressLint("ViewConstructor")
class AsukaWearHeader(private val rt: AsukaRuntime) : ViewGroup(rt.themed) {
    private val title = TextView(rt.themed).apply {
        gravity = Gravity.CENTER
        maxLines = 1
        ellipsize = TextUtils.TruncateAt.END
        TextViewCompat.setTextAppearance(this, R.style.TextAppearance_Asuka_Headline)
        isFocusable = false
        importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_YES
        androidx.core.view.ViewCompat.setAccessibilityHeading(this, true)
    }
    private var button: MaterialButton? = null
    private var shown: AsukaAction? = null

    init {
        addView(title)
        restyle()
    }

    fun restyle() {
        title.setTextColor(MaterialColors.getColor(rt.themed, com.google.android.material.R.attr.colorOnSurface, android.graphics.Color.WHITE))
        button?.let { removeView(it); button = null; shown?.let { a -> shown = null; showAction(a, actionScreen) } }
    }

    private var actionScreen = 0

    /** Shows the screen's title and its first action (screen: its node, which the action's tap goes to). */
    fun show(text: String, action: AsukaAction?, screen: Int) {
        title.text = text
        title.visibility = if (text.isEmpty()) GONE else VISIBLE
        if (action == null) {
            button?.let { removeView(it) }
            button = null
            shown = null
        } else showAction(action, screen)
        requestLayout()
    }

    private fun showAction(a: AsukaAction, screen: Int) {
        actionScreen = screen
        val b = button ?: MaterialButton(android.view.ContextThemeWrapper(rt.themed, R.style.ThemeOverlay_Asuka_TonalButton)).also {
            it.isAllCaps = false
            it.minHeight = Math.round(32 * rt.density)
            it.minimumHeight = it.minHeight
            it.setPadding(Math.round(12 * rt.density), 0, Math.round(12 * rt.density), 0)
            button = it
            addView(it)
        }
        shown = a
        val icon = if (a.icon.isNotEmpty()) rt.symbol(a.icon) else null
        if (icon != null) {
            b.icon = icon
            b.iconGravity = MaterialButton.ICON_GRAVITY_TEXT_START
            b.iconPadding = 0
            b.text = ""
            b.contentDescription = a.title
            b.iconTint = ColorStateList.valueOf(MaterialColors.getColor(rt.themed, com.google.android.material.R.attr.colorOnSurface, android.graphics.Color.WHITE))
        } else {
            b.icon = null
            b.text = a.title
            b.contentDescription = null
        }
        b.isEnabled = !a.disabled
        b.setOnClickListener {
            val id = actionScreen
            val index = a.index
            rt.emit(id, AsukaEventKind.ACTION) { AsukaEvents.action(id, index) }
        }
    }

    override fun onMeasure(widthSpec: Int, heightSpec: Int) {
        val w = MeasureSpec.getSize(widthSpec)
        // Inside the round edge: the title is near the top, where the
        // screen is narrow.
        val side = if (rt.roundScreen()) Math.round(w * WATCH_ROUND_INSET) else Math.round(12 * rt.density)
        val inner = maxOf(0, w - 2 * side)
        var h = rt.timeBand()
        if (title.visibility != GONE) {
            title.measure(MeasureSpec.makeMeasureSpec(inner, MeasureSpec.EXACTLY), MeasureSpec.makeMeasureSpec(0, MeasureSpec.UNSPECIFIED))
            h += title.measuredHeight
        }
        button?.let {
            it.measure(MeasureSpec.makeMeasureSpec(inner, MeasureSpec.AT_MOST), MeasureSpec.makeMeasureSpec(Math.round(32 * rt.density), MeasureSpec.EXACTLY))
            h += Math.round(4 * rt.density) + it.measuredHeight
        }
        h += Math.round(4 * rt.density)
        setMeasuredDimension(w, h)
    }

    override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {
        val w = r - l
        var y = rt.timeBand()
        if (title.visibility != GONE) {
            val x = (w - title.measuredWidth) / 2
            title.layout(x, y, x + title.measuredWidth, y + title.measuredHeight)
            y += title.measuredHeight
        }
        button?.let {
            y += Math.round(4 * rt.density)
            val x = (w - it.measuredWidth) / 2
            it.layout(x, y, x + it.measuredWidth, y + it.measuredHeight)
        }
    }
}

/**
 * Wear's swipe to dismiss for a stack's pushed screen: a swipe from the
 * left drags the screen right, the one below showing under it, and
 * released far enough (a third of the screen) or flung, it goes back; else
 * it springs back. A screen that takes back itself (ui.OnBack) doesn't
 * move: the swipe asks the core.
 */
class AsukaSwipeBack(private val stack: AsukaStack, private val rt: AsukaRuntime) {
    private val slop = ViewConfiguration.get(stack.context).scaledTouchSlop
    private var downX = 0f
    private var downY = 0f
    private var dragging = false
    private var moving = false
    private var tracker: VelocityTracker? = null

    /** Whether a swipe now goes back: a pushed screen that allows it. */
    fun can(): Boolean {
        val t = stack.top ?: return false
        return stack.screens.size >= 2 && (t.view as AsukaScreen).backGesture
    }

    fun intercept(e: MotionEvent): Boolean {
        when (e.actionMasked) {
            MotionEvent.ACTION_DOWN -> {
                downX = e.rawX
                downY = e.rawY
                dragging = false
                tracker?.recycle()
                tracker = VelocityTracker.obtain().also { it.addMovement(e) }
            }
            MotionEvent.ACTION_MOVE -> {
                tracker?.addMovement(e)
                val dx = e.rawX - downX
                val dy = e.rawY - downY
                if (!dragging && can() && dx > slop && dx > 2 * Math.abs(dy) && !scrollsLeft(stack, e.rawX, e.rawY)) {
                    dragging = true
                    val t = stack.top
                    moving = t != null && !t.intercepts
                    if (moving) stack.backStarted()
                    return true
                }
            }
        }
        return dragging
    }

    fun touch(e: MotionEvent): Boolean {
        if (!dragging) return e.actionMasked == MotionEvent.ACTION_DOWN && can()
        tracker?.addMovement(e)
        val dx = maxOf(0f, e.rawX - downX)
        when (e.actionMasked) {
            MotionEvent.ACTION_MOVE -> if (moving) stack.top?.view?.translationX = dx
            MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> {
                val t = tracker
                t?.computeCurrentVelocity(1000)
                val vx = t?.xVelocity ?: 0f
                t?.recycle()
                tracker = null
                dragging = false
                if (e.actionMasked == MotionEvent.ACTION_UP && swipeBackGoes(dx, stack.width.toFloat(), vx, slop.toFloat(), rt.density)) {
                    rt.userPop(stack)
                } else if (moving) {
                    stack.backCancelled()
                }
            }
        }
        return true
    }

    /** Whether a view under the point, inside v, scrolls to the left: it takes the swipe, not the stack. */
    private fun scrollsLeft(v: View, x: Float, y: Float): Boolean {
        if (v !is ViewGroup) return false
        val at = IntArray(2)
        for (i in v.childCount - 1 downTo 0) {
            val c = v.getChildAt(i)
            if (c.visibility != View.VISIBLE) continue
            c.getLocationOnScreen(at)
            if (x < at[0] || y < at[1] || x >= at[0] + c.width || y >= at[1] + c.height) continue
            if (c.canScrollHorizontally(-1)) return true
            if (scrollsLeft(c, x, y)) return true
        }
        return false
    }
}

/**
 * Whether a swipe back released dx px right of where it began, in a stack
 * width px wide, moving vx px a second, goes back: past a third of the
 * screen, or flung right (1000dp a second) past the touch slop.
 */
fun swipeBackGoes(dx: Float, width: Float, vx: Float, slop: Float, density: Float): Boolean =
    dx > width / 3f || vx > 1000 * density && dx > slop

/**
 * The page a watch's Tabs turns to as a drag released dx px from where it
 * began, in pages width px wide, moving vx px a second: the next (1) or the
 * one before (-1) past a third of the width or flung that way (800dp a
 * second), else none (0).
 */
fun pagerStep(dx: Float, width: Float, vx: Float, density: Float): Int {
    if (dx == 0f) return 0
    val fast = Math.abs(vx) > 800 * density && Math.signum(vx) == Math.signum(dx)
    if (Math.abs(dx) <= width / 3 && !fast) return 0
    return if (dx < 0) 1 else -1
}

/**
 * A watch's Tabs: its pages side by side, a swipe left or right turning
 * to the next or the one before (the first page's swipe right is the
 * system's: it dismisses the app), and Wear's page dots at the bottom.
 */
class AsukaWearPager(private val tabs: AsukaTabs, private val rt: AsukaRuntime) {
    private val slop = ViewConfiguration.get(tabs.context).scaledTouchSlop
    private var downX = 0f
    private var downY = 0f
    private var dragging = false
    private var tracker: VelocityTracker? = null
    val dots = AsukaWearDots(rt)

    fun canScroll(direction: Int): Boolean = if (direction < 0) tabs.selected > 0 else tabs.selected < tabs.pages.size - 1

    fun intercept(e: MotionEvent): Boolean {
        when (e.actionMasked) {
            MotionEvent.ACTION_DOWN -> {
                downX = e.rawX
                downY = e.rawY
                dragging = false
                tracker?.recycle()
                tracker = VelocityTracker.obtain().also { it.addMovement(e) }
            }
            MotionEvent.ACTION_MOVE -> {
                tracker?.addMovement(e)
                val dx = e.rawX - downX
                val dy = e.rawY - downY
                val dir = if (dx > 0) -1 else 1
                if (!dragging && Math.abs(dx) > slop && Math.abs(dx) > 2 * Math.abs(dy) && canScroll(dir) && !childScrolls(tabs.current?.view, dir, e.rawX, e.rawY)) {
                    dragging = true
                    return true
                }
            }
        }
        return dragging
    }

    fun touch(e: MotionEvent): Boolean {
        if (!dragging) return false
        tracker?.addMovement(e)
        val w = tabs.width.toFloat().coerceAtLeast(1f)
        var dx = e.rawX - downX
        if (!canScroll(-1)) dx = minOf(dx, 0f)
        if (!canScroll(1)) dx = maxOf(dx, 0f)
        when (e.actionMasked) {
            MotionEvent.ACTION_MOVE -> place(dx)
            MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> {
                val t = tracker
                t?.computeCurrentVelocity(1000)
                val vx = t?.xVelocity ?: 0f
                t?.recycle()
                tracker = null
                dragging = false
                settle(dx, if (e.actionMasked == MotionEvent.ACTION_UP) pagerStep(dx, w, vx, rt.density) else 0)
            }
        }
        return true
    }

    /** Shows the pages dragged dx: the current one and the one it uncovers. */
    private fun place(dx: Float) {
        val w = tabs.width.toFloat()
        val i = tabs.selected
        for ((j, p) in tabs.pages.withIndex()) {
            val v = p.view
            when (j) {
                i -> { v.visibility = View.VISIBLE; v.translationX = dx }
                i - 1 -> { v.visibility = if (dx > 0) View.VISIBLE else View.INVISIBLE; v.translationX = dx - w }
                i + 1 -> { v.visibility = if (dx < 0) View.VISIBLE else View.INVISIBLE; v.translationX = dx + w }
            }
        }
    }

    /** Ends a drag at dx: turned by step pages (-1, 0, 1), sliding there. */
    private fun settle(dx: Float, step: Int) {
        val w = tabs.width.toFloat()
        val i = tabs.selected
        val to = i + step
        val end = -step * w
        val a = android.animation.ValueAnimator.ofFloat(dx, end).setDuration(200)
        a.interpolator = android.view.animation.DecelerateInterpolator()
        a.addUpdateListener { place(it.animatedValue as Float) }
        a.addListener(object : android.animation.AnimatorListenerAdapter() {
            override fun onAnimationEnd(an: android.animation.Animator) {
                for (p in tabs.pages) p.view.translationX = 0f
                if (to != i) tabs.userSelect(to) else tabs.select(i)
            }
        })
        a.start()
    }

    /** Whether a view under the point inside v scrolls that way itself (a horizontal Scroll). */
    private fun childScrolls(v: View?, dir: Int, x: Float, y: Float): Boolean {
        if (v == null) return false
        if (v !== tabs.current?.view && v.canScrollHorizontally(dir)) return true
        if (v !is ViewGroup) return false
        val at = IntArray(2)
        for (i in v.childCount - 1 downTo 0) {
            val c = v.getChildAt(i)
            if (c.visibility != View.VISIBLE) continue
            c.getLocationOnScreen(at)
            if (x < at[0] || y < at[1] || x >= at[0] + c.width || y >= at[1] + c.height) continue
            if (childScrolls(c, dir, x, y)) return true
        }
        return false
    }
}

/** Wear's page dots: one for each page, the selected one bright, at the bottom of a watch's Tabs. */
@SuppressLint("ViewConstructor")
class AsukaWearDots(private val rt: AsukaRuntime) : View(rt.themed) {
    var count = 0
        set(v) { field = v; invalidate() }
    var selected = 0
        set(v) { field = v; invalidate() }
    private val paint = android.graphics.Paint(android.graphics.Paint.ANTI_ALIAS_FLAG)

    init { importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_NO }

    override fun onDraw(canvas: android.graphics.Canvas) {
        if (count < 2) return
        val d = rt.density
        val r = 3 * d
        val gap = 10 * d
        val on = MaterialColors.getColor(rt.themed, com.google.android.material.R.attr.colorOnSurface, android.graphics.Color.WHITE)
        val x0 = (width - (count - 1) * gap) / 2
        val y = height / 2f
        for (i in 0 until count) {
            paint.color = if (i == selected) on else (on and 0x00ffffff) or 0x66000000
            canvas.drawCircle(x0 + i * gap, y, if (i == selected) r * 1.25f else r, paint)
        }
    }
}
