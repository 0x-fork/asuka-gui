#if canImport(UIKit) && ASUKA_CALENDAR // an app that calls platform/calendar (see the CLI's iosFeatures)
import UIKit
import EventKit
import EventKitUI

/// platform/calendar's module: "request" (u8 access: not asked, denied, write
/// only, full), "calendars" and "events" (JSON: from, to in ms,
/// calendars) answer JSON; "add" (an event's JSON) shows the event editor
/// and answers u8 saved. What writes without a form, and "nextChange", is
/// CalendarStore.swift's (the Mac's too).
@MainActor final class AsukaCalendar: NSObject, EKEventEditViewDelegate {
    static let shared = AsukaCalendar()
    private let store = EKEventStore()
    private var adding: ((Result<Data, Error>) -> Void)?

    static func access() -> UInt8 {
        let s = EKEventStore.authorizationStatus(for: .event)
        if #available(iOS 17.0, *) {
            switch s {
            case .fullAccess: return 3
            case .writeOnly: return 2
            case .notDetermined: return 0
            default: return 1
            }
        }
        switch s {
        case .authorized: return 3
        case .notDetermined: return 0
        default: return 1
        }
    }

    /// EKEventStoreChanged, once someone waits for it with full access.
    private lazy var feed = AsukaEventKit.feed({ [unowned self] in self.store }, access: { Self.access() })

    func methods(_ rt: AsukaRuntime) -> [String: AsukaModuleMethod] {
        var m: [String: AsukaModuleMethod] = [
            "request": { [unowned self] _, reply in
                guard Self.access() != 3 else { reply(.success(Data([3]))); return }
                let done: (Bool, Error?) -> Void = { _, _ in DispatchQueue.main.async { reply(.success(Data([Self.access()]))) } }
                if #available(iOS 17.0, *) { self.store.requestFullAccessToEvents(completion: done) }
                else { self.store.requestAccess(to: .event, completion: done) }
            },
            "calendars": { [unowned self] _, reply in
                guard Self.access() == 3 else { reply(.failure(AsukaModuleError("not allowed"))); return }
                let cs = self.store.calendars(for: .event).map { AsukaEventKit.calendarJSON($0) }
                reply(.success((try? JSONSerialization.data(withJSONObject: cs)) ?? Data("[]".utf8)))
            },
            "events": { [unowned self] args, reply in
                guard Self.access() == 3 else { reply(.failure(AsukaModuleError("not allowed"))); return }
                let o = (try? JSONSerialization.jsonObject(with: args)) as? [String: Any] ?? [:]
                let from = Date(timeIntervalSince1970: (o["from"] as? Double ?? 0) / 1000)
                let to = Date(timeIntervalSince1970: (o["to"] as? Double ?? 0) / 1000)
                let ids = Set(o["calendars"] as? [String] ?? [])
                let cals = ids.isEmpty ? nil : self.store.calendars(for: .event).filter { ids.contains($0.calendarIdentifier) }
                let store = self.store
                DispatchQueue.global(qos: .userInitiated).async {
                    // EventKit's predicate spans at most four years: in steps.
                    var out: [[String: Any]] = []
                    var start = from
                    while start < to {
                        let end = min(to, Calendar.current.date(byAdding: .year, value: 4, to: start) ?? to)
                        for e in store.events(matching: store.predicateForEvents(withStart: start, end: end, calendars: cals)) {
                            // An event over a step's edge comes in both: once.
                            if e.startDate < start && start != from { continue }
                            out.append(AsukaEventKit.eventJSON(e))
                        }
                        start = end
                    }
                    out.sort { ($0["startMs"] as? Int64 ?? 0) < ($1["startMs"] as? Int64 ?? 0) }
                    reply(Result { try JSONSerialization.data(withJSONObject: out) })
                }
            },
            "add": { [unowned self, weak rt] args, reply in
                guard let top = rt?.topController else { reply(.failure(AsukaModuleError("no screen"))); return }
                let o = (try? JSONSerialization.jsonObject(with: args)) as? [String: Any] ?? [:]
                let present = {
                    let e = EKEvent(eventStore: self.store)
                    let f = AsukaEventKit.Fields(o)
                    AsukaEventKit.apply(f, to: e, rules: true, .current)
                    if f.startMs > 0 {
                        (e.startDate, e.endDate) = AsukaEventKit.ekTimes(f.startMs, f.endMs, allDay: f.allDay, .current, now: Date())
                    }
                    if let id = o["calendarId"] as? String, !id.isEmpty, let c = self.store.calendar(withIdentifier: id) { e.calendar = c }
                    let vc = EKEventEditViewController()
                    vc.eventStore = self.store
                    vc.event = e
                    vc.editViewDelegate = self
                    self.adding = reply
                    top.present(vc, animated: true)
                }
                // iOS 17's editor runs outside the app: no permission. Before, it needs access.
                if #available(iOS 17.0, *) { present() }
                else {
                    self.store.requestAccess(to: .event) { ok, _ in
                        DispatchQueue.main.async { ok ? present() : reply(.failure(AsukaModuleError("not allowed"))) }
                    }
                }
            },
        ]
        m.merge(AsukaEventKit.methods({ [unowned self] in self.store }, access: { Self.access() }, feed: feed)) { a, _ in a }
        return m
    }

    nonisolated func eventEditViewController(_ vc: EKEventEditViewController, didCompleteWith action: EKEventEditViewAction) {
        MainActor.assumeIsolated {
            vc.dismiss(animated: true)
            adding?(.success(Data([action == .saved ? 1 : 0])))
            adding = nil
        }
    }
}
#endif
