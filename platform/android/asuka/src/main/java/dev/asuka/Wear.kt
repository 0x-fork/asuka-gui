package dev.asuka

import android.annotation.SuppressLint
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.Path
import android.graphics.RectF
import android.view.InputDevice
import android.view.MotionEvent
import android.view.View
import android.view.ViewGroup
import android.widget.NumberPicker
import androidx.core.graphics.Insets
import androidx.core.widget.NestedScrollView
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.google.android.material.color.MaterialColors
import com.google.android.material.slider.Slider

/*
 * Wear OS (DESIGN.md, "Wear OS: the Android host on a watch"): the same
 * host, on a watch. What a watch has of its own is here: its round
 * screen's safe area, the time at the top, a stack's title and its swipe
 * back (Navigation.kt), the rotary input (the crown, the bezel) turning
 * what scrolls and the control last touched, lists on platters scaled at
 * the round edges (AsukaList.kt). What needs Wear's libraries (the lists'
 * layout manager, ambient mode, complications, tiles) is the asuka-wear
 * module's, which only a Wear OS build has: AsukaWear finds it.
 */

/** A round screen's inset from each edge, as a fraction of its size: the square inside the circle (Wear's guidance, 14.6%). */
const val WATCH_ROUND_INSET = 0.146f

/** A scrolling list's rows' inset from each side on a watch, as a fraction of the screen's width (Wear's list margins, 5.2%). */
const val WATCH_LIST_MARGIN = 0.052f

/** Whether the device is a watch (Wear OS). */
fun isWatch(ctx: Context): Boolean = ctx.packageManager.hasSystemFeature(PackageManager.FEATURE_WATCH)

/**
 * What the host's Wear module (platform/android/asuka-wear, in a Wear OS
 * build) does, with Wear's libraries: found by name.
 */
interface AsukaWearHost {
    /** The activity was made: ambient mode (the app stays shown, dimmed, as the wrist goes down). */
    fun attach(activity: AsukaActivity)

    /** A list's layout manager: Wear's, its rows scaled down and faded as they near the round screen's top and bottom. */
    fun listLayout(ctx: Context): LinearLayoutManager

    /** The kind's widgets (null: every kind's) changed: their complications and tiles update. */
    fun widgetsChanged(ctx: Context, kind: String?)
}

/** The Wear module, if the app was built with it (a Wear OS build). */
object AsukaWear {
    private var looked = false
    private var module: AsukaWearHost? = null

    fun host(): AsukaWearHost? {
        if (!looked) {
            looked = true
            module = try {
                Class.forName("dev.asuka.wear.AsukaWearModule").getDeclaredConstructor().newInstance() as AsukaWearHost
            } catch (_: ReflectiveOperationException) {
                null
            }
        }
        return module
    }
}

/** Whether the screen is round (most watches). */
fun AsukaRuntime.roundScreen(): Boolean = watch && app.resources.configuration.isScreenRound

/**
 * The bars over the whole window, on a watch: the system's, and on a
 * round screen the round edge's (WATCH_ROUND_INSET of the screen from each
 * edge), so the safe area is the square inside the circle.
 */
fun AsukaRuntime.watchBars(bars: Insets): Insets {
    if (!roundScreen()) return bars
    val dm = app.resources.displayMetrics
    return roundBars(bars, dm.widthPixels, dm.heightPixels)
}

/** The bars bars over a round screen w×h px: at least WATCH_ROUND_INSET of it from each edge. */
fun roundBars(bars: Insets, w: Int, h: Int): Insets {
    val x = Math.round(w * WATCH_ROUND_INSET)
    val y = Math.round(h * WATCH_ROUND_INSET)
    return Insets.of(maxOf(bars.left, x), maxOf(bars.top, y), maxOf(bars.right, x), maxOf(bars.bottom, y))
}

/** The time's band at the top of a watch's screen, in px: what the time (AsukaWearTime) takes. */
fun AsukaRuntime.timeBand(): Int = Math.round(26 * density)

// The rotary input: the crown or the bezel, a MotionEvent from a rotary
// encoder (AXIS_SCROLL). It drives what Apple Watch's Digital Crown does
// (docs/watch.md): a control the user last touched takes it (a Slider
// moves, a Wheel, a Picker or a Segmented turns), as the crown moves the
// control in focus; else the scroller that shows the most of the screen
// scrolls (its own rotary scrolling: haptics and a fling, as Wear's
// scrolling views have); else, on a screen with nothing to scroll, it
// turns a Tabs' pages.

/**
 * Where a touch went down: the Slider or Wheel under it takes the rotary
 * input until a touch goes down elsewhere.
 */
fun AsukaRuntime.rotaryTouch(e: MotionEvent, root: View) {
    if (!watch || e.actionMasked != MotionEvent.ACTION_DOWN) return
    rotaryControl = controlAt(root, e.rawX, e.rawY)
    rotaryRest = 0f
}

private fun controlAt(v: View, x: Float, y: Float): View? {
    if (!v.isShown) return null
    val at = IntArray(2)
    v.getLocationOnScreen(at)
    if (x < at[0] || y < at[1] || x >= at[0] + v.width * v.scaleX || y >= at[1] + v.height * v.scaleY) return null
    if (v is Slider || v is NumberPicker || v is AsukaPicker || v is AsukaSegmented) return v
    if (v is ViewGroup) for (i in v.childCount - 1 downTo 0) controlAt(v.getChildAt(i), x, y)?.let { return it }
    return null
}

/** A rotary input's turn under root; whether something took it. */
fun AsukaRuntime.rotary(e: MotionEvent, root: View): Boolean {
    if (!watch || e.actionMasked != MotionEvent.ACTION_SCROLL || !e.isFromSource(InputDevice.SOURCE_ROTARY_ENCODER)) return false
    val c = rotaryControl
    if (c != null && c.isAttachedToWindow && c.isShown) {
        turn(c, e)
        return true
    }
    val s = rotaryScroller(root)
    if (s != null) return s.onGenericMotionEvent(e)
    val tabs = rotaryTabs(root) ?: return false
    val steps = rotarySteps(e, 2f)
    if (steps != 0) {
        tabs.userSelect((tabs.selected + steps).coerceIn(0, tabs.pages.size - 1))
        tabs.performHapticFeedback(android.view.HapticFeedbackConstants.CLOCK_TICK)
    }
    return true
}

/** A watch's Tabs under root, shown, with pages to turn to. */
private fun rotaryTabs(root: View): AsukaTabs? {
    if (!root.isShown) return null
    if (root is AsukaTabs && root.pages.size > 1) return root
    if (root is ViewGroup) for (i in root.childCount - 1 downTo 0) rotaryTabs(root.getChildAt(i))?.let { return it }
    return null
}

/**
 * The steps a turn makes: one for each detents it turns (AXIS_SCROLL's
 * unit: a bezel's click, a crown's equivalent in its finer turns), what's
 * left kept for the next turn; a turn clockwise (down) is forward, as
 * Wear's rotary controls step.
 */
private fun AsukaRuntime.rotarySteps(e: MotionEvent, detents: Float): Int =
    rotaryAccumulate(-e.getAxisValue(MotionEvent.AXIS_SCROLL), detents)

/** Adds a turn of n detents to what the rotary input turned and hasn't made a step yet; the whole steps of unit detents it now makes. */
fun AsukaRuntime.rotaryAccumulate(px: Float, unit: Float): Int {
    val (steps, rest) = rotarySplit(rotaryRest, px, unit)
    rotaryRest = rest
    return steps
}

/** What a turn of px makes with rest left from before: whole steps of unit px (toward zero), and what's left. */
fun rotarySplit(rest: Float, px: Float, unit: Float): Pair<Int, Float> {
    val sum = rest + px
    val steps = (sum / unit).toInt()
    return steps to sum - steps * unit
}

/** The scroller under root that shows the most: the screen's list or scroll view (a stack's top screen's, a tabs' page's). */
fun rotaryScroller(root: View): View? {
    var best: View? = null
    var area = 0L
    fun walk(v: View) {
        if (v.visibility != View.VISIBLE || v.alpha == 0f || !v.isAttachedToWindow) return
        if ((v is NestedScrollView || v is RecyclerView) && (v.canScrollVertically(1) || v.canScrollVertically(-1))) {
            val r = android.graphics.Rect()
            if (v.getGlobalVisibleRect(r)) {
                val a = r.width().toLong() * r.height()
                if (a > area) { area = a; best = v }
            }
            return
        }
        if (v is ViewGroup) for (i in 0 until v.childCount) walk(v.getChildAt(i))
    }
    walk(root)
    return best
}

/** Moves the control c (a Slider, a Wheel, a Picker, a Segmented) by the turn: a step a detent, with the crown's tick. */
private fun AsukaRuntime.turn(c: View, e: MotionEvent) {
    val steps = rotarySteps(e, 1f)
    if (steps == 0) return
    turnControl(c, steps)
}

/** Moves the control c by steps, telling the core, with the crown's tick if it moved. */
fun AsukaRuntime.turnControl(c: View, steps: Int) {
    val moved = when (c) {
        is AsukaPicker -> c.stepBy(steps)
        is AsukaSegmented -> c.stepBy(steps)
        else -> null
    }
    if (moved != null) {
        if (moved) c.performHapticFeedback(android.view.HapticFeedbackConstants.CLOCK_TICK)
        return
    }
    val id = nodes.values.firstOrNull { it.view === c }?.id ?: return
    when (c) {
        is Slider -> {
            val step = if (c.stepSize > 0f) c.stepSize else (c.valueTo - c.valueFrom) / 20f
            val v = (c.value + steps * step).coerceIn(c.valueFrom, c.valueTo)
            if (v == c.value) return
            c.value = v
            emit(id, AsukaEventKind.VALUE_CHANGED) { AsukaEvents.valueChanged(id, v.toDouble()) }
        }
        is NumberPicker -> {
            val v = (c.value + steps).coerceIn(c.minValue, c.maxValue)
            if (v == c.value) return
            c.value = v
            emit(id, AsukaEventKind.SELECTED) { AsukaEvents.selected(id, v.toLong()) }
        }
        else -> return
    }
    c.performHapticFeedback(android.view.HapticFeedbackConstants.CLOCK_TICK)
}

// Scrollers on a watch: their content goes to the screen's round bottom
// edge and scrolls up from it (clipToPadding off, the round edge's room
// below the content), as Wear's scrolling screens' does.

/** Pads a scroll view or list on a watch by what the round edge covers of its bottom; again as it moves. */
fun AsukaRuntime.watchScroller(v: View) {
    if (!watch) return
    (v as? ViewGroup)?.clipToPadding = false
    v.addOnLayoutChangeListener { view, _, _, _, _, _, _, _, _ -> view.post { padWatchScroller(view) } }
}

private fun AsukaRuntime.padWatchScroller(v: View) {
    if (!v.isAttachedToWindow) return
    val ins = insetsOver(v, v.width, v.height)
    val bottom = maxOf(ins.bottom, Math.round(8 * density))
    if (v.paddingBottom != bottom) v.setPaddingRelative(v.paddingStart, v.paddingTop, v.paddingEnd, bottom)
}

/**
 * The pattern of the time a watch shows at its top, in the locale's order
 * and the user's 12 or 24 hours: the hours and minutes alone, no AM or PM
 * (as Wear's TimeText shows it).
 */
fun watchTimePattern(locale: java.util.Locale, is24: Boolean): String {
    val p = android.text.format.DateFormat.getBestDateTimePattern(locale, if (is24) "Hm" else "hm")
    // The day period, with the spaces around it (a narrow no-break one too).
    return p.replace(Regex("[\\s\u202f\u00a0]*a+[\\s\u202f\u00a0]*"), "").trim()
}

/**
 * The time, at the top of a watch's screen, as Wear's apps show it
 * (TimeText): along the round edge on a round screen. It follows the
 * minute, the user's 12 or 24 hours and the time zone.
 */
@SuppressLint("ViewConstructor")
class AsukaWearTime(private val rt: AsukaRuntime) : View(rt.themed) {
    private val paint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        typeface = android.graphics.Typeface.create("sans-serif-medium", android.graphics.Typeface.NORMAL)
    }
    private val arc = Path()
    private val oval = RectF()
    private var text = ""
    private val ticks = object : BroadcastReceiver() {
        override fun onReceive(c: Context, i: Intent) = tick()
    }

    init {
        isClickable = false
        importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_NO
    }

    fun tick() {
        val pattern = watchTimePattern(java.util.Locale.getDefault(), android.text.format.DateFormat.is24HourFormat(context))
        text = android.text.format.DateFormat.format(pattern, System.currentTimeMillis()).toString()
        contentDescription = text
        invalidate()
    }

    override fun onAttachedToWindow() {
        super.onAttachedToWindow()
        val f = IntentFilter().apply {
            addAction(Intent.ACTION_TIME_TICK)
            addAction(Intent.ACTION_TIME_CHANGED)
            addAction(Intent.ACTION_TIMEZONE_CHANGED)
        }
        androidx.core.content.ContextCompat.registerReceiver(context, ticks, f, androidx.core.content.ContextCompat.RECEIVER_NOT_EXPORTED)
        tick()
    }

    override fun onDetachedFromWindow() {
        super.onDetachedFromWindow()
        runCatching { context.unregisterReceiver(ticks) }
    }

    override fun onDraw(canvas: Canvas) {
        val d = rt.density
        // 13sp, up to a third larger at the user's largest text.
        paint.textSize = android.util.TypedValue.applyDimension(android.util.TypedValue.COMPLEX_UNIT_SP, 13f, resources.displayMetrics).coerceAtMost(17 * d)
        paint.color = MaterialColors.getColor(rt.themed, com.google.android.material.R.attr.colorOnSurface, android.graphics.Color.WHITE)
        val w = width.toFloat()
        val top = 6 * d
        if (rt.roundScreen()) {
            // Along a circle inside the screen's, the text's baseline its
            // height in from the edge.
            val r = w / 2 - top - paint.textSize * 0.8f
            val c = w / 2
            arc.reset()
            oval.set(c - r, c - r, c + r, c + r)
            arc.addArc(oval, 270f - 40f, 80f)
            val along = (r * Math.toRadians(80.0)).toFloat()
            canvas.drawTextOnPath(text, arc, (along - paint.measureText(text)) / 2, 0f, paint)
        } else {
            canvas.drawText(text, (w - paint.measureText(text)) / 2, top + paint.textSize, paint)
        }
    }
}

// Haptics on a watch (platform/device's haptic): the watch's vibrator's
// own effects, as Apple Watch plays its haptics whatever the touch
// feedback setting: a tick for a selection, a click for an impact, a
// rising double tap for a success, two strong taps for a warning, three
// for an error. Without the vibrator (or its permission, which a Wear OS
// build's manifest has), the view's feedback, as on a phone.

/** Plays kind (AsukaHaptic) on a watch's vibrator; whether it did. */
@SuppressLint("MissingPermission") // checked: without it, the view's feedback
fun AsukaRuntime.watchHaptic(kind: Int): Boolean {
    // Wear OS 3 (API 30) on: a Wear OS build's minimum.
    if (!watch || android.os.Build.VERSION.SDK_INT < 30) return false
    if (app.checkSelfPermission(android.Manifest.permission.VIBRATE) != PackageManager.PERMISSION_GRANTED) return false
    val v = if (android.os.Build.VERSION.SDK_INT >= 31) {
        app.getSystemService(android.os.VibratorManager::class.java)?.defaultVibrator
    } else {
        @Suppress("DEPRECATION") app.getSystemService(android.os.Vibrator::class.java)
    }
    if (v == null || !v.hasVibrator()) return false
    val effect = watchHapticEffect(kind, v.areAllPrimitivesSupported(android.os.VibrationEffect.Composition.PRIMITIVE_CLICK, android.os.VibrationEffect.Composition.PRIMITIVE_TICK)) ?: return false
    v.vibrate(effect)
    return true
}

/** A haptic's effect on a watch's vibrator (composed of primitives where it has them); null: none. */
@androidx.annotation.RequiresApi(30)
fun watchHapticEffect(kind: Int, primitives: Boolean): android.os.VibrationEffect? {
    fun predefined(id: Int) = android.os.VibrationEffect.createPredefined(id)
    fun composed(vararg taps: Triple<Int, Float, Int>): android.os.VibrationEffect {
        val c = android.os.VibrationEffect.startComposition()
        for ((p, scale, delay) in taps) c.addPrimitive(p, scale, delay)
        return c.compose()
    }
    val click = android.os.VibrationEffect.Composition.PRIMITIVE_CLICK
    val tick = android.os.VibrationEffect.Composition.PRIMITIVE_TICK
    return when (kind) {
        AsukaHaptic.SELECTION -> predefined(android.os.VibrationEffect.EFFECT_TICK)
        AsukaHaptic.LIGHT, AsukaHaptic.MEDIUM -> predefined(android.os.VibrationEffect.EFFECT_CLICK)
        AsukaHaptic.HEAVY -> predefined(android.os.VibrationEffect.EFFECT_HEAVY_CLICK)
        AsukaHaptic.SUCCESS -> if (primitives) composed(Triple(tick, 0.6f, 0), Triple(click, 1f, 80)) else predefined(android.os.VibrationEffect.EFFECT_DOUBLE_CLICK)
        AsukaHaptic.WARNING -> if (primitives) composed(Triple(click, 1f, 0), Triple(click, 1f, 150))
            else android.os.VibrationEffect.createWaveform(longArrayOf(0, 40, 150, 40), -1)
        AsukaHaptic.ERROR -> if (primitives) composed(Triple(click, 1f, 0), Triple(click, 1f, 100), Triple(click, 1f, 100))
            else android.os.VibrationEffect.createWaveform(longArrayOf(0, 40, 100, 40, 100, 40), -1)
        else -> null
    }
}
