package dev.asuka.wear

import android.content.Context
import android.graphics.ColorMatrix
import androidx.test.core.app.ApplicationProvider
import androidx.wear.protolayout.DeviceParametersBuilders
import androidx.wear.watchface.complications.data.ComplicationData
import androidx.wear.watchface.complications.data.ComplicationText
import androidx.wear.watchface.complications.data.ComplicationType
import androidx.wear.watchface.complications.data.LongTextComplicationData
import androidx.wear.watchface.complications.data.MonochromaticImageComplicationData
import androidx.wear.watchface.complications.data.RangedValueComplicationData
import androidx.wear.watchface.complications.data.ShortTextComplicationData
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.time.Instant
import java.util.Locale

// The Wear module's own logic: the lists' edge scaling, ambient mode's
// colors, a widget kind's entries as complications (each type, the
// timeline) and as a tile (its timeline, resources and freshness).
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = "w227dp-h227dp-round-watch-xhdpi")
class WearModuleTest {
    private val ctx get() = ApplicationProvider.getApplicationContext<Context>()
    private val now = 1_800_000_000_000L

    @Test
    fun edgeScaling() {
        // The middle: full size.
        assertEquals(AsukaEdgeTransform(1f, 1f), edgeTransform(227f, 454f))
        assertEquals(AsukaEdgeTransform(1f, 1f), edgeTransform(454f * EDGE_ZONE, 454f))
        // At either edge: Wear's edge scale and opacity.
        assertEquals(AsukaEdgeTransform(EDGE_SCALE, EDGE_ALPHA), edgeTransform(0f, 454f))
        assertEquals(AsukaEdgeTransform(EDGE_SCALE, EDGE_ALPHA), edgeTransform(454f, 454f))
        // Past the edge (a row half off the screen): no smaller.
        assertEquals(AsukaEdgeTransform(EDGE_SCALE, EDGE_ALPHA), edgeTransform(-30f, 454f))
        // Shrinking steadily toward the edge, the same at both ends.
        var last = 1f
        for (y in listOf(100f, 80f, 60f, 40f, 20f)) {
            val t = edgeTransform(y, 454f)
            assertTrue("$y: ${t.scale} < $last", t.scale < last)
            assertEquals(t, edgeTransform(454f - y, 454f))
            last = t.scale
        }
        assertEquals(AsukaEdgeTransform(1f, 1f), edgeTransform(10f, 0f))
    }

    @Test
    fun edgeLayout() {
        // A plain RecyclerView's (a List's is the host's, not Wear's own):
        // the rows at the edges scaled, the middle's not, again as it scrolls.
        val rv = androidx.recyclerview.widget.RecyclerView(ctx)
        rv.layoutManager = AsukaEdgeLayoutManager(ctx)
        rv.adapter = object : androidx.recyclerview.widget.RecyclerView.Adapter<androidx.recyclerview.widget.RecyclerView.ViewHolder>() {
            override fun getItemCount() = 30
            override fun onCreateViewHolder(p: android.view.ViewGroup, t: Int) = object : androidx.recyclerview.widget.RecyclerView.ViewHolder(
                android.view.View(ctx).apply { layoutParams = android.view.ViewGroup.LayoutParams(454, 60) }) {}
            override fun onBindViewHolder(h: androidx.recyclerview.widget.RecyclerView.ViewHolder, i: Int) {}
        }
        fun lay() {
            rv.measure(android.view.View.MeasureSpec.makeMeasureSpec(454, android.view.View.MeasureSpec.EXACTLY), android.view.View.MeasureSpec.makeMeasureSpec(454, android.view.View.MeasureSpec.EXACTLY))
            rv.layout(0, 0, 454, 454)
        }
        lay()
        assertTrue(rv.childCount > 5)
        val first = rv.getChildAt(0)
        assertEquals(edgeTransform(30f, 454f).scale, first.scaleX, 0.001f)
        assertTrue(first.scaleX < 1f && first.alpha < 1f)
        val middle = (0 until rv.childCount).map { rv.getChildAt(it) }.first { it.top <= 227 && it.bottom >= 227 }
        assertEquals(1f, middle.scaleX, 0f)
        rv.scrollBy(0, 120)
        val nowFirst = rv.getChildAt(0)
        assertEquals(edgeTransform(nowFirst.top + 30f, 454f).scale, nowFirst.scaleX, 0.001f)
    }

    private fun apply(m: ColorMatrix, r: Float, g: Float, b: Float): FloatArray {
        val a = m.array
        fun ch(i: Int) = (a[i * 5] * r + a[i * 5 + 1] * g + a[i * 5 + 2] * b + a[i * 5 + 4]).coerceIn(0f, 255f)
        return floatArrayOf(ch(0), ch(1), ch(2))
    }

    @Test
    fun ambientColors() {
        // Gray, dimmed: a bright red is a dim gray.
        val red = apply(ambientMatrix(false), 255f, 0f, 0f)
        assertEquals(red[0], red[1], 0.01f)
        assertEquals(red[1], red[2], 0.01f)
        assertTrue(red[0] < 0.6f * 255)
        val white = apply(ambientMatrix(false), 255f, 255f, 255f)
        assertEquals(0.6f * 255, white[0], 0.5f)
        // Low-bit: black or white.
        val lowWhite = apply(ambientMatrix(true), 255f, 255f, 255f)
        val lowDark = apply(ambientMatrix(true), 40f, 40f, 40f)
        assertEquals(255f, lowWhite[0], 0.01f)
        assertEquals(0f, lowDark[0], 0.01f)
    }

    private fun text(t: ComplicationText?): String? = t?.getTextAt(ctx.resources, Instant.ofEpochMilli(now))?.toString()

    private fun energy() = JSONObject().put("title", "Energy").put("value", "72%").put("body", "Charged").put("symbol", "bolt.fill")
        .put("progress", 0.72).put("showProgress", true).put("tint", "#34c759ff").put("url", "app://energy")

    @Test
    fun complicationTypes() {
        val e = energy()
        val short = wearComplication(ctx, ComplicationType.SHORT_TEXT, e, "Energy", null) as ShortTextComplicationData
        assertEquals("72%", text(short.text))
        assertEquals("Energy", text(short.title))
        assertNotNull(short.monochromaticImage)
        val long = wearComplication(ctx, ComplicationType.LONG_TEXT, e, "Energy", null) as LongTextComplicationData
        assertEquals("72% · Charged", text(long.text))
        assertEquals("Energy", text(long.title))
        val ranged = wearComplication(ctx, ComplicationType.RANGED_VALUE, e, "Energy", null) as RangedValueComplicationData
        assertEquals(0.72f, ranged.value, 0.001f)
        assertEquals(0f, ranged.min, 0f)
        assertEquals(1f, ranged.max, 0f)
        assertEquals(0xff34c759.toInt(), ranged.colorRamp!!.colors[0])
        val image = wearComplication(ctx, ComplicationType.MONOCHROMATIC_IMAGE, e, "Energy", null)
        assertTrue(image is MonochromaticImageComplicationData)
        // Said whole to the screen reader.
        assertEquals("Energy 72% Charged", text(short.contentDescription))
    }

    @Test
    fun complicationEdges() {
        // A gauge without progress: no data, the face's empty slot.
        val plain = JSONObject().put("title", "Steps").put("value", "8,012")
        assertEquals(ComplicationType.NO_DATA, wearComplication(ctx, ComplicationType.RANGED_VALUE, plain, "Steps", null).type)
        // A title alone is the text, with no title beside it.
        val titled = wearComplication(ctx, ComplicationType.SHORT_TEXT, JSONObject().put("title", "Walk"), "Steps", null) as ShortTextComplicationData
        assertEquals("Walk", text(titled.text))
        assertNull(titled.title)
        // Nothing set yet: a dash, and the kind's name for the reader.
        val none = wearComplication(ctx, ComplicationType.SHORT_TEXT, null, "Steps", null) as ShortTextComplicationData
        assertEquals("—", text(none.text))
        assertEquals("Steps", text(none.contentDescription))
        // No symbol: the app's icon as the image.
        assertTrue(wearComplication(ctx, ComplicationType.MONOCHROMATIC_IMAGE, plain, "Steps", null) is MonochromaticImageComplicationData)
        // An until: the time left, which the face counts down.
        val timer = JSONObject().put("title", "Tea").put("untilMs", now + 5 * 60_000)
        val t = wearComplication(ctx, ComplicationType.SHORT_TEXT, timer, "Timer", null) as ShortTextComplicationData
        assertEquals("Tea", text(t.title))
        assertTrue(text(t.text)!!.contains("5"))
        assertEquals(ComplicationType.NO_DATA, wearComplication(ctx, ComplicationType.PHOTO_IMAGE, plain, "Steps", null).type)
    }

    private fun at(ms: Long, value: String) = JSONObject().put("atMs", ms).put("title", "Steps").put("value", value)

    @Test
    fun complicationTimeline() {
        val entries = listOf(at(now - 60_000, "1"), at(now + 60_000, "2"), at(now + 120_000, "3"))
        val tl = wearComplicationTimeline(ctx, ComplicationType.SHORT_TEXT, entries, "Steps", now) { null }
        // Now's first; each later one from its time to the next one's, the last for a year.
        assertEquals("1", text((tl.defaultComplicationData as ShortTextComplicationData).text))
        val later = tl.timelineEntries.toList()
        assertEquals(2, later.size)
        assertEquals(Instant.ofEpochMilli(now + 60_000), later[0].validity.start)
        assertEquals(Instant.ofEpochMilli(now + 120_000), later[0].validity.end)
        assertEquals("2", text((later[0].complicationData as ShortTextComplicationData).text))
        assertEquals(Instant.ofEpochMilli(now + 120_000 + 365L * 24 * 60 * 60 * 1000), later[1].validity.end)
        // None set: the default alone.
        val empty = wearComplicationTimeline(ctx, ComplicationType.SHORT_TEXT, emptyList(), "Steps", now) { null }
        assertEquals(0, empty.timelineEntries.size)
        // A later entry that can't be the default's type is left out.
        val mixed = listOf(energy().put("atMs", now - 1), at(now + 60_000, "2"))
        val ranged = wearComplicationTimeline(ctx, ComplicationType.RANGED_VALUE, mixed, "Energy", now) { null }
        assertEquals(ComplicationType.RANGED_VALUE, (ranged.defaultComplicationData as ComplicationData).type)
        assertEquals(0, ranged.timelineEntries.size)
    }

    private fun device() = DeviceParametersBuilders.DeviceParameters.Builder()
        .setScreenWidthDp(227).setScreenHeightDp(227).setScreenDensity(2f)
        .setScreenShape(DeviceParametersBuilders.SCREEN_SHAPE_ROUND).build()

    @Test
    fun tiles() {
        val entries = listOf(energy().put("atMs", now - 60_000), at(now + 60_000, "2"))
        val tile = wearTile(ctx, device(), entries, "Energy", now)
        val tl = tile.tileTimeline!!.timelineEntries
        assertEquals(2, tl.size)
        // The current one shows from now; the next from its time.
        assertNull(tl[0].validity?.startMillis?.takeIf { it > 0 })
        assertEquals(now + 60_000, tl[0].validity!!.endMillis)
        assertEquals(now + 60_000, tl[1].validity!!.startMillis)
        // The symbols it shows are its resources.
        assertEquals("bolt.fill", tile.resourcesVersion)
        val res = wearTileResources(entries)
        assertTrue(res.idToImageMapping.containsKey("symbol/bolt.fill"))
        assertEquals(0L, tile.freshnessIntervalMillis)
        // Counting down: again each minute.
        val timer = wearTile(ctx, device(), listOf(JSONObject().put("title", "Tea").put("untilMs", now + 600_000)), "Timer", now)
        assertEquals(60_000L, timer.freshnessIntervalMillis)
        assertEquals("0", timer.resourcesVersion)
        // Nothing set: one entry, the kind's name.
        assertEquals(1, wearTile(ctx, device(), emptyList(), "Energy", now).tileTimeline!!.timelineEntries.size)
    }

    @Test
    fun timeLeftWords() {
        assertEquals("12 min", timeLeft(11 * 60_000 + 1, Locale.US))
        assertEquals("1 hr, 5 min", timeLeft(65 * 60_000, Locale.US))
        assertEquals("0 min", timeLeft(-5, Locale.US))
        assertTrue(timeLeft(65 * 60_000, Locale.JAPAN).contains("5"))
    }
}
