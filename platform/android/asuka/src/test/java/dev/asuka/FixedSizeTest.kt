package dev.asuka

import android.view.ContextThemeWrapper
import android.widget.TextView
import androidx.test.core.app.ApplicationProvider
import com.google.android.material.checkbox.MaterialCheckBox
import com.google.android.material.materialswitch.MaterialSwitch
import com.google.android.material.progressindicator.CircularProgressIndicator
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

// What the host tells the core a fixed-size control is drawn at, whatever
// its frame (drawnMax, asuka_measure_max): a switch's, a checkbox's and a
// spinner's own size, however large it was measured or laid out; a
// ring's square; nothing for a view that fills its frame.
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class FixedSizeTest {
    private val ctx = ContextThemeWrapper(ApplicationProvider.getApplicationContext(), com.google.android.material.R.style.Theme_Material3_DayNight)
    private val density = ctx.resources.displayMetrics.density

    /** Its size with no limit, in dp. */
    private fun own(v: android.view.View): Pair<Float, Float> {
        val free = android.view.View.MeasureSpec.makeMeasureSpec(0, android.view.View.MeasureSpec.UNSPECIFIED)
        v.measure(free, free)
        return (v.measuredWidth / density) to (v.measuredHeight / density)
    }

    @Test fun aSwitchIsItsOwnSizeWhateverItsFrame() {
        val s = MaterialSwitch(ctx)
        val size = own(s)
        assertTrue(size.first > 0 && size.first < 300)
        // Laid out 300 wide first: still its own size.
        s.measure(android.view.View.MeasureSpec.makeMeasureSpec(Math.round(300 * density), android.view.View.MeasureSpec.EXACTLY),
            android.view.View.MeasureSpec.makeMeasureSpec(Math.round(80 * density), android.view.View.MeasureSpec.EXACTLY))
        assertEquals(size, drawnMax(AsukaKind.TOGGLE, s, density, 300f, 80f))
    }

    @Test fun aCheckboxAndASpinnerToo() {
        val c = MaterialCheckBox(ctx)
        assertEquals(own(c), drawnMax(AsukaKind.TOGGLE, c, density, 300f, 48f))
        val p = CircularProgressIndicator(ctx).apply { isIndeterminate = true }
        val max = drawnMax(AsukaKind.ACTIVITY, p, density, 300f, 300f)
        assertNotNull(max)
        assertEquals(own(p), max)
        assertTrue(max!!.first < 300)
    }

    @Test fun aRingIsTheSquareItMeasured() {
        val r = AsukaProgressRing(ctx)
        assertEquals(40f to 40f, drawnMax(AsukaKind.PROGRESS_RING, r, density, 300f, 40f))
        assertEquals(60f to 60f, drawnMax(AsukaKind.PROGRESS_RING, r, density, 60f, 60f))
    }

    @Test fun aTextFillsItsFrame() {
        assertNull(drawnMax(AsukaKind.TEXT, TextView(ctx), density, 300f, 20f))
    }
}
