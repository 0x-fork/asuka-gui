package dev.asuka

import android.content.pm.PackageManager
import android.util.TypedValue
import androidx.core.graphics.Insets
import androidx.test.core.app.ApplicationProvider
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import java.util.Locale

// Wear OS (Wear.kt, WearNavigation.kt, values-watch): a round screen's
// safe area, the rotary input's steps, a swipe back's and a page turn's
// decisions, the time's pattern, the haptics' effects, and the look an
// app that sets no style has on a watch.
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34])
class WearTest {
    private val app get() = ApplicationProvider.getApplicationContext<android.app.Application>()

    @Test
    fun roundScreenSafeArea() {
        // A 454px round screen: 14.6% in from each edge, the square inside
        // the circle; bars bigger than that stay.
        assertEquals(Insets.of(66, 66, 66, 66), roundBars(Insets.NONE, 454, 454))
        assertEquals(Insets.of(66, 80, 66, 66), roundBars(Insets.of(0, 80, 0, 0), 454, 454))
        assertEquals(Insets.of(56, 56, 56, 56), roundBars(Insets.NONE, 384, 384))
    }

    @Test
    fun rotarySteps() {
        // 24px a step: a turn of 30 makes one, 6 left for the next.
        assertEquals(1 to 6f, rotarySplit(0f, 30f, 24f))
        assertEquals(1 to 2f, rotarySplit(6f, 20f, 24f))
        assertEquals(0 to 10f, rotarySplit(0f, 10f, 24f))
        // Turned back: steps the other way, what's left kept.
        assertEquals(-1 to -6f, rotarySplit(0f, -30f, 24f))
        assertEquals(0 to -4f, rotarySplit(6f, -10f, 24f))
        assertEquals(3 to 0f, rotarySplit(0f, 72f, 24f))
    }

    @Test
    fun swipeBack() {
        val d = 2f
        // Past a third of a 454px screen: back.
        assertTrue(swipeBackGoes(160f, 454f, 0f, 16f, d))
        assertFalse(swipeBackGoes(140f, 454f, 0f, 16f, d))
        // Flung right (over 1000dp/s) past the slop: back, however short.
        assertTrue(swipeBackGoes(40f, 454f, 2400f, 16f, d))
        assertFalse(swipeBackGoes(10f, 454f, 2400f, 16f, d))
        assertFalse(swipeBackGoes(40f, 454f, 1800f, 16f, d))
    }

    @Test
    fun pageTurns() {
        val d = 2f
        assertEquals(1, pagerStep(-200f, 454f, 0f, d)) // dragged left: the next
        assertEquals(-1, pagerStep(200f, 454f, 0f, d)) // right: the one before
        assertEquals(0, pagerStep(-100f, 454f, 0f, d)) // not far: springs back
        assertEquals(1, pagerStep(-40f, 454f, -2000f, d)) // flung left
        assertEquals(0, pagerStep(-40f, 454f, 2000f, d)) // flung against the drag
        assertEquals(0, pagerStep(0f, 454f, -2000f, d))
    }

    @Test
    fun timePattern() {
        // The hours and minutes alone: no AM or PM.
        assertEquals("h:mm", watchTimePattern(Locale.US, false))
        assertEquals("HH:mm", watchTimePattern(Locale.US, true))
        assertFalse(watchTimePattern(Locale.JAPAN, false).contains('a'))
        assertFalse(watchTimePattern(Locale.KOREA, false).contains('a'))
        assertEquals("H:mm", watchTimePattern(Locale.GERMANY, true).replace("HH", "H"))
    }

    @Test
    fun hapticEffects() {
        for (k in listOf(AsukaHaptic.SELECTION, AsukaHaptic.LIGHT, AsukaHaptic.MEDIUM, AsukaHaptic.HEAVY, AsukaHaptic.SUCCESS, AsukaHaptic.WARNING, AsukaHaptic.ERROR)) {
            assertNotNull("haptic $k", watchHapticEffect(k, true))
            assertNotNull("haptic $k without primitives", watchHapticEffect(k, false))
        }
        assertNull(watchHapticEffect(99, true))
    }

    @Test
    fun watchFeature() {
        assertFalse(isWatch(app))
        shadowOf(app.packageManager).setSystemFeature(PackageManager.FEATURE_WATCH, true)
        assertTrue(isWatch(app))
    }

    private fun themed() = androidx.appcompat.view.ContextThemeWrapper(app, R.style.Theme_Asuka)

    private fun attr(ctx: android.content.Context, a: Int): TypedValue = TypedValue().also { ctx.theme.resolveAttribute(a, it, true) }

    private fun textSizeSp(style: Int): Float {
        val a = app.obtainStyledAttributes(style, intArrayOf(android.R.attr.textSize))
        val px = a.getDimension(0, 0f)
        a.recycle()
        return px / app.resources.displayMetrics.scaledDensity
    }

    @Test
    @Config(qualifiers = "w227dp-h227dp-round-watch-xhdpi")
    fun watchLook() {
        val ctx = themed()
        // Dark, on black, as Wear's apps are.
        assertEquals(android.graphics.Color.BLACK, com.google.android.material.color.MaterialColors.getColor(ctx, com.google.android.material.R.attr.colorSurface, 0))
        assertEquals(0xFF252626.toInt(), com.google.android.material.color.MaterialColors.getColor(ctx, com.google.android.material.R.attr.colorSurfaceContainer, 0))
        // A button is Wear's: a 52dp tall pill, on the surface container.
        assertEquals(R.style.Widget_Asuka_Wear_Button, attr(ctx, com.google.android.material.R.attr.materialButtonStyle).resourceId)
        val b = com.google.android.material.button.MaterialButton(ctx)
        assertEquals(Math.round(52 * app.resources.displayMetrics.density), b.minHeight)
        // Wear's type scale: titles smaller than a phone's.
        assertEquals(24f, textSizeSp(R.style.TextAppearance_Asuka_Title), 0.01f)
        assertEquals(30f, textSizeSp(R.style.TextAppearance_Asuka_LargeTitle), 0.01f)
        assertEquals(16f, textSizeSp(R.style.TextAppearance_Asuka_Body), 0.01f)
        assertTrue(app.resources.configuration.isScreenRound)
    }

    @Test
    fun phoneLook() {
        // A phone keeps Material 3's.
        assertEquals(28f, textSizeSp(R.style.TextAppearance_Asuka_Title), 0.01f)
        assertEquals(36f, textSizeSp(R.style.TextAppearance_Asuka_LargeTitle), 0.01f)
        assertFalse(attr(themed(), com.google.android.material.R.attr.materialButtonStyle).resourceId == R.style.Widget_Asuka_Wear_Button)
    }
}
