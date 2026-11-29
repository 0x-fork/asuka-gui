package dev.asuka

import android.Manifest
import android.content.ContentProviderOperation
import android.content.ContentResolver
import android.content.ContentUris
import android.content.ContentValues
import android.content.Intent
import android.content.pm.PackageManager
import android.database.ContentObserver
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.provider.CalendarContract
import android.provider.CalendarContract.Attendees
import android.provider.CalendarContract.Calendars
import android.provider.CalendarContract.Events
import android.provider.CalendarContract.Instances
import android.provider.CalendarContract.Reminders
import androidx.activity.result.ActivityResultLauncher
import androidx.activity.result.contract.ActivityResultContracts
import org.json.JSONArray
import org.json.JSONObject
import java.text.SimpleDateFormat
import java.util.Locale
import java.util.TimeZone

private var calendarLaunches = 0

/**
 * platform/calendar's module, with CalendarContract: "request" (u8 access: 1
 * denied, 3 full); "calendars", "events" (JSON: from, to in ms,
 * calendars; each occurrence, from the Instances table, with its
 * series' RRULE, its reminders and attendees) and "event" (one by its
 * id, or nothing) answer JSON; "add" (an event's JSON) opens the
 * calendar app's editor and answers u8 0 once the user is back (calendar
 * apps don't say whether they saved). "create" saves an event and
 * answers its id; "update" and "delete" change a series, one
 * occurrence (an exception row: Events.CONTENT_EXCEPTION_URI's) or
 * those from one on (the series' RRULE ended before it); "createCalendar"
 * makes a local calendar as its sync adapter, "deleteCalendar" deletes
 * one; "nextChange" waits for what a ContentObserver on the provider sees.
 */
fun AsukaRuntime.calendarMethods(): Map<String, AsukaModuleMethod> {
    val read = Manifest.permission.READ_CALENDAR
    val write = Manifest.permission.WRITE_CALENDAR
    fun has(p: String) = app.checkSelfPermission(p) == PackageManager.PERMISSION_GRANTED
    val changes = AsukaProviderChanges(this, CalendarContract.CONTENT_URI, read)
    val cal = AsukaCalendarStore(this)
    /** Runs work off the main thread with the permission, answering what it gives. */
    fun off(p: String, reply: (Result<ByteArray>) -> Unit, work: () -> ByteArray) {
        if (!has(p)) reply(Result.failure(Exception("not allowed")))
        else Thread { reply(runCatching(work)) }.start()
    }
    fun json(args: ByteArray) = runCatching { JSONObject(String(args, Charsets.UTF_8)) }.getOrDefault(JSONObject())
    return mapOf(
        "request" to { _, reply ->
            val missing = arrayOf(read, write).filter { !has(it) }.toTypedArray()
            if (missing.isEmpty()) { changes.start(); reply(Result.success(byteArrayOf(3))) }
            else withPermission(missing) { _ ->
                changes.start()
                reply(Result.success(byteArrayOf(if (has(read)) 3 else 1)))
            }
        },
        "calendars" to { _, reply -> off(read, reply) { cal.calendars().toString().toByteArray() } },
        "events" to { args, reply ->
            val o = json(args)
            off(read, reply) {
                val ids = o.optJSONArray("calendars")?.let { a -> (0 until a.length()).map { a.getString(it) }.toSet() } ?: emptySet()
                cal.events(o.optLong("from"), o.optLong("to"), ids).toString().toByteArray()
            }
        },
        "event" to { args, reply ->
            val id = json(args).optString("id").toLongOrNull()
            off(read, reply) { id?.let { cal.event(it) }?.toString()?.toByteArray() ?: ByteArray(0) }
        },
        "create" to { args, reply ->
            val o = json(args)
            off(write, reply) { cal.create(o).toString().toByteArray() }
        },
        "update" to { args, reply ->
            val o = json(args)
            off(write, reply) {
                cal.update(o.optJSONObject("event") ?: JSONObject(), o.optString("span", "all"))
                ByteArray(0)
            }
        },
        "delete" to { args, reply ->
            val o = json(args)
            off(write, reply) {
                cal.delete(o.optString("id").toLongOrNull() ?: throw Exception("no such event"), o.optLong("occurrenceMs"), o.optString("span", "all"))
                ByteArray(0)
            }
        },
        "createCalendar" to { args, reply ->
            val o = json(args)
            off(write, reply) { cal.createCalendar(o.optString("title"), o.optString("color")).toString().toByteArray() }
        },
        "deleteCalendar" to { args, reply ->
            val o = json(args)
            off(write, reply) {
                cal.deleteCalendar(o.optString("id").toLongOrNull() ?: throw Exception("no such calendar"))
                ByteArray(0)
            }
        },
        "nextChange" to { _, reply -> changes.next(reply) },
        "stop" to { args, reply ->
            if (String(args, Charsets.UTF_8) == "nextChange") changes.stop()
            reply(Result.success(ByteArray(0)))
        },
        "add" to { args, reply ->
            val act = activity
            val o = runCatching { JSONObject(String(args, Charsets.UTF_8)) }.getOrNull()
            if (act == null || o == null) reply(Result.failure(Exception(if (o == null) "bad args" else "no screen")))
            else {
                val i = Intent(Intent.ACTION_INSERT, Events.CONTENT_URI)
                o.optString("title").takeIf { it.isNotEmpty() }?.let { i.putExtra(Events.TITLE, it) }
                o.optString("location").takeIf { it.isNotEmpty() }?.let { i.putExtra(Events.EVENT_LOCATION, it) }
                // Android has no URL field: with the notes.
                val notes = AsukaCalendarRules.notes(o.optString("notes"), o.optString("url"))
                if (notes.isNotEmpty()) i.putExtra(Events.DESCRIPTION, notes)
                val start = o.optLong("startMs"); val end = o.optLong("endMs")
                if (start > 0) {
                    i.putExtra(CalendarContract.EXTRA_EVENT_BEGIN_TIME, start)
                    i.putExtra(CalendarContract.EXTRA_EVENT_END_TIME, if (end > start) end else start + 3_600_000)
                }
                if (o.optBoolean("allDay")) i.putExtra(CalendarContract.EXTRA_EVENT_ALL_DAY, true)
                o.optString("rrule").takeIf { it.isNotEmpty() }?.let { i.putExtra(Events.RRULE, it) }
                o.optString("calendarId").toLongOrNull()?.let { i.putExtra(Events.CALENDAR_ID, it) }
                var l: ActivityResultLauncher<Intent>? = null
                l = act.activityResultRegistry.register("asuka-calendar-${calendarLaunches++}", ActivityResultContracts.StartActivityForResult()) { _ ->
                    l?.unregister()
                    reply(Result.success(byteArrayOf(0)))
                }
                try { l.launch(i) } catch (e: android.content.ActivityNotFoundException) { l.unregister(); reply(Result.failure(Exception("no calendar app"))) }
            }
        },
    )
}

/**
 * The provider's rows as platform/calendar's JSON, and its writes. Off
 * the main thread, with the permission checked by the caller (the
 * module's methods check it before each call).
 */
@android.annotation.SuppressLint("MissingPermission") // calendarMethods checks READ_CALENDAR or WRITE_CALENDAR before each call
class AsukaCalendarStore(private val rt: AsukaRuntime) {
    private val cr: ContentResolver get() = rt.app.contentResolver

    fun calendars(): JSONArray {
        val out = JSONArray()
        cr.query(Calendars.CONTENT_URI, arrayOf(Calendars._ID, Calendars.CALENDAR_DISPLAY_NAME, Calendars.CALENDAR_COLOR,
            Calendars.ACCOUNT_NAME, Calendars.CALENDAR_ACCESS_LEVEL), "${Calendars.VISIBLE} = 1", null, null)?.use { c ->
            while (c.moveToNext()) {
                out.put(calendarJSON(c.getLong(0), c.getString(1) ?: "", c.getInt(2), c.getString(3) ?: "", c.getInt(4) >= Calendars.CAL_ACCESS_CONTRIBUTOR))
            }
        }
        return out
    }

    private fun calendarJSON(id: Long, title: String, color: Int, source: String, writable: Boolean) =
        JSONObject().put("id", id.toString()).put("title", title).put("color", String.format("#%06x", color and 0xffffff))
            .put("source", source).put("writable", writable)

    /** The calendars' owners (an attendee with the address is the user), by id. */
    private fun owners(): Map<Long, String> {
        val out = HashMap<Long, String>()
        cr.query(Calendars.CONTENT_URI, arrayOf(Calendars._ID, Calendars.OWNER_ACCOUNT), null, null, null)?.use { c ->
            while (c.moveToNext()) out[c.getLong(0)] = c.getString(1) ?: ""
        }
        return out
    }

    fun events(from: Long, to: Long, calendars: Set<String>): JSONArray {
        val uri = Instances.CONTENT_URI.buildUpon().also { ContentUris.appendId(it, from); ContentUris.appendId(it, to) }.build()
        val rows = ArrayList<JSONObject>()
        val originals = HashSet<Long>()
        cr.query(uri, arrayOf(Instances.EVENT_ID, Instances.CALENDAR_ID, Instances.TITLE, Instances.EVENT_LOCATION, Instances.DESCRIPTION,
            Instances.BEGIN, Instances.END, Instances.ALL_DAY, Instances.RRULE, Instances.ORIGINAL_ID, Instances.ORIGINAL_INSTANCE_TIME, Instances.STATUS),
            null, null, "${Instances.BEGIN} ASC")?.use { c ->
            while (c.moveToNext()) {
                val calId = c.getLong(1).toString()
                if (calendars.isNotEmpty() && calId !in calendars) continue
                if (!c.isNull(11) && c.getInt(11) == Events.STATUS_CANCELED) continue
                val begin = c.getLong(5)
                val original = if (c.isNull(9)) null else c.getString(9)?.toLongOrNull()
                val o = JSONObject().put("id", c.getLong(0).toString()).put("calendarId", calId).put("title", c.getString(2) ?: "")
                    .put("location", c.getString(3) ?: "").put("notes", c.getString(4) ?: "").put("url", "")
                    .put("startMs", begin).put("endMs", c.getLong(6)).put("allDay", c.getInt(7) == 1)
                    .put("rrule", c.getString(8) ?: "")
                    .put("occurrenceMs", if (original != null && !c.isNull(10)) c.getLong(10) else begin)
                if (original != null) { o.put("originalId", original); originals += original }
                rows += o
            }
        }
        // An exception's rule is its series'.
        if (originals.isNotEmpty()) {
            val rules = HashMap<Long, String>()
            forEachChunk(originals.toList()) { sel, args ->
                cr.query(Events.CONTENT_URI, arrayOf(Events._ID, Events.RRULE), "${Events._ID} IN ($sel)", args, null)?.use { c ->
                    while (c.moveToNext()) rules[c.getLong(0)] = c.getString(1) ?: ""
                }
            }
            for (o in rows) {
                val orig = o.optLong("originalId", -1)
                if (orig >= 0) { o.put("rrule", rules[orig] ?: ""); o.remove("originalId") }
            }
        }
        details(rows)
        return JSONArray(rows)
    }

    /** Each event's alarms and attendees, in a query of each for them all. */
    private fun details(rows: List<JSONObject>) {
        if (rows.isEmpty()) return
        val ids = rows.map { it.getString("id").toLong() }.distinct()
        val alarms = HashMap<Long, JSONArray>()
        val people = HashMap<Long, JSONArray>()
        val owners = owners()
        val calOf = rows.associate { it.getString("id").toLong() to it.getString("calendarId").toLong() }
        forEachChunk(ids) { sel, args ->
            cr.query(Reminders.CONTENT_URI, arrayOf(Reminders.EVENT_ID, Reminders.MINUTES), "${Reminders.EVENT_ID} IN ($sel)", args,
                "${Reminders.MINUTES} ASC")?.use { c ->
                while (c.moveToNext()) {
                    val m = c.getInt(1)
                    if (m != Reminders.MINUTES_DEFAULT) alarms.getOrPut(c.getLong(0)) { JSONArray() }.put(m)
                }
            }
            cr.query(Attendees.CONTENT_URI, arrayOf(Attendees.EVENT_ID, Attendees.ATTENDEE_NAME, Attendees.ATTENDEE_EMAIL,
                Attendees.ATTENDEE_RELATIONSHIP, Attendees.ATTENDEE_TYPE, Attendees.ATTENDEE_STATUS), "${Attendees.EVENT_ID} IN ($sel)", args, null)?.use { c ->
                while (c.moveToNext()) {
                    val ev = c.getLong(0)
                    val email = c.getString(2) ?: ""
                    val owner = owners[calOf[ev]] ?: ""
                    people.getOrPut(ev) { JSONArray() }.put(JSONObject().put("name", c.getString(1) ?: "").put("email", email)
                        .put("role", AsukaCalendarRules.role(c.getInt(3), c.getInt(4))).put("response", AsukaCalendarRules.response(c.getInt(5)))
                        .put("me", email.isNotEmpty() && email.equals(owner, ignoreCase = true)))
                }
            }
        }
        for (o in rows) {
            val id = o.getString("id").toLong()
            o.put("alarms", alarms[id] ?: JSONArray()).put("attendees", people[id] ?: JSONArray())
        }
    }

    private fun forEachChunk(ids: List<Long>, f: (String, Array<String>) -> Unit) {
        // SQLite takes at most 999 arguments before 3.32.
        for (part in ids.chunked(500)) f(part.joinToString(",") { "?" }, part.map { it.toString() }.toTypedArray())
    }

    /** An Events row. */
    private class Row(val id: Long, val calendarId: Long, val start: Long, val end: Long, val allDay: Boolean,
                      val rrule: String, val original: Long?, val originalTime: Long, val json: JSONObject,
                      val syncId: String?, val accountName: String, val accountType: String, val exdate: String) {
        val repeats get() = rrule.isNotEmpty()
    }

    private fun row(id: Long): Row? {
        cr.query(ContentUris.withAppendedId(Events.CONTENT_URI, id), arrayOf(Events._ID, Events.CALENDAR_ID, Events.TITLE, Events.EVENT_LOCATION,
            Events.DESCRIPTION, Events.DTSTART, Events.DTEND, Events.DURATION, Events.ALL_DAY, Events.RRULE, Events.ORIGINAL_ID,
            Events.ORIGINAL_INSTANCE_TIME, Events.DELETED, Events._SYNC_ID, Events.ACCOUNT_NAME, Events.ACCOUNT_TYPE, Events.EXDATE), null, null, null)?.use { c ->
            if (!c.moveToFirst() || c.getInt(12) == 1) return null
            val start = c.getLong(5)
            val end = if (!c.isNull(6)) c.getLong(6) else start + AsukaCalendarRules.durationMs(c.getString(7) ?: "")
            val original = if (c.isNull(10)) null else c.getString(10)?.toLongOrNull()
            val originalTime = if (c.isNull(11)) start else c.getLong(11)
            val json = JSONObject().put("id", id.toString()).put("calendarId", c.getLong(1).toString()).put("title", c.getString(2) ?: "")
                .put("location", c.getString(3) ?: "").put("notes", c.getString(4) ?: "").put("url", "")
                .put("startMs", start).put("endMs", end).put("allDay", c.getInt(8) == 1).put("rrule", c.getString(9) ?: "")
                .put("occurrenceMs", if (original != null) originalTime else start)
            return Row(id, c.getLong(1), start, end, c.getInt(8) == 1, c.getString(9) ?: "", original, originalTime, json,
                c.getString(13), c.getString(14) ?: "", c.getString(15) ?: "", c.getString(16) ?: "")
        }
        return null
    }

    fun event(id: Long): JSONObject? {
        val r = row(id) ?: return null
        if (r.original != null) r.json.put("rrule", row(r.original)?.rrule ?: "")
        details(listOf(r.json))
        return r.json
    }

    /**
     * The calendar new events go to: the primary writable one, else the
     * first writable, else a local one of the app's own, made now (a
     * device with no account has none: iOS has its default calendar).
     */
    private fun defaultCalendar(): Long {
        cr.query(Calendars.CONTENT_URI, arrayOf(Calendars._ID), "${Calendars.VISIBLE} = 1 AND ${Calendars.CALENDAR_ACCESS_LEVEL} >= ${Calendars.CAL_ACCESS_CONTRIBUTOR}",
            null, "${Calendars.IS_PRIMARY} DESC, ${Calendars._ID} ASC")?.use { c -> if (c.moveToFirst()) return c.getLong(0) }
        return createCalendar(account(), "").getString("id").toLong()
    }

    /** e's fields as the Events row has them: start and end (a repeating one's length as DURATION), its rule. */
    private fun values(e: JSONObject, start: Long, end: Long, rrule: String?): ContentValues = ContentValues().apply {
        val allDay = e.optBoolean("allDay")
        put(Events.TITLE, e.optString("title"))
        put(Events.EVENT_LOCATION, e.optString("location"))
        put(Events.DESCRIPTION, AsukaCalendarRules.notes(e.optString("notes"), e.optString("url")))
        put(Events.ALL_DAY, if (allDay) 1 else 0)
        put(Events.EVENT_TIMEZONE, if (allDay) "UTC" else TimeZone.getDefault().id)
        put(Events.DTSTART, start)
        val end2 = if (end > start) end else start + if (allDay) 86_400_000L else 3_600_000L
        if (rrule == null) return@apply // an exception: its times only
        if (rrule.isEmpty()) {
            putNull(Events.RRULE); putNull(Events.DURATION); put(Events.DTEND, end2)
        } else {
            put(Events.RRULE, rrule); putNull(Events.DTEND); put(Events.DURATION, AsukaCalendarRules.duration(end2 - start, allDay))
        }
    }

    /** Replaces the event's reminders with e's alarms. */
    private fun alarms(ops: ArrayList<ContentProviderOperation>, id: Long?, e: JSONObject, back: Int = -1) {
        if (id != null) ops += ContentProviderOperation.newDelete(Reminders.CONTENT_URI).withSelection("${Reminders.EVENT_ID} = ?", arrayOf(id.toString())).build()
        val a = e.optJSONArray("alarms") ?: JSONArray()
        for (n in 0 until a.length()) {
            val b = ContentProviderOperation.newInsert(Reminders.CONTENT_URI).withValue(Reminders.MINUTES, a.optInt(n)).withValue(Reminders.METHOD, Reminders.METHOD_ALERT)
            if (id != null) b.withValue(Reminders.EVENT_ID, id) else b.withValueBackReference(Reminders.EVENT_ID, back)
            ops += b.build()
        }
        val has = if (a.length() > 0) 1 else 0
        if (id != null) ops += ContentProviderOperation.newUpdate(ContentUris.withAppendedId(Events.CONTENT_URI, id)).withValue(Events.HAS_ALARM, has).build()
    }

    private fun apply(ops: ArrayList<ContentProviderOperation>) = cr.applyBatch(CalendarContract.AUTHORITY, ops)

    /** Inserts e as a series of calendar cal: its id. */
    private fun insert(e: JSONObject, cal: Long): Long {
        val v = values(e, e.optLong("startMs"), e.optLong("endMs"), e.optString("rrule"))
        v.put(Events.CALENDAR_ID, cal)
        val a = e.optJSONArray("alarms") ?: JSONArray()
        if (a.length() > 0) v.put(Events.HAS_ALARM, 1)
        val ops = arrayListOf(ContentProviderOperation.newInsert(Events.CONTENT_URI).withValues(v).build())
        alarms(ops, null, e, 0)
        val res = apply(ops)
        return res[0].uri?.let { ContentUris.parseId(it) } ?: throw Exception("couldn't save the event")
    }

    fun create(e: JSONObject): Long = insert(e, e.optString("calendarId").toLongOrNull() ?: defaultCalendar())

    /**
     * A series' times as they are: what a change of its rule carries, as
     * the provider expands a series' occurrences again only when its
     * times are in the change.
     */
    private fun timed(s: Row) = ContentValues().apply {
        put(Events.DTSTART, s.start)
        put(Events.DURATION, AsukaCalendarRules.duration(s.end - s.start, s.allDay))
    }

    /** Ends a series' rule before an occurrence, and its exceptions from it on. */
    private fun truncate(ops: ArrayList<ContentProviderOperation>, s: Row, occurrence: Long) {
        ops += ContentProviderOperation.newUpdate(ContentUris.withAppendedId(Events.CONTENT_URI, s.id))
            .withValues(timed(s).apply { put(Events.RRULE, AsukaCalendarRules.until(s.rrule, occurrence - 1000, s.allDay)) }).build()
        ops += ContentProviderOperation.newDelete(Events.CONTENT_URI)
            .withSelection("${Events.ORIGINAL_ID} = ? AND ${Events.ORIGINAL_INSTANCE_TIME} >= ?", arrayOf(s.id.toString(), occurrence.toString())).build()
    }

    /**
     * Whether an occurrence of series r can be an exception row
     * (CONTENT_EXCEPTION_URI): the provider links an exception to its
     * series by the series' _SYNC_ID, and without one loses the series'
     * occurrences. A series in a local calendar gets one, as its sync
     * adapter; one of an account's that hasn't synced yet can't.
     */
    private fun linkable(r: Row): Boolean {
        if (r.syncId != null) return true
        if (r.accountType != CalendarContract.ACCOUNT_TYPE_LOCAL) return false
        cr.update(asSyncAdapter(ContentUris.withAppendedId(Events.CONTENT_URI, r.id), r.accountName, r.accountType),
            ContentValues().apply { put(Events._SYNC_ID, "asuka-" + java.util.UUID.randomUUID()) }, null, null)
        return true
    }

    /** Leaves an occurrence out of a series that can't have exceptions yet: its EXDATE. */
    private fun exclude(r: Row, occurrence: Long) {
        cr.update(ContentUris.withAppendedId(Events.CONTENT_URI, r.id),
            timed(r).apply { put(Events.EXDATE, AsukaCalendarRules.exdate(r.exdate, occurrence, r.allDay)) }, null, null)
    }

    fun update(e: JSONObject, span: String) {
        val r = row(e.optString("id").toLongOrNull() ?: -1) ?: throw Exception("no such event")
        val occurrence = e.optLong("occurrenceMs").takeIf { it != 0L } ?: e.optLong("startMs")
        val start = e.optLong("startMs"); val end = e.optLong("endMs")
        val series = r.original?.let { row(it) } ?: r
        val ops = ArrayList<ContentProviderOperation>()
        when {
            span == "this" && r.original != null -> { // an exception: itself
                ops += ContentProviderOperation.newUpdate(ContentUris.withAppendedId(Events.CONTENT_URI, r.id)).withValues(values(e, start, end, null).apply {
                    put(Events.DTEND, if (end > start) end else start + 3_600_000L)
                    putNull(Events.DURATION)
                }).build()
                alarms(ops, r.id, e)
            }
            span == "this" && r.repeats && !linkable(r) -> { // left out of the series, an event of its own
                exclude(r, occurrence)
                val v = values(e, start, end, "")
                v.put(Events.CALENDAR_ID, r.calendarId)
                if ((e.optJSONArray("alarms")?.length() ?: 0) > 0) v.put(Events.HAS_ALARM, 1)
                ops += ContentProviderOperation.newInsert(Events.CONTENT_URI).withValues(v).build()
                alarms(ops, null, e, ops.size - 1)
            }
            span == "this" && r.repeats -> { // one occurrence: an exception of its own
                val v = values(e, start, end, null)
                // The exception takes its length as DURATION (the provider keeps DTEND its own).
                v.put(Events.DURATION, AsukaCalendarRules.duration((if (end > start) end else start + 3_600_000L) - start, e.optBoolean("allDay")))
                v.put(Events.ORIGINAL_INSTANCE_TIME, occurrence)
                v.put(Events.STATUS, Events.STATUS_CONFIRMED)
                val u = cr.insert(ContentUris.withAppendedId(Events.CONTENT_EXCEPTION_URI, r.id), v) ?: throw Exception("couldn't save the occurrence")
                alarms(ops, ContentUris.parseId(u), e)
            }
            span == "future" && series.repeats && occurrence > series.start -> {
                truncate(ops, series, occurrence)
                val v = values(e, start, end, e.optString("rrule"))
                v.put(Events.CALENDAR_ID, series.calendarId)
                if ((e.optJSONArray("alarms")?.length() ?: 0) > 0) v.put(Events.HAS_ALARM, 1)
                ops += ContentProviderOperation.newInsert(Events.CONTENT_URI).withValues(v).build()
                alarms(ops, null, e, ops.size - 1)
            }
            else -> { // the series, moved as the occurrence moved
                val delta = start - occurrence
                val s0 = series.start + delta
                // Its exceptions stand for the occurrences they did: moved
                // with them, before the series is expanded again.
                if (delta != 0L) {
                    cr.query(Events.CONTENT_URI, arrayOf(Events._ID, Events.ORIGINAL_INSTANCE_TIME), "${Events.ORIGINAL_ID} = ? AND ${Events.DELETED} = 0",
                        arrayOf(series.id.toString()), null)?.use { c ->
                        while (c.moveToNext()) {
                            ops += ContentProviderOperation.newUpdate(ContentUris.withAppendedId(Events.CONTENT_URI, c.getLong(0)))
                                .withValue(Events.ORIGINAL_INSTANCE_TIME, c.getLong(1) + delta).build()
                        }
                    }
                }
                ops += ContentProviderOperation.newUpdate(ContentUris.withAppendedId(Events.CONTENT_URI, series.id))
                    .withValues(values(e, s0, s0 + (end - start), e.optString("rrule"))).build()
                alarms(ops, series.id, e)
            }
        }
        if (ops.isNotEmpty()) apply(ops)
    }

    fun delete(id: Long, occurrenceMs: Long, span: String) {
        val r = row(id) ?: throw Exception("no such event")
        val occurrence = if (occurrenceMs != 0L) occurrenceMs else r.originalTime
        val series = r.original?.let { row(it) } ?: r
        val ops = ArrayList<ContentProviderOperation>()
        when {
            span == "this" && r.original != null -> // an exception: cancelled, so its occurrence stays gone
                ops += ContentProviderOperation.newUpdate(ContentUris.withAppendedId(Events.CONTENT_URI, r.id)).withValue(Events.STATUS, Events.STATUS_CANCELED).build()
            span == "this" && r.repeats && !linkable(r) -> exclude(r, occurrence)
            span == "this" && r.repeats -> {
                val v = ContentValues().apply {
                    put(Events.ORIGINAL_INSTANCE_TIME, occurrence)
                    put(Events.STATUS, Events.STATUS_CANCELED)
                }
                cr.insert(ContentUris.withAppendedId(Events.CONTENT_EXCEPTION_URI, r.id), v) ?: throw Exception("couldn't delete the occurrence")
            }
            span == "future" && series.repeats && occurrence > series.start -> truncate(ops, series, occurrence)
            else -> {
                ops += ContentProviderOperation.newDelete(Events.CONTENT_URI).withSelection("${Events.ORIGINAL_ID} = ?", arrayOf(series.id.toString())).build()
                ops += ContentProviderOperation.newDelete(ContentUris.withAppendedId(Events.CONTENT_URI, series.id)).build()
            }
        }
        if (ops.isNotEmpty()) apply(ops)
    }

    /** The account the app's local calendars are in: its name. */
    private fun account(): String = rt.app.applicationInfo.loadLabel(rt.app.packageManager).toString().ifEmpty { rt.app.packageName }

    private fun asSyncAdapter(uri: Uri, name: String, type: String): Uri = uri.buildUpon()
        .appendQueryParameter(CalendarContract.CALLER_IS_SYNCADAPTER, "true")
        .appendQueryParameter(Calendars.ACCOUNT_NAME, name).appendQueryParameter(Calendars.ACCOUNT_TYPE, type).build()

    fun createCalendar(title: String, color: String): JSONObject {
        val name = account()
        val c = AsukaCalendarRules.color(color)
        val v = ContentValues().apply {
            put(Calendars.ACCOUNT_NAME, name)
            put(Calendars.ACCOUNT_TYPE, CalendarContract.ACCOUNT_TYPE_LOCAL)
            put(Calendars.NAME, title)
            put(Calendars.CALENDAR_DISPLAY_NAME, title)
            put(Calendars.CALENDAR_COLOR, c)
            put(Calendars.CALENDAR_ACCESS_LEVEL, Calendars.CAL_ACCESS_OWNER)
            put(Calendars.OWNER_ACCOUNT, name)
            put(Calendars.VISIBLE, 1)
            put(Calendars.SYNC_EVENTS, 1)
            put(Calendars.CALENDAR_TIME_ZONE, TimeZone.getDefault().id)
        }
        val u = cr.insert(asSyncAdapter(Calendars.CONTENT_URI, name, CalendarContract.ACCOUNT_TYPE_LOCAL), v) ?: throw Exception("couldn't make the calendar")
        return calendarJSON(ContentUris.parseId(u), title, c, name, true)
    }

    fun deleteCalendar(id: Long) {
        var name: String? = null
        var type: String? = null
        cr.query(ContentUris.withAppendedId(Calendars.CONTENT_URI, id), arrayOf(Calendars.ACCOUNT_NAME, Calendars.ACCOUNT_TYPE), null, null, null)?.use { c ->
            if (c.moveToFirst()) { name = c.getString(0) ?: ""; type = c.getString(1) ?: "" }
        }
        if (name == null) throw Exception("no such calendar")
        val uri = ContentUris.withAppendedId(Calendars.CONTENT_URI, id)
        val n = if (type == CalendarContract.ACCOUNT_TYPE_LOCAL) cr.delete(asSyncAdapter(uri, name!!, type!!), null, null) else cr.delete(uri, null, null)
        if (n == 0) throw Exception("couldn't delete the calendar")
    }
}

/** platform/calendar's rules, apart from the provider (its unit tests'). */
object AsukaCalendarRules {
    /** The description an event is saved with: its notes, and its URL after them (Android has no URL field). */
    fun notes(notes: String, url: String): String =
        if (url.isEmpty() || notes.contains(url)) notes else listOf(notes, url).filter { it.isNotEmpty() }.joinToString("\n\n")

    /** An EXDATE list with an occurrence's time added: a UTC time, or an all-day event's date. */
    fun exdate(list: String, occurrence: Long, allDay: Boolean): String {
        val f = SimpleDateFormat(if (allDay) "yyyyMMdd" else "yyyyMMdd'T'HHmmss'Z'", Locale.ROOT).apply { timeZone = TimeZone.getTimeZone("UTC") }
        val t = f.format(java.util.Date(occurrence))
        val have = list.split(",").map { it.trim() }.filter { it.isNotEmpty() }
        return (if (t in have) have else have + t).joinToString(",")
    }

    /** RFC 5545's DURATION of a length: days for an all-day event (whole ones), else seconds. */
    fun duration(ms: Long, allDay: Boolean): String =
        if (allDay) "P${maxOf(1L, (ms + 86_399_999L) / 86_400_000L)}D" else "P${maxOf(0L, ms / 1000)}S"

    /** A DURATION's length in ms ("P3600S", "PT1H30M", "P1D", "P2W", "-PT15M"); 0 for none. */
    fun durationMs(s: String): Long {
        var t = s.trim().uppercase(Locale.ROOT)
        if (t.isEmpty()) return 0
        val neg = t.startsWith("-")
        t = t.trimStart('+', '-')
        if (!t.startsWith("P")) return 0
        var total = 0L
        var n = 0L
        for (ch in t.substring(1)) {
            when {
                ch.isDigit() -> n = n * 10 + (ch - '0')
                ch == 'T' -> n = 0
                else -> {
                    total += n * when (ch) { 'W' -> 604_800_000L; 'D' -> 86_400_000L; 'H' -> 3_600_000L; 'M' -> 60_000L; 'S' -> 1000L; else -> 0L }
                    n = 0
                }
            }
        }
        return if (neg) -total else total
    }

    /** rrule with its end at until (its COUNT and UNTIL replaced): a date for an all-day event (UTC), else a UTC time. */
    fun until(rrule: String, until: Long, allDay: Boolean): String {
        val parts = rrule.removePrefix("RRULE:").split(";").filter { p ->
            val k = p.substringBefore("=").trim().uppercase(Locale.ROOT)
            p.isNotBlank() && k != "COUNT" && k != "UNTIL"
        }
        val f = SimpleDateFormat(if (allDay) "yyyyMMdd" else "yyyyMMdd'T'HHmmss'Z'", Locale.ROOT).apply { timeZone = TimeZone.getTimeZone("UTC") }
        return (parts + "UNTIL=${f.format(java.util.Date(until))}").joinToString(";")
    }

    /** An attendee's role: its relationship (the organizer chairs), else its type. */
    fun role(relationship: Int, type: Int): String = when {
        relationship == Attendees.RELATIONSHIP_ORGANIZER -> "chair"
        type == Attendees.TYPE_REQUIRED -> "required"
        type == Attendees.TYPE_OPTIONAL -> "optional"
        type == Attendees.TYPE_RESOURCE -> "nonParticipant"
        else -> ""
    }

    fun response(status: Int): String = when (status) {
        Attendees.ATTENDEE_STATUS_ACCEPTED -> "accepted"
        Attendees.ATTENDEE_STATUS_DECLINED -> "declined"
        Attendees.ATTENDEE_STATUS_INVITED -> "pending"
        Attendees.ATTENDEE_STATUS_TENTATIVE -> "tentative"
        else -> ""
    }

    /** #rrggbb as an opaque color; a calendar blue for anything else. */
    fun color(s: String): Int {
        val h = s.trim().removePrefix("#")
        val v = if (h.length == 6) h.toLongOrNull(16) else null
        return (0xff000000L or (v ?: 0x1e88e5L)).toInt()
    }
}

/**
 * A provider's changes, for "nextChange": a ContentObserver on uri,
 * registered once someone waits and the app may read it (else at the
 * next call, or once request granted it). What comes while nobody waits
 * is kept, as one change; one save's several notifications are one
 * change. Main thread.
 */
class AsukaProviderChanges(private val rt: AsukaRuntime, private val uri: Uri, private val permission: String) {
    private val main = Handler(Looper.getMainLooper())
    private var observer: ContentObserver? = null
    private var waiting: ((Result<ByteArray>) -> Unit)? = null
    private var wanted = false
    private var changed = false
    private var delivering = false

    fun next(reply: (Result<ByteArray>) -> Unit) {
        wanted = true
        start()
        waiting?.invoke(Result.failure(Exception("stopped")))
        waiting = reply
        if (changed) deliverSoon()
    }

    /** Registers, once a change is wanted and the permission granted. */
    fun start() {
        if (!wanted || observer != null) return
        if (rt.app.checkSelfPermission(permission) != PackageManager.PERMISSION_GRANTED) return
        val o = object : ContentObserver(main) {
            override fun onChange(selfChange: Boolean) {
                changed = true
                if (waiting != null) deliverSoon()
            }
        }
        rt.app.contentResolver.registerContentObserver(uri, true, o)
        observer = o
    }

    fun stop() {
        waiting?.invoke(Result.failure(Exception("stopped")))
        waiting = null
        wanted = false
        observer?.let { rt.app.contentResolver.unregisterContentObserver(it) }
        observer = null
        changed = false
    }

    private fun deliverSoon() {
        if (delivering) return
        delivering = true
        main.postDelayed({
            delivering = false
            val w = waiting ?: return@postDelayed
            if (!changed) return@postDelayed
            waiting = null
            changed = false
            w(Result.success(ByteArray(0)))
        }, 150)
    }
}
