package dev.asuka

import android.provider.CalendarContract.Attendees
import android.provider.ContactsContract.CommonDataKinds
import android.provider.ContactsContract.Data
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

// platform/calendar's and platform/contacts' rules apart from the
// providers: a series ended before an occurrence (its RRULE's UNTIL),
// DURATION's text both ways, attendees' roles and answers, colors; a
// contact's labels as Android's types and its details as data rows.
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class CalendarContactsTest {
    // 2026-12-09 10:00 UTC.
    private val occ = 1_796_810_400_000L

    @Test
    fun untilEndsTheSeries() {
        // COUNT gives way to UNTIL, a second before the occurrence, in UTC.
        assertEquals("FREQ=WEEKLY;BYDAY=MO,WE;UNTIL=20261209T095959Z", AsukaCalendarRules.until("FREQ=WEEKLY;BYDAY=MO,WE;COUNT=10", occ - 1000, false))
        assertEquals("FREQ=DAILY;INTERVAL=2;UNTIL=20261209T095959Z", AsukaCalendarRules.until("RRULE:FREQ=DAILY;UNTIL=20301231T000000Z;INTERVAL=2", occ - 1000, false))
        // All day: the day before the occurrence's (UTC midnight), a date.
        val day = 1_796_774_400_000L // 2026-12-09 00:00 UTC
        assertEquals("FREQ=YEARLY;UNTIL=20261208", AsukaCalendarRules.until("FREQ=YEARLY", day - 1000, true))
    }

    @Test
    fun exdates() {
        assertEquals("20261209T100000Z", AsukaCalendarRules.exdate("", occ, false))
        assertEquals("20261202T100000Z,20261209T100000Z", AsukaCalendarRules.exdate("20261202T100000Z", occ, false))
        assertEquals("20261209T100000Z", AsukaCalendarRules.exdate("20261209T100000Z", occ, false))
        assertEquals("20261209", AsukaCalendarRules.exdate("", 1_796_774_400_000L, true))
    }

    @Test
    fun durations() {
        assertEquals("P3600S", AsukaCalendarRules.duration(3_600_000, false))
        assertEquals("P1D", AsukaCalendarRules.duration(86_400_000, true))
        assertEquals("P2D", AsukaCalendarRules.duration(86_400_001, true))
        assertEquals(3_600_000L, AsukaCalendarRules.durationMs("P3600S"))
        assertEquals(5_400_000L, AsukaCalendarRules.durationMs("PT1H30M"))
        assertEquals(86_400_000L, AsukaCalendarRules.durationMs("P1D"))
        assertEquals(2 * 604_800_000L, AsukaCalendarRules.durationMs("P2W"))
        assertEquals(-900_000L, AsukaCalendarRules.durationMs("-PT15M"))
        assertEquals(0L, AsukaCalendarRules.durationMs(""))
    }

    @Test
    fun attendeesNotesColors() {
        assertEquals("chair", AsukaCalendarRules.role(Attendees.RELATIONSHIP_ORGANIZER, Attendees.TYPE_REQUIRED))
        assertEquals("optional", AsukaCalendarRules.role(Attendees.RELATIONSHIP_ATTENDEE, Attendees.TYPE_OPTIONAL))
        assertEquals("nonParticipant", AsukaCalendarRules.role(Attendees.RELATIONSHIP_ATTENDEE, Attendees.TYPE_RESOURCE))
        assertEquals("", AsukaCalendarRules.role(Attendees.RELATIONSHIP_NONE, Attendees.TYPE_NONE))
        assertEquals("pending", AsukaCalendarRules.response(Attendees.ATTENDEE_STATUS_INVITED))
        assertEquals("tentative", AsukaCalendarRules.response(Attendees.ATTENDEE_STATUS_TENTATIVE))
        assertEquals("", AsukaCalendarRules.response(Attendees.ATTENDEE_STATUS_NONE))
        assertEquals("Bring snacks\n\nhttps://x.example", AsukaCalendarRules.notes("Bring snacks", "https://x.example"))
        assertEquals("See https://x.example", AsukaCalendarRules.notes("See https://x.example", "https://x.example"))
        assertEquals(0xffff0000.toInt(), AsukaCalendarRules.color("#ff0000"))
        assertEquals(0xff1e88e5.toInt(), AsukaCalendarRules.color(""))
    }

    @Test
    fun labelsAsTypes() {
        assertEquals(CommonDataKinds.Phone.TYPE_MOBILE, AsukaContactRows.phoneType(""))
        assertEquals(CommonDataKinds.Phone.TYPE_MOBILE, AsukaContactRows.phoneType("Mobile"))
        assertEquals(CommonDataKinds.Phone.TYPE_FAX_WORK, AsukaContactRows.phoneType("work fax"))
        assertEquals(CommonDataKinds.Phone.TYPE_CUSTOM, AsukaContactRows.phoneType("boat"))
        assertEquals(CommonDataKinds.Email.TYPE_WORK, AsukaContactRows.emailType("work"))
        assertEquals(CommonDataKinds.Email.TYPE_HOME, AsukaContactRows.emailType(""))
        assertEquals(CommonDataKinds.StructuredPostal.TYPE_CUSTOM, AsukaContactRows.postalType("cabin"))
    }

    @Test
    fun contactRows() {
        val c = JSONObject().put("givenName", "Ana").put("middleName", "M").put("familyName", "Lima").put("nickname", "Annie")
            .put("organization", "Acme").put("jobTitle", "CTO").put("birthday", "--04-01").put("note", "Hi")
            .put("phones", JSONArray().put(JSONObject().put("label", "boat").put("value", "+1 555")))
            .put("addresses", JSONArray().put(JSONObject().put("label", "work").put("street", "1 Main St").put("city", "Springfield").put("country", "USA")))
        val rows = AsukaContactRows.rows(c)
        assertEquals(listOf(CommonDataKinds.StructuredName.CONTENT_ITEM_TYPE, CommonDataKinds.Organization.CONTENT_ITEM_TYPE,
            CommonDataKinds.Nickname.CONTENT_ITEM_TYPE, CommonDataKinds.Phone.CONTENT_ITEM_TYPE, CommonDataKinds.StructuredPostal.CONTENT_ITEM_TYPE,
            CommonDataKinds.Event.CONTENT_ITEM_TYPE, CommonDataKinds.Note.CONTENT_ITEM_TYPE), rows.map { it.getAsString(Data.MIMETYPE) })
        assertEquals("M", rows[0].getAsString(CommonDataKinds.StructuredName.MIDDLE_NAME))
        assertEquals("boat", rows[3].getAsString(CommonDataKinds.Phone.LABEL))
        assertEquals(CommonDataKinds.StructuredPostal.TYPE_WORK, rows[4].getAsInteger(CommonDataKinds.StructuredPostal.TYPE))
        assertNull(rows[4].getAsString(CommonDataKinds.StructuredPostal.LABEL))
        assertEquals("Springfield", rows[4].getAsString(CommonDataKinds.StructuredPostal.CITY))
        // The form takes the names, organization and note as extras.
        assertEquals(listOf(CommonDataKinds.Nickname.CONTENT_ITEM_TYPE, CommonDataKinds.Phone.CONTENT_ITEM_TYPE,
            CommonDataKinds.StructuredPostal.CONTENT_ITEM_TYPE, CommonDataKinds.Event.CONTENT_ITEM_TYPE),
            AsukaContactRows.rows(c, names = false).map { it.getAsString(Data.MIMETYPE) })
    }
}
