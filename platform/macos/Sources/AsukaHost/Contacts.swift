// platform/contacts on a Mac, with the Contacts framework as on iOS:
// "request" answers u8 access (not asked, denied, limited, full), "list"
// (JSON: name, limit) and "pick" contacts as iOS's JSON, "add" (a
// contact's JSON) u8 saved; the methods that read and write without a
// form, and "nextChange", are ContactsStore.swift's (iOS's too). macOS
// has no new-contact screen: "add" asks
// with an alert over the window (the contact's name, phones and emails)
// and saves it on Add. "pick" is the system's CNContactPicker, a popover
// from the top of the window. macOS asks for access once, with the app's
// NSContactsUsageDescription.
import AppKit
import Contacts
import ContactsUI

@MainActor final class AsukaContacts: NSObject, CNContactPickerDelegate {
    static let shared = AsukaContacts()
    private lazy var store = CNContactStore()
    private var picker: CNContactPicker?
    private var picking: ((Result<Data, Error>) -> Void)?

    /// Whether the picker shows (the automation's JSON).
    var pickerShown: Bool { picking != nil }

    // MARK: Access

    /// CNContactStore's authorization status for contacts (the
    /// automation's seam's, under it).
    static func status() -> Int {
        if let s = AsukaAccessFake.status("contacts") { return s }
        return CNContactStore.authorizationStatus(for: .contacts).rawValue
    }

    /// Asks the user, then calls done on the main thread.
    func request(_ done: @escaping () -> Void) {
        if AsukaAccessFake.request("contacts") {
            DispatchQueue.main.async { done() }
            return
        }
        store.requestAccess(for: .contacts) { _, _ in DispatchQueue.main.async { done() } }
    }

    /// The status as platform/contacts' Access: not asked, denied, limited,
    /// full.
    static func access() -> UInt8 {
        switch status() {
        case 3: return 3 // authorized
        case 1, 2: return 1 // restricted, denied
        case 0: return 0
        default: return 2 // limited
        }
    }

    /// Asks if it's not been asked, then calls then with whether contacts
    /// may be read and written.
    func allowed(_ then: @escaping (Bool) -> Void) {
        if Self.status() == 0 {
            request { then(Self.access() >= 2) }
            return
        }
        then(Self.access() >= 2)
    }

    // MARK: Contacts as JSON

    /// The keys a contact is fetched with.
    nonisolated static var keys: [CNKeyDescriptor] { AsukaContactKit.keys(note: AsukaContactKit.notes == true) }

    /// A contact as the wire's JSON (the keys it doesn't have empty).
    nonisolated static func json(_ c: CNContact) -> [String: Any] { AsukaContactKit.json(c) }

    /// A birthday as the wire has it: YYYY-MM-DD, or --MM-DD without a
    /// year; "" without a month or day.
    nonisolated static func birthday(_ year: Int?, _ month: Int?, _ day: Int?) -> String { AsukaContactKit.birthday(year, month, day) }

    // MARK: Adding

    /// "add"'s JSON.
    struct Args {
        var name = "", givenName = "", familyName = "", organization = "", jobTitle = "", birthday = ""
        var phones: [(label: String, value: String)] = []
        var emails: [(label: String, value: String)] = []
        /// The JSON's other fields (addresses, middle name, nickname, note).
        var rest: [String: Any] = [:]

        init() {}
        init(_ o: [String: Any]) {
            rest = o
            func s(_ k: String) -> String { o[k] as? String ?? "" }
            func items(_ k: String) -> [(label: String, value: String)] {
                (o[k] as? [[String: Any]] ?? []).map { ($0["label"] as? String ?? "", $0["value"] as? String ?? "") }
            }
            name = s("name"); givenName = s("givenName"); familyName = s("familyName")
            organization = s("organization"); jobTitle = s("jobTitle"); birthday = s("birthday")
            phones = items("phones"); emails = items("emails")
        }

        /// As the wire's JSON.
        var json: [String: Any] {
            var o = rest
            for (k, v) in ["name": name, "givenName": givenName, "familyName": familyName, "organization": organization,
                           "jobTitle": jobTitle, "birthday": birthday] { o[k] = v }
            o["phones"] = phones.map { ["label": $0.label, "value": $0.value] }
            o["emails"] = emails.map { ["label": $0.label, "value": $0.value] }
            return o
        }
    }

    /// Reads YYYY-MM-DD or --MM-DD.
    nonisolated static func parseBirthday(_ s: String) -> (year: Int, month: Int, day: Int)? { AsukaContactKit.parseBirthday(s) }

    /// A new contact of "add"'s JSON.
    nonisolated static func build(_ o: Args) -> CNMutableContact { AsukaContactKit.build(o.json) }

    /// The add alert's message and informative text: the name, then the
    /// organization, phones and emails, a line each.
    nonisolated static func alertText(_ o: Args) -> (title: String, info: String) {
        var title = (o.givenName + " " + o.familyName).trimmingCharacters(in: .whitespaces)
        if title.isEmpty { title = o.name }
        if title.isEmpty { title = o.organization }
        var lines: [String] = []
        if !o.organization.isEmpty && title != o.organization {
            lines.append(o.jobTitle.isEmpty ? o.organization : o.jobTitle + " · " + o.organization)
        }
        func item(_ label: String, _ v: String) -> String { label.isEmpty ? v : label + ": " + v }
        for p in o.phones { lines.append(item(p.label, p.value)) }
        for e in o.emails { lines.append(item(e.label, e.value)) }
        if !o.birthday.isEmpty { lines.append(o.birthday) }
        return (title, lines.joined(separator: "\n"))
    }

    /// Saves a contact, once the user said Add.
    func save(_ o: Args, _ reply: @escaping (Result<Data, Error>) -> Void) {
        allowed { [weak self] ok in
            guard let self else { return }
            guard ok else { reply(.failure(asukaNotAllowed)); return }
            let req = CNSaveRequest()
            req.add(Self.build(o), toContainerWithIdentifier: nil)
            do {
                try self.store.execute(req)
                reply(.success(Data([1])))
            } catch {
                reply(.failure(AsukaModules2Kit.error(error, "couldn't save the contact")))
            }
        }
    }

    // MARK: Picking

    /// Answers pick: the contact, fetched again with every key if access
    /// allows (the picker's carries only the ones it shows), or "" once
    /// the picker closes without one.
    private func picked(_ c: CNContact?) {
        guard let reply = picking else { return }
        picking = nil
        guard var c else { reply(.success(Data())); return }
        if Self.access() == 3, let full = try? store.unifiedContact(withIdentifier: c.identifier, keysToFetch: Self.keys) { c = full }
        reply(Result { try JSONSerialization.data(withJSONObject: Self.json(c)) })
    }

    func closePicker() { picker?.close() }

    nonisolated func contactPicker(_ picker: CNContactPicker, didSelect contact: CNContact) {
        MainActor.assumeIsolated { picked(contact) }
    }

    nonisolated func contactPickerDidClose(_ picker: CNContactPicker) {
        MainActor.assumeIsolated { picked(nil) }
    }

    // MARK: The module

    /// CNContactStoreDidChange, once someone waits for it with access.
    private lazy var feed = AsukaContactKit.feed(access: { Self.access() })

    func methods() -> [String: AsukaModuleMethod] {
        var m: [String: AsukaModuleMethod] = [
            "request": { [unowned self] _, reply in
                if Self.status() != 0 {
                    reply(.success(Data([Self.access()])))
                    return
                }
                self.request { reply(.success(Data([Self.access()]))) }
            },
            "pick": { [unowned self] _, reply in
                if let p = self.picking { // one at a time
                    self.picking = nil
                    p(.success(Data()))
                }
                if self.picker == nil {
                    let p = CNContactPicker()
                    p.delegate = self
                    self.picker = p
                }
                self.picking = reply
                let v = AsukaRuntime.shared.keyWin.content
                // From the top of the window, hanging down (the content is
                // flipped: its max y edge is below).
                self.picker?.showRelative(to: CGRect(x: v.bounds.width / 2, y: 0, width: 1, height: 1), of: v, preferredEdge: .maxY)
            },
            "add": { [unowned self] args, reply in
                guard let json = AsukaModules2Kit.object(args) else { reply(.failure(AsukaModuleError("contacts.add: bad arguments"))); return }
                let o = Args(json)
                let (title, info) = Self.alertText(o)
                AsukaModules2Kit.confirm(title, info, asukaWord("addToContacts")) { [weak self] ok in
                    guard ok else { reply(.success(Data([0]))); return }
                    self?.save(o, reply)
                }
            },
        ]
        m.merge(AsukaContactKit.methods({ [unowned self] in self.store }, access: { Self.access() }, feed: feed)) { a, _ in a }
        return m
    }
}
