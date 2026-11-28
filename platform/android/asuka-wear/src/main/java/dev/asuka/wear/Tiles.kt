package dev.asuka.wear

import android.content.Context
import androidx.concurrent.futures.CallbackToFutureAdapter
import androidx.wear.protolayout.ActionBuilders
import androidx.wear.protolayout.DeviceParametersBuilders
import androidx.wear.protolayout.DimensionBuilders
import androidx.wear.protolayout.LayoutElementBuilders
import androidx.wear.protolayout.ModifiersBuilders
import androidx.wear.protolayout.ResourceBuilders
import androidx.wear.protolayout.TimelineBuilders
import androidx.wear.protolayout.material3.MaterialScope
import androidx.wear.protolayout.material3.Typography
import androidx.wear.protolayout.material3.icon
import androidx.wear.protolayout.material3.materialScope
import androidx.wear.protolayout.material3.primaryLayout
import androidx.wear.protolayout.material3.text
import androidx.wear.protolayout.types.LayoutString
import androidx.wear.tiles.RequestBuilders
import androidx.wear.tiles.TileBuilders
import androidx.wear.tiles.TileService
import com.google.common.util.concurrent.ListenableFuture
import dev.asuka.AsukaActivity
import dev.asuka.AsukaWidgets
import org.json.JSONObject

/*
 * A rectangular widget is a tile too (docs/watch.md, "Tiles"), as it's in
 * Apple Watch's Smart Stack: the carousel beside the watch face shows the
 * kind's entries in Wear's Material 3 tile layout, its title at the top,
 * its value in the middle, its progress a ring around the edge, its caption at the
 * bottom; a tap opens the app with the entry's URL. Its entries are a
 * timeline, each from its time, as a complication's.
 */

/** A kind's tile: the CLI makes one for each rectangular kind (AsukaTile_<kind>), which the manifest declares. */
open class AsukaTileService(private val kind: String) : TileService() {
    override fun onTileRequest(requestParams: RequestBuilders.TileRequest): ListenableFuture<TileBuilders.Tile> =
        CallbackToFutureAdapter.getFuture { c ->
            c.set(wearTile(this, requestParams.deviceConfiguration, AsukaWidgets.entries(this, kind), name(), System.currentTimeMillis()))
            "asuka.tile.$kind"
        }

    override fun onTileResourcesRequest(requestParams: RequestBuilders.ResourcesRequest): ListenableFuture<ResourceBuilders.Resources> =
        CallbackToFutureAdapter.getFuture { c ->
            c.set(wearTileResources(AsukaWidgets.entries(this, kind)))
            "asuka.tile.$kind.resources"
        }

    private fun name(): String = runCatching {
        packageManager.getServiceInfo(android.content.ComponentName(this, javaClass), 0).loadLabel(packageManager).toString()
    }.getOrDefault(kind)
}

/** A symbol's resource ID in a tile's resources. */
private fun symbolID(name: String) = "symbol/$name"

/** The symbols a kind's entries show, by their resource IDs: the resources' version says which. */
fun wearTileResources(entries: List<JSONObject>): ResourceBuilders.Resources {
    val symbols = entries.map { it.optString("symbol") }.filter { it.isNotEmpty() && AsukaWidgets.symbol(it) != null }.distinct().sorted()
    val b = ResourceBuilders.Resources.Builder().setVersion(tileResourcesVersion(entries))
    for (s in symbols) {
        b.addIdToImageMapping(symbolID(s), ResourceBuilders.ImageResource.Builder()
            .setAndroidResourceByResId(ResourceBuilders.AndroidImageResourceByResId.Builder().setResourceId(AsukaWidgets.symbol(s)!!).build())
            .build())
    }
    return b.build()
}

/** The resources' version: the symbols the entries show. */
fun tileResourcesVersion(entries: List<JSONObject>): String =
    entries.map { it.optString("symbol") }.filter { it.isNotEmpty() && AsukaWidgets.symbol(it) != null }.distinct().sorted().joinToString(",").ifEmpty { "0" }

/**
 * A kind's tile from its entries: the one shown now, then each later one
 * from its time to the next one's. One counting down to its until comes
 * again each minute.
 */
fun wearTile(ctx: Context, device: DeviceParametersBuilders.DeviceParameters, entries: List<JSONObject>, name: String, now: Long): TileBuilders.Tile {
    val current = AsukaWidgets.current(entries)
    val shown = listOfNotNull(current) + entries.filter { it.optLong("atMs") > now && it !== current }
    val timeline = TimelineBuilders.Timeline.Builder()
    if (shown.isEmpty()) {
        timeline.addTimelineEntry(entry(wearTileLayout(ctx, device, null, name, now), null, null))
    }
    for ((i, e) in shown.withIndex()) {
        val start = if (i == 0) null else e.optLong("atMs")
        val end = shown.getOrNull(i + 1)?.optLong("atMs")
        timeline.addTimelineEntry(entry(wearTileLayout(ctx, device, e, name, start ?: now), start, end))
    }
    val b = TileBuilders.Tile.Builder().setResourcesVersion(tileResourcesVersion(entries)).setTileTimeline(timeline.build())
    if (shown.any { it.optLong("untilMs") > now }) b.setFreshnessIntervalMillis(60_000)
    return b.build()
}

private fun entry(root: LayoutElementBuilders.LayoutElement, start: Long?, end: Long?): TimelineBuilders.TimelineEntry {
    val b = TimelineBuilders.TimelineEntry.Builder().setLayout(LayoutElementBuilders.Layout.Builder().setRoot(root).build())
    if (start != null || end != null) {
        val v = TimelineBuilders.TimeInterval.Builder()
        start?.let { v.setStartMillis(it) }
        end?.let { v.setEndMillis(it) }
        b.setValidity(v.build())
    }
    return b.build()
}

/** What a tile shows of an entry (null: nothing set yet, the kind's name and a dash), at the time now: its progress a ring around the edge. */
fun wearTileLayout(ctx: Context, device: DeviceParametersBuilders.DeviceParameters, e: JSONObject?, name: String, now: Long): LayoutElementBuilders.LayoutElement {
    val title = e?.optString("title").orEmpty().ifEmpty { name }
    val until = e?.optLong("untilMs") ?: 0L
    val left = if (until > 0) timeLeft(until - now) else ""
    // The value, else the time left; the time left beside the caption
    // when the value's shown.
    val value = if (e == null) "—" else e.optString("value").ifEmpty { left }
    val body = e?.optString("body").orEmpty()
    val caption = listOf(if (value != left) left else "", e?.optString("caption").orEmpty()).filter { it.isNotEmpty() }.joinToString(" · ")
    val symbol = e?.optString("symbol")?.takeIf { it.isNotEmpty() && AsukaWidgets.symbol(it) != null }
    val progress = if (e != null && e.optBoolean("showProgress")) e.optDouble("progress", 0.0).toFloat().coerceIn(0f, 1f) else null
    val open = tileClick(ctx, e?.optString("url").orEmpty())
    return materialScope(ctx, device) {
        val layout = primaryLayout(
            titleSlot = { text(LayoutString(title)) },
            mainSlot = { tileMain(value, body, symbol) },
            bottomSlot = if (caption.isEmpty()) null else ({ text(LayoutString(caption), typography = Typography.BODY_SMALL) }),
            onClick = open,
        )
        if (progress == null) layout
        else {
            // The progress around the screen's edge, as Wear's goal tiles
            // show it.
            LayoutElementBuilders.Box.Builder()
                .setWidth(DimensionBuilders.expand()).setHeight(DimensionBuilders.expand())
                .addContent(layout)
                .addContent(edgeRing(360f, androidx.wear.protolayout.ColorBuilders.argb(colorScheme.surfaceContainer.staticArgb)))
                .addContent(edgeRing(360f * progress, androidx.wear.protolayout.ColorBuilders.argb(colorScheme.primary.staticArgb)))
                .build()
        }
    }
}

/** An arc degrees long around the tile's edge from its top, clockwise. */
private fun edgeRing(degrees: Float, color: androidx.wear.protolayout.ColorBuilders.ColorProp): LayoutElementBuilders.LayoutElement =
    LayoutElementBuilders.Arc.Builder()
        .setAnchorAngle(DimensionBuilders.degrees(0f))
        .setAnchorType(LayoutElementBuilders.ARC_ANCHOR_START)
        .addContent(LayoutElementBuilders.ArcLine.Builder()
            .setLength(DimensionBuilders.degrees(degrees))
            .setThickness(DimensionBuilders.dp(6f))
            .setColor(color)
            .setStrokeCap(LayoutElementBuilders.STROKE_CAP_ROUND)
            .build())
        .build()

/** The tile's middle: the symbol, the value, big, and the body under it. */
private fun MaterialScope.tileMain(value: String, body: String, symbol: String?): LayoutElementBuilders.LayoutElement {
    val col = LayoutElementBuilders.Column.Builder().setHorizontalAlignment(LayoutElementBuilders.HORIZONTAL_ALIGN_CENTER)
    if (symbol != null) col.addContent(icon(symbolID(symbol)))
    if (value.isNotEmpty()) col.addContent(text(LayoutString(value), typography = Typography.DISPLAY_MEDIUM))
    if (body.isNotEmpty()) col.addContent(text(LayoutString(body), typography = Typography.BODY_MEDIUM, maxLines = 2))
    return col.build()
}

/** A tap that opens the app, with the entry's URL (ui.OnOpenURL) if it has one. */
private fun tileClick(ctx: Context, url: String): ModifiersBuilders.Clickable {
    val activity = ActionBuilders.AndroidActivity.Builder().setPackageName(ctx.packageName).setClassName(AsukaActivity::class.java.name)
    if (url.isNotEmpty()) activity.addKeyToExtraMapping(AsukaActivity.EXTRA_URL, ActionBuilders.AndroidStringExtra.Builder().setValue(url).build())
    return ModifiersBuilders.Clickable.Builder().setId("open")
        .setOnClick(ActionBuilders.LaunchAction.Builder().setAndroidActivity(activity.build()).build())
        .build()
}

/**
 * The time left, as a tile shows it each minute, in the user's language
 * ("1 hr, 5 min", "12 min"; none once it's passed), rounded up to the
 * minute.
 */
fun timeLeft(ms: Long, locale: java.util.Locale = java.util.Locale.getDefault()): String {
    val m = (maxOf(ms, 0L) + 59_999) / 60_000
    val f = android.icu.text.MeasureFormat.getInstance(locale, android.icu.text.MeasureFormat.FormatWidth.SHORT)
    val min = android.icu.util.Measure(m % 60, android.icu.util.MeasureUnit.MINUTE)
    return if (m >= 60) f.formatMeasures(android.icu.util.Measure(m / 60, android.icu.util.MeasureUnit.HOUR), min) else f.formatMeasures(min)
}
