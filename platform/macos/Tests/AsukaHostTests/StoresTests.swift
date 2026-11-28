import Contacts
import EventKit
import XCTest
@testable import AsukaHost

// CalendarStore.swift's and ContactsStore.swift's own work (iOS's too):
// RRULEs as EKRecurrenceRules and back, an event and a contact as the
// wire has them, Apple's labels of the other platforms' words, and the
// change feed. Nothing here touches the user's calendars or contacts.
@MainActor final class StoresTests: XCTestCase {
    let ny = TimeZone(identifier: "America/New_York")!

    func testRRuleBothWays() throws {
        let weekly = try XCTUnwrap(AsukaEventKit.rule("RRULE:FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,WE;COUNT=10", ny))
        XCTAssertEqual(weekly.frequency, .weekly)
        XCTAssertEqual(weekly.interval, 2)
        XCTAssertEqual(weekly.daysOfTheWeek?.map(\.dayOfTheWeek), [.monday, .wednesday])
        XCTAssertEqual(weekly.recurrenceEnd?.occurrenceCount, 10)
        XCTAssertEqual(AsukaEventKit.rrule(weekly, allDay: false, ny), "FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,WE;COUNT=10")

        let monthly = try XCTUnwrap(AsukaEventKit.rule("FREQ=MONTHLY;BYDAY=-1FR;UNTIL=20261231T235959Z", ny))
        XCTAssertEqual(monthly.daysOfTheWeek?.first?.weekNumber, -1)
        XCTAssertEqual(AsukaEventKit.rrule(monthly, allDay: false, ny), "FREQ=MONTHLY;BYDAY=-1FR;UNTIL=20261231T235959Z")

        // An all-day event's UNTIL is a date: the day's occurrence in.
        let yearly = try XCTUnwrap(AsukaEventKit.rule("FREQ=YEARLY;BYMONTHDAY=1,-1;BYMONTH=1,6;UNTIL=20300101", ny))
        XCTAssertEqual(yearly.daysOfTheMonth, [1, -1])
        XCTAssertEqual(yearly.monthsOfTheYear, [1, 6])
        XCTAssertEqual(AsukaEventKit.rrule(yearly, allDay: true, ny), "FREQ=YEARLY;BYMONTHDAY=1,-1;BYMONTH=1,6;UNTIL=20300101")

        // What EventKit doesn't take for a frequency, left out.
        let daily = try XCTUnwrap(AsukaEventKit.rule("FREQ=DAILY;BYDAY=MO;BYMONTH=3", ny))
        XCTAssertNil(daily.daysOfTheWeek)
        XCTAssertEqual(AsukaEventKit.rrule(daily, allDay: false, ny), "FREQ=DAILY")
        XCTAssertNil(AsukaEventKit.rule("", ny))
        XCTAssertNil(AsukaEventKit.rule("FREQ=HOURLY", ny))
        XCTAssertNil(AsukaEventKit.rule("COUNT=2", ny))
    }

    func testEventOnTheWire() throws {
        let s = EKEventStore()
        let e = EKEvent(eventStore: s)
        let o: [String: Any] = ["title": "Standup", "location": "", "notes": "Daily", "url": "https://example.com",
                                "startMs": 1_780_000_000_000, "endMs": 1_780_000_900_000, "allDay": false,
                                "rrule": "FREQ=DAILY;COUNT=5", "alarms": [10, 0]]
        let f = AsukaEventKit.Fields(o)
        XCTAssertEqual(f.occurrenceMs, f.startMs, "no occurrence: the start")
        AsukaEventKit.apply(f, to: e, rules: true, ny)
        (e.startDate, e.endDate) = AsukaEventKit.ekTimes(f.startMs, f.endMs, allDay: false, ny, now: Date())
        XCTAssertNil(e.location)
        XCTAssertEqual(e.alarms?.map(\.relativeOffset).sorted(), [-600, 0], "in no order")
        let j = AsukaEventKit.eventJSON(e, ny)
        XCTAssertEqual(j["title"] as? String, "Standup")
        XCTAssertEqual(j["rrule"] as? String, "FREQ=DAILY;COUNT=5")
        XCTAssertEqual(j["alarms"] as? [Int], [10, 0])
        XCTAssertEqual(j["startMs"] as? Int64, 1_780_000_000_000)
        XCTAssertEqual(j["occurrenceMs"] as? Int64, 1_780_000_000_000, "a new event's occurrence: its start")
        XCTAssertEqual((j["attendees"] as? [Any])?.count, 0)
        // Without rules, its recurrence stays.
        AsukaEventKit.apply(AsukaEventKit.Fields(["title": "x"]), to: e, rules: false, ny)
        XCTAssertEqual(e.recurrenceRules?.count, 1)
        AsukaEventKit.apply(AsukaEventKit.Fields(["title": "x"]), to: e, rules: true, ny)
        XCTAssertEqual(e.recurrenceRules?.count ?? 0, 0)

        XCTAssertEqual(AsukaEventKit.hex(AsukaEventKit.color("#ff007f")), "#ff007f")
        XCTAssertNil(AsukaEventKit.color("red"))
    }

    func testContactOnTheWire() throws {
        let o: [String: Any] = ["givenName": "Ada", "middleName": "King", "familyName": "Lovelace", "nickname": "Countess",
                                "phones": [["label": "mobile", "value": "1"], ["label": "work fax", "value": "2"], ["label": "boat", "value": "3"]],
                                "emails": [["label": "", "value": "ada@example.com"]],
                                "addresses": [["label": "work", "street": "12 St James's Sq", "city": "London", "region": "", "postalCode": "SW1Y 4LB", "country": "UK"]],
                                "birthday": "1815-12-10", "note": "first programmer"]
        let c = AsukaContactKit.build(o)
        XCTAssertEqual(c.phoneNumbers.map(\.label), [CNLabelPhoneNumberMobile, CNLabelPhoneNumberWorkFax, "boat"])
        XCTAssertEqual(c.emailAddresses.first?.label, CNLabelHome)
        XCTAssertEqual(c.postalAddresses.first?.label, CNLabelWork)
        let j = AsukaContactKit.json(c)
        XCTAssertEqual(j["middleName"] as? String, "King")
        XCTAssertEqual(j["nickname"] as? String, "Countess")
        let a = try XCTUnwrap((j["addresses"] as? [[String: Any]])?.first)
        XCTAssertEqual(a["city"] as? String, "London")
        XCTAssertEqual(a["postalCode"] as? String, "SW1Y 4LB")
        XCTAssertEqual(j["hasImage"] as? Bool, false)
        // Updating clears what the JSON leaves out.
        AsukaContactKit.fill(c, ["givenName": "Ada"], fallback: false, note: false)
        XCTAssertEqual(c.familyName, "")
        XCTAssertTrue(c.phoneNumbers.isEmpty && c.postalAddresses.isEmpty)
        XCTAssertNil(c.birthday)
        XCTAssertEqual(AsukaContactKit.labelID("Work", phone: false, empty: CNLabelHome), CNLabelWork)
        XCTAssertEqual(AsukaContactKit.labelID("iPhone", phone: true, empty: CNLabelPhoneNumberMobile), CNLabelPhoneNumberiPhone)
        XCTAssertEqual(AsukaContactKit.labelID("pager", phone: false, empty: CNLabelHome), "pager", "a phone's label, not an email's")
    }

    func testChangeFeed() {
        var starts = 0
        let feed = AsukaChangeFeed { _ in
            starts += 1
            return starts > 1 // the first can't: no access yet
        }
        var got: [String] = []
        func call() { feed.next { r in got.append((try? r.get()).map { _ in "change" } ?? "stopped") } }
        call()
        feed.changed()
        XCTAssertEqual(got, ["change"])
        feed.changed()
        feed.changed()
        call() // what came while nobody waited: one
        call()
        XCTAssertEqual(got, ["change", "change"])
        feed.stop()
        XCTAssertEqual(got, ["change", "change", "stopped"])
        XCTAssertEqual(starts, 2, "started once it could")
    }
}
