// CalendarStore.swift (the same file in platform/ios and platform/macos):
// platform/calendar's EventKit, which iOS and the Mac share: events as
// the wire has them, RRULEs as EKRecurrenceRules, and the methods that
// read and write the store without a form: "event", "create", "update",
// "delete", "createCalendar", "deleteCalendar", "nextChange" and "stop".
// The hosts' Calendar.swift adds "request", "calendars", "events" and
// "add" (iOS's event editor, the Mac's alert).
//
// The wire: an event is {id, calendarId, title, location, notes, url,
// startMs, endMs, allDay, occurrenceMs, rrule, alarms, attendees}: times
// in ms (an all-day event's days at UTC midnight, its end the day after
// the last), occurrenceMs the occurrence's start as its series has it
// (EKEvent's occurrenceDate), rrule RFC 5545's RRULE value, alarms the
// minutes before the start. "update" takes {event, span} and "delete"
// {id, occurrenceMs, startMs, span}, span "this", "future" or "all".
// The Mac's host (no AsukaOps module), or iOS's with platform/calendar; not
// the iOS host's package built for the Mac (swift test).
#if canImport(EventKit) && ((canImport(UIKit) && ASUKA_CALENDAR) || !canImport(AsukaOps))
import CoreGraphics
@preconcurrency import EventKit
import Foundation

enum AsukaEventKit {
    // MARK: Times

    static func ms(_ d: Date) -> Int64 { Int64((d.timeIntervalSince1970 * 1000).rounded(.down)) }

    static func date(_ ms: Int64) -> Date { Date(timeIntervalSince1970: Double(ms) / 1000) }

    static var utc: Calendar {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = TimeZone(identifier: "UTC")!
        return c
    }

    static func local(_ tz: TimeZone) -> Calendar {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = tz
        return c
    }

    /// A local day's midnight as the wire's: that day's UTC midnight.
    static func dayMs(_ d: Date, _ tz: TimeZone) -> Int64 {
        let c = local(tz).dateComponents([.year, .month, .day], from: d)
        return ms(utc.date(from: DateComponents(year: c.year, month: c.month, day: c.day))!)
    }

    /// The wire's day (UTC midnight) as the local day's midnight.
    static func localDay(_ ms: Int64, _ tz: TimeZone) -> Date {
        let c = utc.dateComponents([.year, .month, .day], from: date(ms))
        return local(tz).date(from: DateComponents(year: c.year, month: c.month, day: c.day))!
    }

    /// An event's start and end as the wire has them: all-day events'
    /// days at UTC midnight (as Android keeps them), their end the day
    /// after the last (EventKit's is the last day's end).
    static func wireMs(_ start: Date, _ end: Date, allDay: Bool, _ tz: TimeZone) -> (Int64, Int64) {
        guard allDay else { return (ms(start), ms(end)) }
        let s = dayMs(start, tz), e = dayMs(end, tz)
        return (s, ms(utc.date(byAdding: .day, value: 1, to: date(e))!))
    }

    /// The wire's start and end as EventKit takes them: all-day days (UTC
    /// on the wire) the same days here, the end day inclusive; an end
    /// before the start an hour after it (the start's day, all day). No
    /// start: the next hour (all day: today).
    static func ekTimes(_ startMs: Int64, _ endMs: Int64, allDay: Bool, _ tz: TimeZone, now: Date) -> (Date, Date) {
        let cal = local(tz)
        var start = date(startMs), end = date(endMs)
        if startMs <= 0 {
            start = cal.dateInterval(of: .hour, for: now)!.start.addingTimeInterval(3600)
            end = start
        }
        if allDay {
            if startMs > 0 {
                start = localDay(startMs, tz)
                end = localDay(endMs, tz)
            } else {
                start = cal.startOfDay(for: now)
                end = start
            }
            return end > start ? (start, end.addingTimeInterval(-1)) : (start, start)
        }
        return end > start ? (start, end) : (start, start.addingTimeInterval(3600))
    }

    // MARK: RRULE

    static let codes = ["SU", "MO", "TU", "WE", "TH", "FR", "SA"]

    /// UNTIL's value: an all-day event's its local day, else a UTC time.
    static func untilText(_ d: Date, allDay: Bool, _ tz: TimeZone) -> String {
        let c = allDay ? local(tz).dateComponents([.year, .month, .day], from: d)
            : utc.dateComponents([.year, .month, .day, .hour, .minute, .second], from: d)
        let day = String(format: "%04d%02d%02d", c.year ?? 0, c.month ?? 0, c.day ?? 0)
        return allDay ? day : day + String(format: "T%02d%02d%02dZ", c.hour ?? 0, c.minute ?? 0, c.second ?? 0)
    }

    /// r as RFC 5545's RRULE value.
    static func rrule(_ r: EKRecurrenceRule, allDay: Bool, _ tz: TimeZone) -> String {
        var p: [String] = []
        switch r.frequency {
        case .daily: p.append("FREQ=DAILY")
        case .weekly: p.append("FREQ=WEEKLY")
        case .monthly: p.append("FREQ=MONTHLY")
        case .yearly: p.append("FREQ=YEARLY")
        @unknown default: p.append("FREQ=DAILY")
        }
        if r.interval > 1 { p.append("INTERVAL=\(r.interval)") }
        if let ds = r.daysOfTheWeek, !ds.isEmpty {
            p.append("BYDAY=" + ds.map { (($0.weekNumber != 0) ? "\($0.weekNumber)" : "") + codes[($0.dayOfTheWeek.rawValue - 1) % 7] }.joined(separator: ","))
        }
        if let ds = r.daysOfTheMonth, !ds.isEmpty { p.append("BYMONTHDAY=" + ds.map { "\($0.intValue)" }.joined(separator: ",")) }
        if let ms = r.monthsOfTheYear, !ms.isEmpty { p.append("BYMONTH=" + ms.map { "\($0.intValue)" }.joined(separator: ",")) }
        if let ps = r.setPositions, !ps.isEmpty { p.append("BYSETPOS=" + ps.map { "\($0.intValue)" }.joined(separator: ",")) }
        if let end = r.recurrenceEnd {
            if end.occurrenceCount > 0 {
                p.append("COUNT=\(end.occurrenceCount)")
            } else if let d = end.endDate {
                p.append("UNTIL=" + untilText(d, allDay: allDay, tz))
            }
        }
        return p.joined(separator: ";")
    }

    /// UNTIL's time as EventKit's end: a date's last second (the day's
    /// occurrence in), a time without Z the device's.
    static func until(_ v: String, _ tz: TimeZone) -> Date? {
        let s = v.hasSuffix("Z") ? String(v.dropLast()) : v
        let ch = Array(s)
        func n(_ a: Int, _ b: Int) -> Int? { b <= ch.count ? Int(String(ch[a..<b])) : nil }
        guard let y = n(0, 4), let mo = n(4, 6), let d = n(6, 8) else { return nil }
        if ch.count < 15 {
            return local(tz).date(from: DateComponents(year: y, month: mo, day: d, hour: 23, minute: 59, second: 59))
        }
        let dc = DateComponents(year: y, month: mo, day: d, hour: n(9, 11) ?? 0, minute: n(11, 13) ?? 0, second: n(13, 15) ?? 0)
        return (v.hasSuffix("Z") ? utc : local(tz)).date(from: dc)
    }

    /// An RRULE value ("RRULE:" before it or not) as an EKRecurrenceRule;
    /// nil for "" or a frequency EventKit doesn't repeat by.
    static func rule(_ text: String, _ tz: TimeZone) -> EKRecurrenceRule? {
        var s = text.trimmingCharacters(in: .whitespaces)
        if s.uppercased().hasPrefix("RRULE:") { s = String(s.dropFirst(6)) }
        guard !s.isEmpty else { return nil }
        var freq: EKRecurrenceFrequency?
        var interval = 1, count = 0
        var end: Date?
        var days: [EKRecurrenceDayOfWeek] = [], monthDays: [NSNumber] = [], months: [NSNumber] = [], positions: [NSNumber] = []
        func ints(_ v: String) -> [NSNumber] { v.split(separator: ",").compactMap { Int($0.trimmingCharacters(in: .whitespaces)) }.map { NSNumber(value: $0) } }
        for part in s.split(separator: ";") {
            let kv = part.split(separator: "=", maxSplits: 1).map { $0.trimmingCharacters(in: .whitespaces) }
            guard kv.count == 2 else { continue }
            let v = kv[1]
            switch kv[0].uppercased() {
            case "FREQ":
                switch v.uppercased() {
                case "DAILY": freq = .daily
                case "WEEKLY": freq = .weekly
                case "MONTHLY": freq = .monthly
                case "YEARLY": freq = .yearly
                default: return nil
                }
            case "INTERVAL": interval = max(1, Int(v) ?? 1)
            case "COUNT": count = Int(v) ?? 0
            case "UNTIL": end = until(v, tz)
            case "BYDAY":
                for d in v.uppercased().split(separator: ",") {
                    let t = d.trimmingCharacters(in: .whitespaces)
                    guard t.count >= 2, let at = codes.firstIndex(of: String(t.suffix(2))), let w = EKWeekday(rawValue: at + 1) else { continue }
                    let lead = t.dropLast(2)
                    let nth = lead.isEmpty ? 0 : (Int(lead) ?? 0)
                    days.append(nth == 0 ? EKRecurrenceDayOfWeek(w) : EKRecurrenceDayOfWeek(w, weekNumber: nth))
                }
            case "BYMONTHDAY": monthDays = ints(v)
            case "BYMONTH": months = ints(v)
            case "BYSETPOS": positions = ints(v)
            default: break
            }
        }
        guard let freq else { return nil }
        let e: EKRecurrenceEnd? = count > 0 ? EKRecurrenceEnd(occurrenceCount: count) : end.map { EKRecurrenceEnd(end: $0) }
        // EventKit takes each BY part only for the frequencies it means.
        let byDay = freq == .daily || days.isEmpty ? nil : days
        let byMonthDay = freq == .monthly || freq == .yearly ? (monthDays.isEmpty ? nil : monthDays) : nil
        let byMonth = freq == .yearly && !months.isEmpty ? months : nil
        return EKRecurrenceRule(recurrenceWith: freq, interval: interval, daysOfTheWeek: byDay, daysOfTheMonth: byMonthDay,
                                monthsOfTheYear: byMonth, weeksOfTheYear: nil, daysOfTheYear: nil,
                                setPositions: positions.isEmpty || byDay == nil && byMonthDay == nil ? nil : positions, end: e)
    }

    // MARK: Events as JSON

    static func hex(_ c: CGColor?) -> String {
        guard let c = c?.converted(to: CGColorSpace(name: CGColorSpace.sRGB)!, intent: .defaultIntent, options: nil),
              let p = c.components, p.count >= 3 else { return "" }
        func ch(_ v: CGFloat) -> Int { Int(min(max(v, 0), 1) * 255) }
        return String(format: "#%02x%02x%02x", ch(p[0]), ch(p[1]), ch(p[2]))
    }

    /// "#rrggbb" as a CGColor (nil if it isn't one).
    static func color(_ s: String) -> CGColor? {
        var h = s.trimmingCharacters(in: .whitespaces)
        if h.hasPrefix("#") { h.removeFirst() }
        guard h.count == 6, let v = UInt32(h, radix: 16) else { return nil }
        return CGColor(srgbRed: CGFloat((v >> 16) & 0xff) / 255, green: CGFloat((v >> 8) & 0xff) / 255, blue: CGFloat(v & 0xff) / 255, alpha: 1)
    }

    static func calendarJSON(_ c: EKCalendar) -> [String: Any] {
        ["id": c.calendarIdentifier, "title": c.title, "color": hex(c.cgColor),
         "source": c.source?.title ?? "", "writable": c.allowsContentModifications]
    }

    static func role(_ r: EKParticipantRole) -> String {
        switch r {
        case .required: return "required"
        case .optional: return "optional"
        case .chair: return "chair"
        case .nonParticipant: return "nonParticipant"
        default: return ""
        }
    }

    static func response(_ s: EKParticipantStatus) -> String {
        switch s {
        case .pending: return "pending"
        case .accepted: return "accepted"
        case .declined: return "declined"
        case .tentative: return "tentative"
        case .delegated: return "delegated"
        default: return ""
        }
    }

    static func eventJSON(_ e: EKEvent, _ tz: TimeZone = .current) -> [String: Any] {
        let (s, en) = wireMs(e.startDate, e.endDate, allDay: e.isAllDay, tz)
        let occ: Date? = e.occurrenceDate
        let o = occ.map { e.isAllDay ? dayMs($0, tz) : ms($0) } ?? s
        // EventKit keeps them in no order: the earliest first.
        let alarms: [Int] = (e.alarms ?? []).compactMap { $0.absoluteDate == nil ? Int((-$0.relativeOffset / 60).rounded()) : nil }.sorted(by: >)
        let attendees: [[String: Any]] = (e.attendees ?? []).map { p in
            var email = p.url.absoluteString
            if p.url.scheme?.lowercased() == "mailto" { email = (p.url as NSURL).resourceSpecifier ?? email }
            return ["name": p.name ?? "", "email": email, "role": role(p.participantRole), "response": response(p.participantStatus), "me": p.isCurrentUser]
        }
        return [
            "id": e.eventIdentifier ?? "", "calendarId": e.calendar?.calendarIdentifier ?? "",
            "title": e.title ?? "", "location": e.location ?? "", "notes": e.notes ?? "", "url": e.url?.absoluteString ?? "",
            "startMs": s, "endMs": en, "allDay": e.isAllDay, "occurrenceMs": o,
            "rrule": e.recurrenceRules?.first.map { rrule($0, allDay: e.isAllDay, tz) } ?? "",
            "alarms": alarms, "attendees": attendees,
        ]
    }

    // MARK: Writing an event

    /// What an event's JSON says, the times and the times' kind apart.
    struct Fields {
        var title = "", location = "", notes = "", url = "", calendarID = "", rrule = ""
        var startMs: Int64 = 0, endMs: Int64 = 0, occurrenceMs: Int64 = 0
        var allDay = false
        var alarms: [Int] = []

        init(_ o: [String: Any]) {
            func s(_ k: String) -> String { o[k] as? String ?? "" }
            func n(_ k: String) -> Int64 { (o[k] as? NSNumber)?.int64Value ?? 0 }
            title = s("title"); location = s("location"); notes = s("notes"); url = s("url"); calendarID = s("calendarId"); rrule = s("rrule")
            startMs = n("startMs"); endMs = n("endMs"); occurrenceMs = n("occurrenceMs")
            if occurrenceMs == 0 { occurrenceMs = startMs }
            allDay = o["allDay"] as? Bool ?? false
            alarms = (o["alarms"] as? [NSNumber] ?? []).map(\.intValue)
        }
    }

    /// Sets e's title, place, notes, link, alarms and (rules) recurrence
    /// from f; the times are the caller's.
    static func apply(_ f: Fields, to e: EKEvent, rules: Bool, _ tz: TimeZone) {
        e.title = f.title
        e.location = f.location.isEmpty ? nil : f.location
        e.notes = f.notes.isEmpty ? nil : f.notes
        e.url = f.url.isEmpty ? nil : URL(string: f.url)
        e.isAllDay = f.allDay
        e.alarms = f.alarms.isEmpty ? nil : f.alarms.map { EKAlarm(relativeOffset: -Double($0) * 60) }
        if rules {
            e.recurrenceRules = rule(f.rrule, tz).map { [$0] }
        }
    }

    /// The occurrence of event id that started at occurrenceMs as its
    /// series has it (one moved on its own starts at startMs): EventKit
    /// finds an occurrence only among a range's events. An event that
    /// doesn't repeat: itself.
    static func occurrence(_ s: EKEventStore, _ id: String, _ occurrenceMs: Int64, _ startMs: Int64, _ tz: TimeZone) -> EKEvent? {
        guard let first = s.event(withIdentifier: id) else { return nil }
        guard first.hasRecurrenceRules || first.isDetached else { return first }
        let occ = first.isAllDay ? localDay(occurrenceMs, tz) : date(occurrenceMs)
        let start = first.isAllDay ? localDay(startMs, tz) : date(startMs)
        let from = min(occ, start).addingTimeInterval(-2 * 86400), to = max(occ, start).addingTimeInterval(2 * 86400)
        let cal = first.calendar.map { [$0] }
        return s.events(matching: s.predicateForEvents(withStart: from, end: to, calendars: cal)).first { e in
            guard e.eventIdentifier == id, let d = e.occurrenceDate else { return false }
            return first.isAllDay ? local(tz).isDate(d, inSameDayAs: occ) : abs(d.timeIntervalSince(occ)) < 1
        }
    }

    static let noEvent = AsukaModuleError("no such event")

    /// "update": {event, span}.
    static func update(_ s: EKEventStore, _ o: [String: Any], _ tz: TimeZone) throws {
        guard let w = o["event"] as? [String: Any], let id = w["id"] as? String, !id.isEmpty else { throw AsukaModuleError("calendar.update: bad arguments") }
        let f = Fields(w)
        let span = o["span"] as? String ?? "all"
        let (start, end) = ekTimes(f.startMs, f.endMs, allDay: f.allDay, tz, now: Date())
        if span == "all" {
            guard let e = s.event(withIdentifier: id) else { throw noEvent }
            let repeats = e.hasRecurrenceRules
            // The series moves by as much as the occurrence did.
            var newStart = start
            if repeats {
                if f.allDay && e.isAllDay {
                    let days = Int((f.startMs - f.occurrenceMs) / 86_400_000)
                    newStart = local(tz).date(byAdding: .day, value: days, to: local(tz).startOfDay(for: e.startDate))!
                } else {
                    newStart = e.startDate.addingTimeInterval(Double(f.startMs - f.occurrenceMs) / 1000)
                }
            }
            apply(f, to: e, rules: true, tz)
            e.startDate = newStart
            e.endDate = newStart.addingTimeInterval(end.timeIntervalSince(start))
            try s.save(e, span: repeats ? .futureEvents : .thisEvent, commit: true)
            return
        }
        guard let e = occurrence(s, id, f.occurrenceMs, f.startMs, tz) else { throw noEvent }
        apply(f, to: e, rules: span == "future", tz)
        e.startDate = start
        e.endDate = end
        try s.save(e, span: span == "future" ? .futureEvents : .thisEvent, commit: true)
    }

    /// "delete": {id, occurrenceMs, startMs, span}.
    static func delete(_ s: EKEventStore, _ o: [String: Any], _ tz: TimeZone) throws {
        guard let id = o["id"] as? String, !id.isEmpty else { throw AsukaModuleError("calendar.delete: bad arguments") }
        let span = o["span"] as? String ?? "all"
        func n(_ k: String) -> Int64 { (o[k] as? NSNumber)?.int64Value ?? 0 }
        if span == "all" {
            guard let e = s.event(withIdentifier: id) else { throw noEvent }
            try s.remove(e, span: e.hasRecurrenceRules ? .futureEvents : .thisEvent, commit: true)
            return
        }
        let occ = n("occurrenceMs") == 0 ? n("startMs") : n("occurrenceMs")
        guard let e = occurrence(s, id, occ, n("startMs"), tz) else { throw noEvent }
        try s.remove(e, span: span == "future" ? .futureEvents : .thisEvent, commit: true)
    }

    /// "create": a new event of the JSON, in its calendar or the default:
    /// its id.
    static func create(_ s: EKEventStore, _ o: [String: Any], _ tz: TimeZone) throws -> String {
        let f = Fields(o)
        let e = EKEvent(eventStore: s)
        apply(f, to: e, rules: true, tz)
        (e.startDate, e.endDate) = ekTimes(f.startMs, f.endMs, allDay: f.allDay, tz, now: Date())
        var c: EKCalendar?
        if !f.calendarID.isEmpty {
            c = s.calendar(withIdentifier: f.calendarID)
            if c == nil { throw AsukaModuleError("no such calendar") }
        }
        guard let cal = c ?? s.defaultCalendarForNewEvents else { throw AsukaModuleError("no calendar to add to") }
        e.calendar = cal
        try s.save(e, span: .thisEvent, commit: true)
        return e.eventIdentifier ?? ""
    }

    /// "createCalendar": {title, color}, in the account new events go to,
    /// else the device's, else iCloud's.
    static func createCalendar(_ s: EKEventStore, _ o: [String: Any]) throws -> [String: Any] {
        let title = o["title"] as? String ?? ""
        var sources: [EKSource] = []
        if let d = s.defaultCalendarForNewEvents?.source { sources.append(d) }
        sources += s.sources.filter { $0.sourceType == .local } + s.sources.filter { $0.sourceType == .calDAV }
        var last: Error?
        for src in sources {
            let c = EKCalendar(for: .event, eventStore: s)
            c.title = title
            c.source = src
            if let col = color(o["color"] as? String ?? "") { c.cgColor = col }
            do {
                try s.saveCalendar(c, commit: true)
                return calendarJSON(c)
            } catch {
                last = error
            }
        }
        throw last ?? AsukaModuleError("no account to make a calendar in")
    }

    static func deleteCalendar(_ s: EKEventStore, _ o: [String: Any]) throws {
        guard let c = s.calendar(withIdentifier: o["id"] as? String ?? "") else { throw AsukaModuleError("no such calendar") }
        try s.removeCalendar(c, commit: true)
    }

    // MARK: The methods

    /// The methods both hosts have, over store, with access answering
    /// platform/calendar's Access (on the main thread). The store's calls
    /// run on a worker.
    @MainActor static func methods(_ store: @escaping () -> EKEventStore, access: @escaping () -> UInt8, feed: AsukaChangeFeed) -> [String: AsukaModuleMethod] {
        func run(_ need: UInt8, _ args: Data, _ reply: @escaping (Result<Data, Error>) -> Void, _ work: @escaping (EKEventStore, [String: Any]) throws -> Data) {
            guard access() >= need else { reply(.failure(AsukaModuleError("not allowed"))); return }
            let s = store()
            let o = (try? JSONSerialization.jsonObject(with: args)) as? [String: Any] ?? [:]
            DispatchQueue.global(qos: .userInitiated).async {
                let r = Result { try work(s, o) }.mapError { e -> Error in e is AsukaModuleError ? e : AsukaModuleError((e as NSError).localizedDescription) }
                DispatchQueue.main.async { reply(r) }
            }
        }
        let tz = { TimeZone.current }
        var m: [String: AsukaModuleMethod] = [
            "event": { args, reply in
                run(3, args, reply) { s, o in
                    guard let e = s.event(withIdentifier: o["id"] as? String ?? "") else { return Data() }
                    return try JSONSerialization.data(withJSONObject: eventJSON(e, tz()))
                }
            },
            "create": { args, reply in run(2, args, reply) { s, o in Data(try create(s, o, tz()).utf8) } },
            "update": { args, reply in run(3, args, reply) { s, o in try update(s, o, tz()); return Data() } },
            "delete": { args, reply in run(3, args, reply) { s, o in try delete(s, o, tz()); return Data() } },
            "createCalendar": { args, reply in run(3, args, reply) { s, o in try JSONSerialization.data(withJSONObject: createCalendar(s, o)) } },
            "deleteCalendar": { args, reply in run(3, args, reply) { s, o in try deleteCalendar(s, o); return Data() } },
        ]
        m.merge(feed.methods()) { a, _ in a }
        return m
    }

    /// The feed of EKEventStoreChanged, for store: watched once access is
    /// full.
    @MainActor static func feed(_ store: @escaping () -> EKEventStore, access: @escaping () -> UInt8) -> AsukaChangeFeed {
        AsukaChangeFeed { feed in
            guard access() == 3 else { return false }
            NotificationCenter.default.addObserver(forName: .EKEventStoreChanged, object: store(), queue: .main) { [weak feed] _ in
                MainActor.assumeIsolated { feed?.changed() }
            }
            return true
        }
    }
}
#endif
