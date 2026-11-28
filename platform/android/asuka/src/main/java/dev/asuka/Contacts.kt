package dev.asuka

import android.Manifest
import android.app.Activity
import android.content.ContentProviderOperation
import android.content.ContentResolver
import android.content.ContentUris
import android.content.ContentValues
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.ContactsContract
import android.provider.ContactsContract.CommonDataKinds
import android.provider.ContactsContract.Data
import android.provider.ContactsContract.RawContacts
import androidx.activity.result.ActivityResultLauncher
import androidx.activity.result.contract.ActivityResultContracts
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.util.Locale

private var contactLaunches = 0

/**
 * platform/contacts' module, with ContactsContract: "request" (u8 access: 1
 * denied, 3 full), "list" (JSON: name, limit), "contact" (one by its id,
 * or nothing) and "pick" answer contacts as JSON, a contact's id its lookup
 * key (it finds the contact again after Android joins it with another);
 * "add" (a contact's JSON) opens the contacts app's new contact screen
 * and answers u8 saved. "create" saves a contact in the device's account and answers
 * its id, "update" replaces its details (in its first writable raw
 * contact, the others' taken away), "delete" deletes it; "image" copies
 * its photo to the caches, "setImage" sets it (a Photo row, which the
 * provider makes its display photo and thumbnail of);
 * "nextChange" waits for what a ContentObserver sees. Pick needs no
 * permission: the picker grants the one contact; without READ_CONTACTS
 * only its name is read.
 */
fun AsukaRuntime.contactsMethods(): Map<String, AsukaModuleMethod> {
    val read = Manifest.permission.READ_CONTACTS
    val write = Manifest.permission.WRITE_CONTACTS
    fun has(p: String) = app.checkSelfPermission(p) == PackageManager.PERMISSION_GRANTED
    fun allowed() = has(read)
    val changes = AsukaProviderChanges(this, ContactsContract.Contacts.CONTENT_URI, read)
    val book = AsukaContactStore(this)
    fun off(p: String, reply: (Result<ByteArray>) -> Unit, work: () -> ByteArray) {
        if (!has(p)) reply(Result.failure(Exception("not allowed")))
        else Thread { reply(runCatching(work)) }.start()
    }
    fun json(args: ByteArray) = runCatching { JSONObject(String(args, Charsets.UTF_8)) }.getOrDefault(JSONObject())
    fun id(o: JSONObject) = o.optString("id")
    return mapOf(
        "request" to { _, reply ->
            val missing = arrayOf(read, write).filter { !has(it) }.toTypedArray()
            if (missing.isEmpty()) { changes.start(); reply(Result.success(byteArrayOf(3))) }
            else withPermission(missing) { _ ->
                changes.start()
                reply(Result.success(byteArrayOf(if (has(read)) 3 else 1)))
            }
        },
        "list" to { args, reply ->
            val o = json(args)
            off(read, reply) { book.read(o.optString("name"), o.optInt("limit"), null).toString().toByteArray() }
        },
        "contact" to { args, reply ->
            val o = json(args)
            off(read, reply) { book.find(id(o))?.let { book.read("", 0, it).optJSONObject(0) }?.toString()?.toByteArray() ?: ByteArray(0) }
        },
        "create" to { args, reply ->
            val o = json(args)
            off(write, reply) { book.create(o).toByteArray() }
        },
        "update" to { args, reply ->
            val o = json(args)
            off(write, reply) { book.update(book.resolve(id(o)), o); ByteArray(0) }
        },
        "delete" to { args, reply ->
            val o = json(args)
            off(write, reply) { book.delete(book.resolve(id(o))); ByteArray(0) }
        },
        "image" to { args, reply ->
            val o = json(args)
            off(read, reply) { book.image(book.resolve(id(o)), o.optBoolean("thumbnail", true)).toByteArray() }
        },
        "setImage" to { args, reply ->
            val o = json(args)
            off(write, reply) { book.setImage(book.resolve(id(o)), o.optString("path")); ByteArray(0) }
        },
        "nextChange" to { _, reply -> changes.next(reply) },
        "stop" to { args, reply ->
            if (String(args, Charsets.UTF_8) == "nextChange") changes.stop()
            reply(Result.success(ByteArray(0)))
        },
        "pick" to { _, reply ->
            val act = activity
            if (act == null) reply(Result.failure(Exception("no screen")))
            else {
                var l: ActivityResultLauncher<Void?>? = null
                l = act.activityResultRegistry.register("asuka-contact-${contactLaunches++}", ActivityResultContracts.PickContact()) { uri ->
                    l?.unregister()
                    if (uri == null) reply(Result.success(ByteArray(0)))
                    else Thread { reply(runCatching { book.picked(uri, allowed()).toString().toByteArray() }) }.start()
                }
                l.launch(null)
            }
        },
        "add" to { args, reply ->
            val act = activity
            val o = runCatching { JSONObject(String(args, Charsets.UTF_8)) }.getOrNull()
            if (act == null || o == null) reply(Result.failure(Exception(if (o == null) "bad args" else "no screen")))
            else {
                val i = Intent(ContactsContract.Intents.Insert.ACTION).setType(RawContacts.CONTENT_TYPE)
                val name = listOf(o.optString("givenName"), o.optString("middleName"), o.optString("familyName")).filter { it.isNotEmpty() }.joinToString(" ").ifEmpty { o.optString("name") }
                if (name.isNotEmpty()) i.putExtra(ContactsContract.Intents.Insert.NAME, name)
                o.optString("organization").takeIf { it.isNotEmpty() }?.let { i.putExtra(ContactsContract.Intents.Insert.COMPANY, it) }
                o.optString("jobTitle").takeIf { it.isNotEmpty() }?.let { i.putExtra(ContactsContract.Intents.Insert.JOB_TITLE, it) }
                o.optString("note").takeIf { it.isNotEmpty() }?.let { i.putExtra(ContactsContract.Intents.Insert.NOTES, it) }
                // Every phone, email and address (the extras take three of
                // each), the nickname and the birthday: as data rows.
                val data = ArrayList(AsukaContactRows.rows(o, names = false))
                if (data.isNotEmpty()) i.putParcelableArrayListExtra(ContactsContract.Intents.Insert.DATA, data)
                i.putExtra("finishActivityOnSaveCompleted", true) // back to the app once saved
                var l: ActivityResultLauncher<Intent>? = null
                l = act.activityResultRegistry.register("asuka-contact-${contactLaunches++}", ActivityResultContracts.StartActivityForResult()) { r ->
                    l?.unregister()
                    reply(Result.success(byteArrayOf(if (r.resultCode == Activity.RESULT_OK) 1 else 0)))
                }
                try { l.launch(i) } catch (e: android.content.ActivityNotFoundException) { l.unregister(); reply(Result.failure(Exception("no contacts app"))) }
            }
        },
    )
}

/** A contact's details as data rows: what create and update write, and add's form shows. */
object AsukaContactRows {
    /** The kinds of data rows platform/contacts writes (and update replaces); a birthday is an Event row of its type. */
    val kinds = listOf(CommonDataKinds.StructuredName.CONTENT_ITEM_TYPE, CommonDataKinds.Nickname.CONTENT_ITEM_TYPE,
        CommonDataKinds.Organization.CONTENT_ITEM_TYPE, CommonDataKinds.Phone.CONTENT_ITEM_TYPE, CommonDataKinds.Email.CONTENT_ITEM_TYPE,
        CommonDataKinds.StructuredPostal.CONTENT_ITEM_TYPE, CommonDataKinds.Note.CONTENT_ITEM_TYPE)

    /** A phone's TYPE for a label platform/contacts has ("mobile", "work fax"); TYPE_CUSTOM for another. */
    fun phoneType(label: String): Int = when (label.trim().lowercase(Locale.ROOT)) {
        "", "mobile", "cell" -> CommonDataKinds.Phone.TYPE_MOBILE
        "home" -> CommonDataKinds.Phone.TYPE_HOME
        "work" -> CommonDataKinds.Phone.TYPE_WORK
        "main" -> CommonDataKinds.Phone.TYPE_MAIN
        "home fax" -> CommonDataKinds.Phone.TYPE_FAX_HOME
        "work fax" -> CommonDataKinds.Phone.TYPE_FAX_WORK
        "pager" -> CommonDataKinds.Phone.TYPE_PAGER
        "other" -> CommonDataKinds.Phone.TYPE_OTHER
        else -> CommonDataKinds.Phone.TYPE_CUSTOM
    }

    fun emailType(label: String): Int = when (label.trim().lowercase(Locale.ROOT)) {
        "", "home" -> CommonDataKinds.Email.TYPE_HOME
        "work" -> CommonDataKinds.Email.TYPE_WORK
        "mobile" -> CommonDataKinds.Email.TYPE_MOBILE
        "other" -> CommonDataKinds.Email.TYPE_OTHER
        else -> CommonDataKinds.Email.TYPE_CUSTOM
    }

    fun postalType(label: String): Int = when (label.trim().lowercase(Locale.ROOT)) {
        "", "home" -> CommonDataKinds.StructuredPostal.TYPE_HOME
        "work" -> CommonDataKinds.StructuredPostal.TYPE_WORK
        "other" -> CommonDataKinds.StructuredPostal.TYPE_OTHER
        else -> CommonDataKinds.StructuredPostal.TYPE_CUSTOM
    }

    private fun typed(v: ContentValues, typeCol: String, labelCol: String, type: Int, custom: Int, label: String) {
        v.put(typeCol, type)
        if (type == custom) v.put(labelCol, label)
    }

    /** c's rows (names: its StructuredName and Organization too; add's form takes those as extras). */
    fun rows(c: JSONObject, names: Boolean = true): List<ContentValues> {
        val out = ArrayList<ContentValues>()
        fun row(mime: String, f: ContentValues.() -> Unit) { out += ContentValues().apply { put(Data.MIMETYPE, mime); f() } }
        fun s(k: String) = c.optString(k)
        if (names && listOf("givenName", "middleName", "familyName", "name").any { s(it).isNotEmpty() }) {
            row(CommonDataKinds.StructuredName.CONTENT_ITEM_TYPE) {
                if (s("givenName").isEmpty() && s("familyName").isEmpty() && s("middleName").isEmpty()) put(CommonDataKinds.StructuredName.DISPLAY_NAME, s("name"))
                else {
                    put(CommonDataKinds.StructuredName.GIVEN_NAME, s("givenName"))
                    put(CommonDataKinds.StructuredName.MIDDLE_NAME, s("middleName"))
                    put(CommonDataKinds.StructuredName.FAMILY_NAME, s("familyName"))
                }
            }
        }
        if (names && (s("organization").isNotEmpty() || s("jobTitle").isNotEmpty())) {
            row(CommonDataKinds.Organization.CONTENT_ITEM_TYPE) {
                put(CommonDataKinds.Organization.COMPANY, s("organization"))
                put(CommonDataKinds.Organization.TITLE, s("jobTitle"))
                put(CommonDataKinds.Organization.TYPE, CommonDataKinds.Organization.TYPE_WORK)
            }
        }
        if (s("nickname").isNotEmpty()) row(CommonDataKinds.Nickname.CONTENT_ITEM_TYPE) { put(CommonDataKinds.Nickname.NAME, s("nickname")) }
        fun each(key: String, f: (JSONObject) -> Unit) {
            val a = c.optJSONArray(key) ?: return
            for (n in 0 until a.length()) a.optJSONObject(n)?.let(f)
        }
        each("phones") { p ->
            row(CommonDataKinds.Phone.CONTENT_ITEM_TYPE) {
                put(CommonDataKinds.Phone.NUMBER, p.optString("value"))
                typed(this, CommonDataKinds.Phone.TYPE, CommonDataKinds.Phone.LABEL, phoneType(p.optString("label")), CommonDataKinds.Phone.TYPE_CUSTOM, p.optString("label"))
            }
        }
        each("emails") { e ->
            row(CommonDataKinds.Email.CONTENT_ITEM_TYPE) {
                put(CommonDataKinds.Email.ADDRESS, e.optString("value"))
                typed(this, CommonDataKinds.Email.TYPE, CommonDataKinds.Email.LABEL, emailType(e.optString("label")), CommonDataKinds.Email.TYPE_CUSTOM, e.optString("label"))
            }
        }
        each("addresses") { a ->
            row(CommonDataKinds.StructuredPostal.CONTENT_ITEM_TYPE) {
                put(CommonDataKinds.StructuredPostal.STREET, a.optString("street"))
                put(CommonDataKinds.StructuredPostal.CITY, a.optString("city"))
                put(CommonDataKinds.StructuredPostal.REGION, a.optString("region"))
                put(CommonDataKinds.StructuredPostal.POSTCODE, a.optString("postalCode"))
                put(CommonDataKinds.StructuredPostal.COUNTRY, a.optString("country"))
                typed(this, CommonDataKinds.StructuredPostal.TYPE, CommonDataKinds.StructuredPostal.LABEL, postalType(a.optString("label")), CommonDataKinds.StructuredPostal.TYPE_CUSTOM, a.optString("label"))
            }
        }
        if (s("birthday").isNotEmpty()) {
            row(CommonDataKinds.Event.CONTENT_ITEM_TYPE) {
                put(CommonDataKinds.Event.TYPE, CommonDataKinds.Event.TYPE_BIRTHDAY)
                put(CommonDataKinds.Event.START_DATE, s("birthday")) // YYYY-MM-DD or --MM-DD, as Android keeps it
            }
        }
        if (names && s("note").isNotEmpty()) row(CommonDataKinds.Note.CONTENT_ITEM_TYPE) { put(CommonDataKinds.Note.NOTE, s("note")) }
        return out
    }
}

/** The address book's rows as platform/contacts' JSON, and its writes. Off the main thread, the permission checked by the caller. */
@android.annotation.SuppressLint("MissingPermission") // contactsMethods checks READ_CONTACTS or WRITE_CONTACTS before each call
class AsukaContactStore(private val rt: AsukaRuntime) {
    private val cr: ContentResolver get() = rt.app.contentResolver

    private fun empty(id: String, name: String) = JSONObject().put("id", id).put("name", name).put("givenName", "").put("middleName", "")
        .put("familyName", "").put("nickname", "").put("organization", "").put("jobTitle", "").put("phones", JSONArray())
        .put("emails", JSONArray()).put("addresses", JSONArray()).put("birthday", "").put("note", "").put("hasImage", false)

    /**
     * A contact's id as platform/contacts has it: its lookup key, which
     * finds it again after Android joins it with another or takes it
     * apart (its _ID changes then); its _ID if it has none.
     */
    private fun key(lookup: String?, id: Long) = if (lookup.isNullOrEmpty()) id.toString() else lookup

    /** The _ID of the contact of an id (its lookup key, or an _ID), or null. */
    fun find(id: String): Long? {
        if (id.isEmpty()) return null
        id.toLongOrNull()?.let { if (exists(it)) return it }
        return runCatching {
            ContactsContract.Contacts.lookupContact(cr, Uri.withAppendedPath(ContactsContract.Contacts.CONTENT_LOOKUP_URI, Uri.encode(id)))
        }.getOrNull()?.let { ContentUris.parseId(it) }
    }

    fun resolve(id: String): Long = find(id) ?: throw Exception("no such contact")

    /** The contacts (all, or those whose name has name; or the one id), with their details, as JSON. */
    fun read(name: String, limit: Int, id: Long?): JSONArray {
        val base = if (name.isNotEmpty()) Uri.withAppendedPath(ContactsContract.Contacts.CONTENT_FILTER_URI, Uri.encode(name)) else ContactsContract.Contacts.CONTENT_URI
        val contacts = LinkedHashMap<Long, JSONObject>()
        cr.query(base, arrayOf(ContactsContract.Contacts._ID, ContactsContract.Contacts.DISPLAY_NAME_PRIMARY, ContactsContract.Contacts.PHOTO_ID,
            ContactsContract.Contacts.PHOTO_THUMBNAIL_URI, ContactsContract.Contacts.LOOKUP_KEY),
            id?.let { "${ContactsContract.Contacts._ID} = ?" }, id?.let { arrayOf(it.toString()) }, ContactsContract.Contacts.SORT_KEY_PRIMARY)?.use { c ->
            while (c.moveToNext() && (limit <= 0 || contacts.size < limit)) {
                contacts[c.getLong(0)] = empty(key(c.getString(4), c.getLong(0)), c.getString(1) ?: "").put("hasImage", !c.isNull(2) || !c.isNull(3))
            }
        }
        if (contacts.isEmpty()) return JSONArray()
        // Their details, in one query (in chunks, for SQLite's limit on parameters).
        val res = rt.app.resources
        for (chunk in contacts.keys.chunked(500)) {
            val sel = "${Data.CONTACT_ID} IN (${chunk.joinToString(",") { "?" }})"
            cr.query(Data.CONTENT_URI, arrayOf(Data.CONTACT_ID, Data.MIMETYPE, Data.DATA1, Data.DATA2, Data.DATA3, Data.DATA4, Data.DATA5,
                Data.DATA7, Data.DATA8, Data.DATA9, Data.DATA10), sel, chunk.map { it.toString() }.toTypedArray(), null)?.use { c ->
                fun str(i: Int) = c.getString(i) ?: ""
                while (c.moveToNext()) {
                    val o = contacts[c.getLong(0)] ?: continue
                    val d2 = c.getString(3); val d3 = c.getString(4)
                    when (c.getString(1)) {
                        CommonDataKinds.StructuredName.CONTENT_ITEM_TYPE -> o.put("givenName", d2 ?: "").put("familyName", d3 ?: "").put("middleName", str(6))
                        CommonDataKinds.Nickname.CONTENT_ITEM_TYPE -> o.put("nickname", str(2))
                        CommonDataKinds.Organization.CONTENT_ITEM_TYPE -> o.put("organization", str(2)).put("jobTitle", str(5))
                        CommonDataKinds.Phone.CONTENT_ITEM_TYPE -> o.getJSONArray("phones").put(JSONObject().put("value", str(2))
                            .put("label", CommonDataKinds.Phone.getTypeLabel(res, d2?.toIntOrNull() ?: 0, d3).toString()))
                        CommonDataKinds.Email.CONTENT_ITEM_TYPE -> o.getJSONArray("emails").put(JSONObject().put("value", str(2))
                            .put("label", CommonDataKinds.Email.getTypeLabel(res, d2?.toIntOrNull() ?: 0, d3).toString()))
                        CommonDataKinds.StructuredPostal.CONTENT_ITEM_TYPE -> o.getJSONArray("addresses").put(JSONObject()
                            .put("label", CommonDataKinds.StructuredPostal.getTypeLabel(res, d2?.toIntOrNull() ?: 0, d3).toString())
                            .put("street", str(5)).put("city", str(7)).put("region", str(8)).put("postalCode", str(9)).put("country", str(10)))
                        CommonDataKinds.Event.CONTENT_ITEM_TYPE -> if (d2?.toIntOrNull() == CommonDataKinds.Event.TYPE_BIRTHDAY) o.put("birthday", str(2))
                        CommonDataKinds.Note.CONTENT_ITEM_TYPE -> o.put("note", str(2))
                    }
                }
            }
        }
        return JSONArray(contacts.values)
    }

    /** A picked contact: all of it with the permission; else its name, which the picker's grant reads. */
    fun picked(uri: Uri, allowed: Boolean): JSONObject {
        var id = -1L
        var name = ""
        var lookup: String? = null
        cr.query(uri, arrayOf(ContactsContract.Contacts._ID, ContactsContract.Contacts.DISPLAY_NAME_PRIMARY, ContactsContract.Contacts.LOOKUP_KEY), null, null, null)?.use { c ->
            if (c.moveToFirst()) { id = c.getLong(0); name = c.getString(1) ?: ""; lookup = c.getString(2) }
        }
        if (allowed && id >= 0) read("", 0, id).optJSONObject(0)?.let { return it }
        return empty(if (id >= 0) key(lookup, id) else "", name)
    }

    /** The aggregate's raw contacts, the one to write first (one of an account that syncs changes up, or the device's). */
    private fun raws(id: Long): List<Long> {
        val all = ArrayList<Pair<Long, String?>>()
        cr.query(RawContacts.CONTENT_URI, arrayOf(RawContacts._ID, RawContacts.ACCOUNT_TYPE), "${RawContacts.CONTACT_ID} = ? AND ${RawContacts.DELETED} = 0",
            arrayOf(id.toString()), "${RawContacts._ID} ASC")?.use { c ->
            while (c.moveToNext()) all += c.getLong(0) to c.getString(1)
        }
        if (all.isEmpty()) throw Exception("no such contact")
        val uploading = ContentResolver.getSyncAdapterTypes().filter { it.authority == ContactsContract.AUTHORITY && it.supportsUploading() }.map { it.accountType }.toSet()
        val first = all.firstOrNull { it.second == null || it.second in uploading } ?: all[0]
        return listOf(first.first) + all.filter { it !== first }.map { it.first }
    }

    fun create(c: JSONObject): String {
        val ops = arrayListOf(ContentProviderOperation.newInsert(RawContacts.CONTENT_URI)
            .withValue(RawContacts.ACCOUNT_TYPE, null).withValue(RawContacts.ACCOUNT_NAME, null).build())
        for (v in AsukaContactRows.rows(c)) ops += ContentProviderOperation.newInsert(Data.CONTENT_URI).withValueBackReference(Data.RAW_CONTACT_ID, 0).withValues(v).build()
        val res = cr.applyBatch(ContactsContract.AUTHORITY, ops)
        val raw = res[0].uri?.let { ContentUris.parseId(it) } ?: throw Exception("couldn't save the contact")
        var contact = -1L
        cr.query(ContentUris.withAppendedId(RawContacts.CONTENT_URI, raw), arrayOf(RawContacts.CONTACT_ID), null, null, null)?.use { q ->
            if (q.moveToFirst() && !q.isNull(0)) contact = q.getLong(0)
        }
        cr.query(ContentUris.withAppendedId(ContactsContract.Contacts.CONTENT_URI, contact), arrayOf(ContactsContract.Contacts.LOOKUP_KEY), null, null, null)?.use { q ->
            if (q.moveToFirst()) return key(q.getString(0), contact)
        }
        throw Exception("couldn't save the contact")
    }

    fun update(id: Long, c: JSONObject) {
        val rs = raws(id)
        val kinds = AsukaContactRows.kinds
        val sel = "${Data.RAW_CONTACT_ID} = ? AND (${Data.MIMETYPE} IN (${kinds.joinToString(",") { "?" }}) OR (${Data.MIMETYPE} = ? AND ${CommonDataKinds.Event.TYPE} = ?))"
        val ops = ArrayList<ContentProviderOperation>()
        for (r in rs) {
            ops += ContentProviderOperation.newDelete(Data.CONTENT_URI).withSelection(sel,
                (listOf(r.toString()) + kinds + listOf(CommonDataKinds.Event.CONTENT_ITEM_TYPE, CommonDataKinds.Event.TYPE_BIRTHDAY.toString())).toTypedArray()).build()
        }
        for (v in AsukaContactRows.rows(c)) ops += ContentProviderOperation.newInsert(Data.CONTENT_URI).withValue(Data.RAW_CONTACT_ID, rs[0]).withValues(v).build()
        // Aggregation suspended while its rows change, so the contact
        // stays the one of this id (the aggregator would take its raw
        // contacts apart, or join them to another, under a new id); back
        // to the default after, which doesn't aggregate again.
        fun mode(m: Int) = rs.map { r ->
            ContentProviderOperation.newUpdate(ContentUris.withAppendedId(RawContacts.CONTENT_URI, r)).withValue(RawContacts.AGGREGATION_MODE, m).build()
        }
        cr.applyBatch(ContactsContract.AUTHORITY, ArrayList(mode(RawContacts.AGGREGATION_MODE_SUSPENDED) + ops + mode(RawContacts.AGGREGATION_MODE_DEFAULT)))
    }

    fun delete(id: Long) {
        if (cr.delete(ContentUris.withAppendedId(ContactsContract.Contacts.CONTENT_URI, id), null, null) == 0) throw Exception("no such contact")
    }

    private fun exists(id: Long): Boolean =
        cr.query(ContentUris.withAppendedId(ContactsContract.Contacts.CONTENT_URI, id), arrayOf(ContactsContract.Contacts._ID), null, null, null)?.use { it.moveToFirst() } == true

    fun image(id: Long, thumbnail: Boolean): String {
        val uri = ContentUris.withAppendedId(ContactsContract.Contacts.CONTENT_URI, id)
        val bytes = ContactsContract.Contacts.openContactPhotoInputStream(cr, uri, !thumbnail)?.use { it.readBytes() } ?: return ""
        val dir = File(rt.app.cacheDir, "asuka-contacts").apply { mkdirs() }
        val f = File(dir, if (thumbnail) "$id-thumb.jpg" else "$id.jpg")
        f.writeBytes(bytes)
        return f.absolutePath
    }

    fun setImage(id: Long, path: String) {
        val rs = raws(id)
        val bytes = if (path.isEmpty()) null else File(path).readBytes()
        val ops = ArrayList(rs.map { r ->
            ContentProviderOperation.newDelete(Data.CONTENT_URI).withSelection("${Data.RAW_CONTACT_ID} = ? AND ${Data.MIMETYPE} = ?",
                arrayOf(r.toString(), CommonDataKinds.Photo.CONTENT_ITEM_TYPE)).build()
        })
        // A Photo row's image: the provider makes its thumbnail and its
        // display photo as it's saved (RawContacts.DisplayPhoto's stream
        // would save it after the call returns).
        if (bytes != null) ops += ContentProviderOperation.newInsert(Data.CONTENT_URI).withValue(Data.RAW_CONTACT_ID, rs[0])
            .withValue(Data.MIMETYPE, CommonDataKinds.Photo.CONTENT_ITEM_TYPE).withValue(CommonDataKinds.Photo.PHOTO, bytes)
            .withValue(Data.IS_SUPER_PRIMARY, 1).build()
        cr.applyBatch(ContactsContract.AUTHORITY, ops)
    }
}
