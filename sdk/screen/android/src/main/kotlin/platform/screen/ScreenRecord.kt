// platform/screen's recordings on Android: MediaProjection's screen
// capture, which asks the user first (the system's dialog: the whole
// screen, or from Android 14 one app), mirrored into MediaRecorder's
// surface (H.264 in an MPEG-4 file, at the display's size, its longer
// side 1920 pixels at most), with a foreground service of the
// mediaProjection type while it records (its notification says so, with
// Stop). stopRecording, maxDuration, the system stopping the projection
// (the status bar's chip, the lock screen) and the task's cancel end it;
// a cancelled one deletes its file. A phone has no windows but the app's:
// windows() is none, and a window's picture is the app's own.
package platform.screen

import android.Manifest
import android.app.Activity
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.hardware.display.DisplayManager
import android.hardware.display.VirtualDisplay
import android.media.MediaRecorder
import android.media.projection.MediaProjection
import android.media.projection.MediaProjectionManager
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.util.DisplayMetrics
import android.view.WindowManager
import androidx.activity.result.contract.ActivityResultContracts
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import dev.asuka.AsukaModules
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import java.io.File
import java.util.UUID
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.time.Duration

private const val CHANNEL = "asuka.screen.recording"
private const val NOTIFICATION = 0x6e76_0002
private const val STOP = "asuka.screen.stop"

/** The recording under way, one at a time. */
internal object ScreenRecorder {
    private val busy = AtomicBoolean(false)
    @Volatile private var stop: CompletableDeferred<kotlin.Unit>? = null
    @Volatile private var service: CompletableDeferred<kotlin.Unit>? = null

    fun stop() {
        stop?.complete(kotlin.Unit)
    }

    /** The service is in the foreground: the projection may start. */
    fun serviceStarted() {
        service?.complete(kotlin.Unit)
    }

    suspend fun record(app: Context, window: Boolean, id: String, maxDuration: Duration): String {
        // The app's own screen: no window of another's, no other display.
        if (window && id != "") throw CaptureException(CaptureError.NOT_AVAILABLE)
        if (!window && id != "" && id != android.view.Display.DEFAULT_DISPLAY.toString()) throw CaptureException(CaptureError.NOT_AVAILABLE)
        if (!busy.compareAndSet(false, true)) throw CaptureException(CaptureError.BUSY)
        val stopped = CompletableDeferred<kotlin.Unit>()
        stop = stopped
        try {
            return run(app, stopped, maxDuration)
        } finally {
            stop = null
            busy.set(false)
        }
    }

    private suspend fun run(app: Context, stopped: CompletableDeferred<kotlin.Unit>, maxDuration: Duration): String {
        val mpm = app.getSystemService(MediaProjectionManager::class.java) ?: throw CaptureException(CaptureError.NOT_AVAILABLE)
        val answer = AsukaModules.launch(ActivityResultContracts.StartActivityForResult(), mpm.createScreenCaptureIntent())
        val data = answer.data
        if (answer.resultCode != Activity.RESULT_OK || data == null) throw CaptureException(CaptureError.NOT_ALLOWED)
        // Android 14: the foreground service first, then the projection.
        val started = CompletableDeferred<kotlin.Unit>()
        service = started
        startService(app)
        val file = File(app.cacheDir, "recording-${UUID.randomUUID()}.mp4")
        var projection: MediaProjection? = null
        var display: VirtualDisplay? = null
        var recorder: MediaRecorder? = null
        var recording = false
        try {
            started.await()
            withContext(Dispatchers.Main) {
                val p = mpm.getMediaProjection(answer.resultCode, data) ?: throw CaptureException(CaptureError.NOT_AVAILABLE)
                projection = p
                p.registerCallback(object : MediaProjection.Callback() {
                    override fun onStop() {
                        stopped.complete(kotlin.Unit)
                    }
                }, Handler(Looper.getMainLooper()))
                val (w, h, dpi) = size(app)
                val r = if (Build.VERSION.SDK_INT >= 31) MediaRecorder(app) else @Suppress("DEPRECATION") MediaRecorder()
                recorder = r
                r.setVideoSource(MediaRecorder.VideoSource.SURFACE)
                r.setOutputFormat(MediaRecorder.OutputFormat.MPEG_4)
                r.setVideoEncoder(MediaRecorder.VideoEncoder.H264)
                r.setVideoSize(w, h)
                r.setVideoFrameRate(30)
                r.setVideoEncodingBitRate((w.toLong() * h * 30 / 7).coerceIn(1_000_000L, 20_000_000L).toInt())
                r.setOutputFile(file.absolutePath)
                r.prepare()
                display = p.createVirtualDisplay("asuka-screen", w, h, dpi, DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR, r.surface, null, null)
                r.start()
                recording = true
            }
            if (maxDuration.isPositive()) withTimeoutOrNull(maxDuration) { stopped.await() } else stopped.await()
        } catch (e: Throwable) {
            withContext(NonCancellable + Dispatchers.Main) { end(app, recorder, display, projection, recording) }
            file.delete()
            throw e
        }
        val kept = withContext(NonCancellable + Dispatchers.Main) { end(app, recorder, display, projection, recording) }
        if (!kept) {
            file.delete()
            throw CaptureException(CaptureError.NOT_AVAILABLE) // nothing was recorded
        }
        return file.absolutePath
    }

    /** Stops what was started: whether the movie was written. */
    private fun end(app: Context, r: MediaRecorder?, d: VirtualDisplay?, p: MediaProjection?, recording: Boolean): Boolean {
        val kept = recording && r != null && runCatching { r.stop() }.isSuccess // fails if nothing was recorded
        r?.release()
        d?.release()
        p?.stop()
        app.stopService(Intent(app, ScreenRecordService::class.java))
        service = null
        return kept
    }

    /** The default display's size in pixels (even, its longer side 1920 at most) and its density. */
    private fun size(app: Context): Triple<Int, Int, Int> {
        val wm = app.getSystemService(WindowManager::class.java)
        val dpi = app.resources.displayMetrics.densityDpi
        var (w, h) = if (Build.VERSION.SDK_INT >= 30) {
            val b = wm.maximumWindowMetrics.bounds
            b.width() to b.height()
        } else {
            val m = DisplayMetrics()
            @Suppress("DEPRECATION")
            wm.defaultDisplay.getRealMetrics(m)
            m.widthPixels to m.heightPixels
        }
        val k = minOf(1.0, 1920.0 / maxOf(w, h))
        w = (w * k).toInt() and 1.inv()
        h = (h * k).toInt() and 1.inv()
        return Triple(maxOf(w, 2), maxOf(h, 2), dpi)
    }

    private fun startService(app: Context) {
        val nm = app.getSystemService(NotificationManager::class.java)
        if (Build.VERSION.SDK_INT >= 26 && nm.getNotificationChannel(CHANNEL) == null) {
            nm.createNotificationChannel(NotificationChannel(CHANNEL, "Screen recording", NotificationManager.IMPORTANCE_LOW))
        }
        // Its notification, from Android 13 the user's to allow.
        if (Build.VERSION.SDK_INT >= 33) AsukaModules.requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS)) {}
        ContextCompat.startForegroundService(app, Intent(app, ScreenRecordService::class.java))
    }
}

/** The foreground service a screen recording runs in (Android 14's mediaProjection type). */
class ScreenRecordService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == STOP) {
            ScreenRecorder.stop()
            return START_NOT_STICKY
        }
        val open = packageManager.getLaunchIntentForPackage(packageName)
        val stop = PendingIntent.getService(this, 0, Intent(this, ScreenRecordService::class.java).setAction(STOP),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val b = NotificationCompat.Builder(this, CHANNEL)
            .setSmallIcon(applicationInfo.icon)
            .setContentTitle("Recording the screen")
            .setOngoing(true)
            .setSilent(true)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .setUsesChronometer(true)
            .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)
            .setCategory(NotificationCompat.CATEGORY_SERVICE)
            .addAction(0, "Stop", stop)
        if (open != null) {
            b.setContentIntent(PendingIntent.getActivity(this, 0, open, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
        }
        val type = if (Build.VERSION.SDK_INT >= 29) ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PROJECTION else 0
        ServiceCompat.startForeground(this, NOTIFICATION, b.build(), type)
        ScreenRecorder.serviceStarted()
        return START_NOT_STICKY
    }
}
