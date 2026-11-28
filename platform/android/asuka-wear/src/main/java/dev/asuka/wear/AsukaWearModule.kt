package dev.asuka.wear

import android.content.ComponentName
import android.content.Context
import android.content.pm.PackageManager
import android.graphics.ColorMatrix
import android.graphics.ColorMatrixColorFilter
import android.graphics.Paint
import android.view.View
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import androidx.wear.ambient.AmbientLifecycleObserver
import androidx.wear.tiles.TileService
import androidx.wear.watchface.complications.datasource.ComplicationDataSourceUpdateRequester
import dev.asuka.AsukaActivity
import dev.asuka.AsukaWearHost

/*
 * The host's Wear module (DESIGN.md, "Wear OS: the Android host on a
 * watch"): what a watch app does with Wear's libraries, which only a Wear
 * OS build carries. The host makes it by name (AsukaWear.host).
 */

/** What the host asks of Wear's libraries: ambient mode, the lists' layout, the widgets' complications and tiles. */
class AsukaWearModule : AsukaWearHost {
    override fun attach(activity: AsukaActivity) = AsukaAmbient(activity).install()

    override fun listLayout(ctx: Context): LinearLayoutManager = AsukaEdgeLayoutManager(ctx)

    override fun widgetsChanged(ctx: Context, kind: String?) {
        for (s in wearWidgetServices(ctx)) {
            if (kind != null && s.kind != kind) continue
            val name = ComponentName(ctx.packageName, s.className)
            if (s.tile) {
                val cls = runCatching { Class.forName(s.className).asSubclass(TileService::class.java) }.getOrNull() ?: continue
                TileService.getUpdater(ctx).requestUpdate(cls)
            } else {
                ComplicationDataSourceUpdateRequester.create(ctx, name).requestUpdateAll()
            }
        }
    }
}

/** A widget kind's complication data source or tile, as the app's manifest declares it (asuka.toml's widgets). */
data class AsukaWearWidgetService(val className: String, val kind: String, val tile: Boolean)

/** The app's complication data sources and tiles: its services that name a widget kind (dev.asuka.widget.kind). */
fun wearWidgetServices(ctx: Context): List<AsukaWearWidgetService> {
    val flags = PackageManager.GET_SERVICES or PackageManager.GET_META_DATA
    val pm = ctx.packageManager
    val info = runCatching {
        if (android.os.Build.VERSION.SDK_INT >= 33) pm.getPackageInfo(ctx.packageName, PackageManager.PackageInfoFlags.of(flags.toLong()))
        else @Suppress("DEPRECATION") pm.getPackageInfo(ctx.packageName, flags)
    }.getOrNull() ?: return emptyList()
    return info.services.orEmpty().mapNotNull { s ->
        val kind = s.metaData?.getString(KIND_META) ?: return@mapNotNull null
        AsukaWearWidgetService(s.name, kind, s.permission == TILE_PERMISSION)
    }
}

internal const val KIND_META = "dev.asuka.widget.kind"
private const val TILE_PERMISSION = "com.google.android.wearable.permission.BIND_TILE_PROVIDER"

/**
 * A watch list's layout: its rows scaled down and faded as they near the
 * top and the bottom of the screen, as Wear's own lists' are
 * (WearableLinearLayoutManager's scaling callback, ScalingLazyColumn's,
 * TransformingLazyColumn's): full size through the middle, shrinking to
 * EDGE_SCALE at the edge, again as it lays out and scrolls. (Wear's own
 * layout manager wants a WearableRecyclerView; a list is the host's.)
 */
class AsukaEdgeLayoutManager(ctx: Context) : LinearLayoutManager(ctx) {
    override fun onLayoutChildren(recycler: RecyclerView.Recycler?, state: RecyclerView.State?) {
        super.onLayoutChildren(recycler, state)
        scaleRows()
    }

    override fun scrollVerticallyBy(dy: Int, recycler: RecyclerView.Recycler?, state: RecyclerView.State?): Int {
        val moved = super.scrollVerticallyBy(dy, recycler, state)
        scaleRows()
        return moved
    }

    private fun scaleRows() {
        val h = height.toFloat()
        for (i in 0 until childCount) {
            val child = getChildAt(i) ?: continue
            val mid = child.top + child.height / 2f
            val t = edgeTransform(mid, h)
            child.pivotX = child.width / 2f
            // Toward the middle of the screen: the row shrinks away from the edge.
            child.pivotY = if (mid < h / 2f) child.height.toFloat() else 0f
            child.scaleX = t.scale
            child.scaleY = t.scale
            child.alpha = t.alpha
        }
    }
}

/** A row's scale and opacity. */
data class AsukaEdgeTransform(val scale: Float, val alpha: Float)

/** How much of the screen's height, at each end, a row shrinks through. */
const val EDGE_ZONE = 0.25f
/** A row's scale at the screen's edge (Wear's lists' edge scale). */
const val EDGE_SCALE = 0.7f
/** A row's opacity at the screen's edge. */
const val EDGE_ALPHA = 0.5f

/**
 * The transform of a row whose middle is at y in a list height tall:
 * none in the middle, and through the zone at each end, eased, down to
 * EDGE_SCALE and EDGE_ALPHA where the row's middle meets the edge.
 */
fun edgeTransform(y: Float, height: Float): AsukaEdgeTransform {
    if (height <= 0f) return AsukaEdgeTransform(1f, 1f)
    val zone = height * EDGE_ZONE
    val d = minOf(y, height - y)
    if (d >= zone) return AsukaEdgeTransform(1f, 1f)
    val p = (1f - maxOf(d, 0f) / zone).coerceIn(0f, 1f)
    val eased = p * p // slow at first, as a row leaves the middle
    return AsukaEdgeTransform(1f - (1f - EDGE_SCALE) * eased, 1f - (1f - EDGE_ALPHA) * eased)
}

/**
 * Ambient mode (always-on): as the wrist goes down the app stays on the
 * screen, dimmed and without color, as Wear's apps' ambient screens are,
 * and updates still show (each minute, as the system wakes the app). On a
 * screen that needs burn-in protection its content moves a few pixels each
 * minute, and comes back as the watch wakes.
 */
class AsukaAmbient(private val activity: AsukaActivity) : AmbientLifecycleObserver.AmbientLifecycleCallback {
    private var burnIn = false
    private var lowBit = false
    private var shift = 0
    var ambient = false
        private set

    fun install() {
        activity.lifecycle.addObserver(AmbientLifecycleObserver(activity, this))
    }

    private fun content(): View? = activity.window?.decorView?.findViewById(android.R.id.content)

    override fun onEnterAmbient(ambientDetails: AmbientLifecycleObserver.AmbientDetails) {
        ambient = true
        burnIn = ambientDetails.burnInProtectionRequired
        lowBit = ambientDetails.deviceHasLowBitAmbient
        val v = content() ?: return
        v.setLayerType(View.LAYER_TYPE_HARDWARE, Paint().apply {
            colorFilter = ColorMatrixColorFilter(ambientMatrix(lowBit))
            isAntiAlias = !lowBit
        })
    }

    override fun onUpdateAmbient() {
        if (!burnIn) return
        val v = content() ?: return
        shift = (shift + 1) % BURN_IN_SHIFTS.size
        val d = v.resources.displayMetrics.density
        v.translationX = BURN_IN_SHIFTS[shift].first * d
        v.translationY = BURN_IN_SHIFTS[shift].second * d
    }

    override fun onExitAmbient() {
        ambient = false
        val v = content() ?: return
        v.setLayerType(View.LAYER_TYPE_NONE, null)
        v.translationX = 0f
        v.translationY = 0f
        shift = 0
    }

    companion object {
        /** Where burn-in protection moves the content, in dp, a step a minute. */
        val BURN_IN_SHIFTS = listOf(0f to 0f, 4f to 0f, 4f to 4f, 0f to 4f, -4f to 4f, -4f to 0f, -4f to -4f, 0f to -4f, 4f to -4f)
    }
}

/**
 * The ambient screen's colors: gray, at 60% brightness (Wear's ambient
 * guidance: mostly black, nothing bright); a low-bit screen's black or
 * white, the gray cut at its middle.
 */
fun ambientMatrix(lowBit: Boolean): ColorMatrix {
    val m = ColorMatrix().apply { setSaturation(0f) }
    if (lowBit) {
        // Each channel the luminance, steepened about its middle: near
        // black or near white.
        val k = 8f
        m.postConcat(ColorMatrix(floatArrayOf(
            k, 0f, 0f, 0f, -128f * (k - 1),
            0f, k, 0f, 0f, -128f * (k - 1),
            0f, 0f, k, 0f, -128f * (k - 1),
            0f, 0f, 0f, 1f, 0f,
        )))
    } else {
        m.postConcat(ColorMatrix().apply { setScale(0.6f, 0.6f, 0.6f, 1f) })
    }
    return m
}
