package dev.asuka.wear

import android.app.PendingIntent
import android.content.Context
import android.graphics.drawable.Icon
import androidx.wear.watchface.complications.data.ColorRamp
import androidx.wear.watchface.complications.data.ComplicationData
import androidx.wear.watchface.complications.data.ComplicationText
import androidx.wear.watchface.complications.data.ComplicationType
import androidx.wear.watchface.complications.data.CountDownTimeReference
import androidx.wear.watchface.complications.data.LongTextComplicationData
import androidx.wear.watchface.complications.data.MonochromaticImage
import androidx.wear.watchface.complications.data.MonochromaticImageComplicationData
import androidx.wear.watchface.complications.data.NoDataComplicationData
import androidx.wear.watchface.complications.data.PlainComplicationText
import androidx.wear.watchface.complications.data.RangedValueComplicationData
import androidx.wear.watchface.complications.data.ShortTextComplicationData
import androidx.wear.watchface.complications.data.TimeDifferenceComplicationText
import androidx.wear.watchface.complications.data.TimeDifferenceStyle
import androidx.wear.watchface.complications.datasource.ComplicationDataTimeline
import androidx.wear.watchface.complications.datasource.ComplicationRequest
import androidx.wear.watchface.complications.datasource.SuspendingTimelineComplicationDataSourceService
import androidx.wear.watchface.complications.datasource.TimeInterval
import androidx.wear.watchface.complications.datasource.TimelineEntry
import dev.asuka.AsukaWidgets
import org.json.JSONObject
import java.time.Instant

/*
 * A watch's widgets are its complications (docs/watch.md, "Complications"):
 * asuka.toml's widgets in a watch's sizes, each kind a complication data
 * source the watch faces' pickers list by its name. Its data is the
 * entries the app set with platform/widget (AsukaWidgets keeps them), as
 * a timeline: each entry from its time, so the face changes without the
 * app. A circular size is a short text, a gauge or the symbol; a corner a
 * short text or a gauge; inline a short text; rectangular a long text
 * (CLI: wearComplicationTypes). The face draws them in its own style.
 */

/** A kind's complication data source: the CLI makes one for each (AsukaComplication_<kind>), which the manifest declares. */
open class AsukaComplicationService(private val kind: String) : SuspendingTimelineComplicationDataSourceService() {
    override suspend fun onComplicationRequest(request: ComplicationRequest): ComplicationDataTimeline? {
        val ctx = applicationContext
        return wearComplicationTimeline(ctx, request.complicationType, AsukaWidgets.entries(ctx, kind), name(), System.currentTimeMillis()) { url ->
            AsukaWidgets.open(ctx, kind, url)
        }
    }

    /** What the pickers show of it before it has data: its name, a value, a full gauge. */
    override fun getPreviewData(type: ComplicationType): ComplicationData? {
        val sample = JSONObject().put("title", name()).put("value", "42").put("progress", 0.7).put("showProgress", true)
        return wearComplication(applicationContext, type, sample, name(), null)
    }

    /** The kind's name, as asuka.toml's widgets says it (the manifest's label). */
    private fun name(): String = runCatching {
        packageManager.getServiceInfo(android.content.ComponentName(this, javaClass), 0).loadLabel(packageManager).toString()
    }.getOrDefault(kind)
}

/**
 * A complication's timeline from a kind's entries (sorted by their time):
 * the one shown now first, then each later one from its time to the next
 * one's. A type an entry can't fill (a gauge without progress) is no data.
 */
fun wearComplicationTimeline(
    ctx: Context, type: ComplicationType, entries: List<JSONObject>, name: String, now: Long, tap: (String) -> PendingIntent?,
): ComplicationDataTimeline {
    val current = AsukaWidgets.current(entries)
    val first = wearComplication(ctx, type, current, name, current?.let { tap(it.optString("url")) })
    val later = entries.filter { it.optLong("atMs") > now }
    val timeline = later.mapIndexedNotNull { i, e ->
        val start = e.optLong("atMs")
        // The next one's time, else a year on: the last one stays.
        val end = later.getOrNull(i + 1)?.optLong("atMs") ?: (start + YEAR_MS)
        val data = wearComplication(ctx, type, e, name, tap(e.optString("url")))
        if (data.type != first.type) null else TimelineEntry(TimeInterval(Instant.ofEpochMilli(start), Instant.ofEpochMilli(end)), data)
    }
    return ComplicationDataTimeline(first, timeline)
}

private const val YEAR_MS = 365L * 24 * 60 * 60 * 1000

/**
 * One entry as a complication of the type the watch face asks for: its
 * value (or title) as a short text with its title, its value and body as a
 * long text, its progress as a gauge in its tint, its symbol as an image.
 * An entry with an until shows the time left as its short text, the face
 * counting it down. Null, nothing set yet: the kind's name and a dash.
 */
fun wearComplication(ctx: Context, type: ComplicationType, e: JSONObject?, name: String, tap: PendingIntent?): ComplicationData {
    val title = e?.optString("title").orEmpty()
    val value = e?.optString("value").orEmpty()
    val body = e?.optString("body").orEmpty()
    val until = e?.optLong("untilMs") ?: 0L
    val image = e?.optString("symbol")?.let { AsukaWidgets.symbol(it) }?.let { MonochromaticImage.Builder(Icon.createWithResource(ctx, it)).build() }
    val said = text(listOf(title, value, body).filter { it.isNotEmpty() }.joinToString(" ").ifEmpty { name })
    fun short(): ComplicationText = when {
        until > 0 -> TimeDifferenceComplicationText.Builder(TimeDifferenceStyle.SHORT_SINGLE_UNIT, CountDownTimeReference(Instant.ofEpochMilli(until))).build()
        value.isNotEmpty() -> text(value)
        title.isNotEmpty() -> text(title)
        e == null -> text("—")
        else -> text(name)
    }
    // The title beside a value; alone, it's the text.
    val shortTitle = if (title.isNotEmpty() && (value.isNotEmpty() || until > 0)) text(title) else null
    return when (type) {
        ComplicationType.SHORT_TEXT -> ShortTextComplicationData.Builder(short(), said).apply {
            shortTitle?.let { setTitle(it) }
            image?.let { setMonochromaticImage(it) }
            setTapAction(tap)
        }.build()
        ComplicationType.LONG_TEXT -> {
            val long = listOf(value, body).filter { it.isNotEmpty() }.joinToString(" · ")
            LongTextComplicationData.Builder(if (long.isNotEmpty()) text(long) else short(), said).apply {
                if (long.isNotEmpty() && title.isNotEmpty()) setTitle(text(title))
                image?.let { setMonochromaticImage(it) }
                setTapAction(tap)
            }.build()
        }
        ComplicationType.RANGED_VALUE -> {
            if (e == null || !e.optBoolean("showProgress")) return NoDataComplicationData()
            val p = e.optDouble("progress", 0.0).toFloat().coerceIn(0f, 1f)
            RangedValueComplicationData.Builder(p, 0f, 1f, said).apply {
                if (value.isNotEmpty() || until > 0) setText(short())
                shortTitle?.let { setTitle(it) } ?: run { if (value.isEmpty() && title.isNotEmpty()) setTitle(text(title)) }
                image?.let { setMonochromaticImage(it) }
                AsukaWidgets.tint(e)?.let { setColorRamp(ColorRamp(intArrayOf(it, it), false)) }
                setTapAction(tap)
            }.build()
        }
        ComplicationType.MONOCHROMATIC_IMAGE -> {
            val img = image ?: MonochromaticImage.Builder(Icon.createWithResource(ctx, ctx.applicationInfo.icon)).build()
            MonochromaticImageComplicationData.Builder(img, said).setTapAction(tap).build()
        }
        else -> NoDataComplicationData()
    }
}

private fun text(s: String): ComplicationText = PlainComplicationText.Builder(s).build()
