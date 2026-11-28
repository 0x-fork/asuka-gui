// ContactsStore.swift (the same file in platform/ios and platform/macos):
// platform/contacts' Contacts framework, which iOS and the Mac share:
// contacts as the wire has them, and the methods that read and write the
// store without a form: "list", "contact", "create", "update", "delete",
// "image", "setImage", "nextChange" and "stop". The hosts' Contacts.swift
// adds "request", "pick" and "add" (iOS's screens, the Mac's picker and
// alert).
//
// A contact's note needs Apple's entitlement for it
// (com.apple.developer.contacts.notes): without it a fetch that asks for
// the note fails, so the first fetch tries it and, failing, the rest go
// without; it's written only once a fetch read one.
// The Mac's host (no AsukaOps module), or iOS's with platform/contacts; not
// the iOS host's package built for the Mac (swift test).
#if canImport(Contacts) && ((canImport(UIKit) && ASUKA_CONTACTS) || !canImport(AsukaOps))
@preconcurrency import Contacts
import Foundation

enum AsukaContactKit {
    // MARK: Notes

    private static let lock = NSLock()
    nonisolated(unsafe) private static var notesAllowed: Bool?

    /// Whether the app may read and write notes: nil until a fetch says.
    static var notes: Bool? {
        get { lock.lock(); defer { lock.unlock() }; return notesAllowed }
        set { lock.lock(); notesAllowed = newValue; lock.unlock() }
    }

    /// The keys a contact is fetched with (note: with its note).
    static func keys(note: Bool) -> [CNKeyDescriptor] {
        var k: [CNKeyDescriptor] = [CNContactFormatter.descriptorForRequiredKeys(for: .fullName)]
        k += [CNContactGivenNameKey, CNContactMiddleNameKey, CNContactFamilyNameKey, CNContactNicknameKey,
              CNContactOrganizationNameKey, CNContactJobTitleKey, CNContactPhoneNumbersKey, CNContactEmailAddressesKey,
              CNContactPostalAddressesKey, CNContactBirthdayKey, CNContactImageDataAvailableKey].map { $0 as CNKeyDescriptor }
        if note { k.append(CNContactNoteKey as CNKeyDescriptor) }
        return k
    }

    /// Runs a fetch with the keys, the note's too while it may be read:
    /// failing with it the first time, again without it (and never with
    /// it after). got says how many contacts it read.
    static func fetching<T>(_ body: ([CNKeyDescriptor]) throws -> (T, Int)) throws -> T {
        let n = notes
        if n == false { return try body(keys(note: false)).0 }
        do {
            let (v, got) = try body(keys(note: true))
            if n == nil && got > 0 { notes = true }
            return v
        } catch let e as CNError where e.code == .recordDoesNotExist {
            throw e
        } catch {
            guard n == nil else { throw error }
            notes = false
            return try body(keys(note: false)).0
        }
    }

    // MARK: Contacts as JSON

    static func label(_ l: String?) -> String { l.map { CNLabeledValue<NSString>.localizedString(forLabel: $0) } ?? "" }

    /// A birthday as the wire has it: YYYY-MM-DD, or --MM-DD without a
    /// year; "" without a month or day.
    static func birthday(_ year: Int?, _ month: Int?, _ day: Int?) -> String {
        let undefined = NSDateComponentUndefined
        guard let month, let day, month != undefined, day != undefined, month > 0, day > 0 else { return "" }
        var y = "-"
        if let year, year != undefined, year > 0 { y = String(format: "%04d", year) }
        return y + String(format: "-%02d-%02d", month, day)
    }

    /// Reads YYYY-MM-DD or --MM-DD.
    static func parseBirthday(_ s: String) -> (year: Int, month: Int, day: Int)? {
        let p = s.split(separator: "-", omittingEmptySubsequences: false).map { Int($0) ?? 0 }
        var y = 0, m = 0, d = 0
        switch p.count {
        case 3: (y, m, d) = (p[0], p[1], p[2])
        case 4: (m, d) = (p[2], p[3]) // --MM-DD
        default: return nil
        }
        return m > 0 && d > 0 ? (y, m, d) : nil
    }

    /// A contact as the wire's JSON (the keys it doesn't have empty).
    static func json(_ c: CNContact) -> [String: Any] {
        func has(_ k: String) -> Bool { c.isKeyAvailable(k) }
        func s(_ k: String, _ v: @autoclosure () -> String) -> String { has(k) ? v() : "" }
        var bday = ""
        if has(CNContactBirthdayKey), let b = c.birthday { bday = birthday(b.year, b.month, b.day) }
        let addresses: [[String: Any]] = has(CNContactPostalAddressesKey) ? c.postalAddresses.map { a in
            let p = a.value
            return ["label": label(a.label), "street": p.street, "city": p.city, "region": p.state, "postalCode": p.postalCode, "country": p.country]
        } : []
        return [
            "id": c.identifier,
            "name": CNContactFormatter.string(from: c, style: .fullName) ?? (has(CNContactOrganizationNameKey) ? c.organizationName : ""),
            "givenName": s(CNContactGivenNameKey, c.givenName),
            "middleName": s(CNContactMiddleNameKey, c.middleName),
            "familyName": s(CNContactFamilyNameKey, c.familyName),
            "nickname": s(CNContactNicknameKey, c.nickname),
            "organization": s(CNContactOrganizationNameKey, c.organizationName),
            "jobTitle": s(CNContactJobTitleKey, c.jobTitle),
            "phones": has(CNContactPhoneNumbersKey) ? c.phoneNumbers.map { ["label": label($0.label), "value": $0.value.stringValue] } : [],
            "emails": has(CNContactEmailAddressesKey) ? c.emailAddresses.map { ["label": label($0.label), "value": $0.value as String] } : [],
            "addresses": addresses,
            "birthday": bday,
            "note": s(CNContactNoteKey, c.note),
            "hasImage": has(CNContactImageDataAvailableKey) && c.imageDataAvailable,
        ]
    }

    // MARK: Writing a contact

    static let phoneLabels = [CNLabelPhoneNumberMobile, CNLabelPhoneNumberiPhone, CNLabelPhoneNumberMain, CNLabelPhoneNumberHomeFax,
                              CNLabelPhoneNumberWorkFax, CNLabelPhoneNumberOtherFax, CNLabelPhoneNumberPager, CNLabelHome, CNLabelWork,
                              CNLabelSchool, CNLabelOther]
    static let otherLabels = [CNLabelHome, CNLabelWork, CNLabelSchool, CNLabelOther]
    /// The labels the other platforms say ("mobile", "work fax"): Apple's.
    static let words: [String: String] = [
        "mobile": CNLabelPhoneNumberMobile, "cell": CNLabelPhoneNumberMobile, "iphone": CNLabelPhoneNumberiPhone,
        "main": CNLabelPhoneNumberMain, "home fax": CNLabelPhoneNumberHomeFax, "work fax": CNLabelPhoneNumberWorkFax,
        "fax": CNLabelPhoneNumberOtherFax, "other fax": CNLabelPhoneNumberOtherFax, "pager": CNLabelPhoneNumberPager,
        "home": CNLabelHome, "work": CNLabelWork, "school": CNLabelSchool, "other": CNLabelOther,
    ]

    /// A label as Apple keeps it: one of its own (by its word, or as this
    /// language says it), else the label itself; "" the kind's usual.
    static func labelID(_ s: String, phone: Bool, empty: String) -> String {
        guard !s.isEmpty else { return empty }
        let known = phone ? phoneLabels : otherLabels
        if let id = words[s.lowercased()], known.contains(id) { return id }
        for id in known where label(id).caseInsensitiveCompare(s) == .orderedSame { return id }
        return s
    }

    /// Sets c's fields from the wire's JSON. fallback: an only name, with
    /// no given or family name, is the given name (a new contact's).
    static func fill(_ c: CNMutableContact, _ o: [String: Any], fallback: Bool, note: Bool) {
        func s(_ k: String) -> String { o[k] as? String ?? "" }
        func items(_ k: String) -> [(String, String)] { (o[k] as? [[String: Any]] ?? []).map { ($0["label"] as? String ?? "", $0["value"] as? String ?? "") } }
        var given = s("givenName")
        if fallback && given.isEmpty && s("familyName").isEmpty && s("middleName").isEmpty { given = s("name") }
        c.givenName = given
        c.middleName = s("middleName")
        c.familyName = s("familyName")
        c.nickname = s("nickname")
        c.organizationName = s("organization")
        c.jobTitle = s("jobTitle")
        c.phoneNumbers = items("phones").map { CNLabeledValue(label: labelID($0.0, phone: true, empty: CNLabelPhoneNumberMobile), value: CNPhoneNumber(stringValue: $0.1)) }
        c.emailAddresses = items("emails").map { CNLabeledValue(label: labelID($0.0, phone: false, empty: CNLabelHome), value: $0.1 as NSString) }
        c.postalAddresses = (o["addresses"] as? [[String: Any]] ?? []).map { a in
            func v(_ k: String) -> String { a[k] as? String ?? "" }
            let p = CNMutablePostalAddress()
            p.street = v("street")
            p.city = v("city")
            p.state = v("region")
            p.postalCode = v("postalCode")
            p.country = v("country")
            return CNLabeledValue(label: labelID(v("label"), phone: false, empty: CNLabelHome), value: p.copy() as! CNPostalAddress)
        }
        if let b = parseBirthday(s("birthday")) {
            var dc = DateComponents()
            if b.year > 0 { dc.year = b.year }
            dc.month = b.month
            dc.day = b.day
            c.birthday = dc
        } else {
            c.birthday = nil
        }
        if note { c.note = s("note") }
    }

    /// A new contact of the wire's JSON.
    static func build(_ o: [String: Any]) -> CNMutableContact {
        let c = CNMutableContact()
        fill(c, o, fallback: true, note: notes == true)
        return c
    }

    static let noContact = AsukaModuleError("no such contact")

    static func unified(_ s: CNContactStore, _ id: String, _ keys: [CNKeyDescriptor]) throws -> CNContact {
        do {
            return try s.unifiedContact(withIdentifier: id, keysToFetch: keys)
        } catch let e as CNError where e.code == .recordDoesNotExist {
            throw noContact
        }
    }

    // MARK: The store's calls (a worker's)

    /// The contacts whose name has name ("": all), at most limit (0: all).
    static func list(_ s: CNContactStore, _ name: String, _ limit: Int) throws -> [[String: Any]] {
        try fetching { keys in
            let req = CNContactFetchRequest(keysToFetch: keys)
            req.sortOrder = .userDefault
            if !name.isEmpty { req.predicate = CNContact.predicateForContacts(matchingName: name) }
            var out: [[String: Any]] = []
            try s.enumerateContacts(with: req) { c, stop in
                out.append(json(c))
                if limit > 0 && out.count >= limit { stop.pointee = true }
            }
            return (out, out.count)
        }
    }

    static func contact(_ s: CNContactStore, _ id: String) throws -> Data {
        do {
            let c: CNContact = try fetching { keys in (try unified(s, id, keys), 1) }
            return try JSONSerialization.data(withJSONObject: json(c))
        } catch let e as AsukaModuleError where e.message == noContact.message {
            return Data()
        }
    }

    static func create(_ s: CNContactStore, _ o: [String: Any]) throws -> String {
        let c = build(o)
        let req = CNSaveRequest()
        req.add(c, toContainerWithIdentifier: nil)
        try s.execute(req)
        return c.identifier
    }

    static func update(_ s: CNContactStore, _ o: [String: Any]) throws {
        let id = o["id"] as? String ?? ""
        // The note's written only as read: fetched with it if it may be.
        let note = notes == true
        let found = try unified(s, id, keys(note: note))
        guard let c = found.mutableCopy() as? CNMutableContact else { throw noContact }
        fill(c, o, fallback: false, note: note)
        let req = CNSaveRequest()
        req.update(c)
        try s.execute(req)
    }

    static func delete(_ s: CNContactStore, _ id: String) throws {
        let found = try unified(s, id, [CNContactIdentifierKey as CNKeyDescriptor])
        guard let c = found.mutableCopy() as? CNMutableContact else { throw noContact }
        let req = CNSaveRequest()
        req.delete(c)
        try s.execute(req)
    }

    /// The folder of the pictures image writes: the caches' contacts.
    static func imageDir() throws -> URL {
        let base = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first ?? URL(fileURLWithPath: NSTemporaryDirectory())
        var app = Bundle.main.bundleIdentifier ?? ""
        if app.isEmpty { app = "asuka" }
        let dir = base.appendingPathComponent(app, isDirectory: true).appendingPathComponent("contacts", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir
    }

    /// The contact's picture (its thumbnail) as a file: its path, "" if
    /// it has none.
    static func image(_ s: CNContactStore, _ id: String, thumbnail: Bool) throws -> String {
        let c = try unified(s, id, [CNContactImageDataKey, CNContactThumbnailImageDataKey].map { $0 as CNKeyDescriptor })
        guard let data = thumbnail ? c.thumbnailImageData ?? c.imageData : c.imageData ?? c.thumbnailImageData else { return "" }
        let png = data.starts(with: [0x89, 0x50, 0x4e, 0x47])
        let safe = String(id.map { $0.isLetter || $0.isNumber ? $0 : "_" })
        let url = try imageDir().appendingPathComponent(safe + (thumbnail ? "-thumb" : "") + (png ? ".png" : ".jpg"))
        try data.write(to: url, options: .atomic)
        return url.path
    }

    static func setImage(_ s: CNContactStore, _ id: String, _ path: String) throws {
        let found = try unified(s, id, [CNContactImageDataKey as CNKeyDescriptor])
        guard let c = found.mutableCopy() as? CNMutableContact else { throw noContact }
        if path.isEmpty {
            c.imageData = nil
        } else {
            let p = path.hasPrefix("file://") ? (URL(string: path)?.path ?? path) : path
            c.imageData = try Data(contentsOf: URL(fileURLWithPath: p))
        }
        let req = CNSaveRequest()
        req.update(c)
        try s.execute(req)
    }

    // MARK: The methods

    /// The methods both hosts have, over store, with access answering
    /// platform/contacts' Access (on the main thread). The store's calls
    /// run on a worker.
    @MainActor static func methods(_ store: @escaping () -> CNContactStore, access: @escaping () -> UInt8, feed: AsukaChangeFeed) -> [String: AsukaModuleMethod] {
        func run(_ args: Data, _ reply: @escaping (Result<Data, Error>) -> Void, _ work: @escaping (CNContactStore, [String: Any]) throws -> Data) {
            guard access() >= 2 else { reply(.failure(AsukaModuleError("not allowed"))); return }
            let s = store()
            let o = (try? JSONSerialization.jsonObject(with: args)) as? [String: Any] ?? [:]
            DispatchQueue.global(qos: .userInitiated).async {
                let r = Result { try work(s, o) }.mapError { e -> Error in e is AsukaModuleError ? e : AsukaModuleError((e as NSError).localizedDescription) }
                DispatchQueue.main.async { reply(r) }
            }
        }
        func id(_ o: [String: Any]) -> String { o["id"] as? String ?? "" }
        var m: [String: AsukaModuleMethod] = [
            "list": { args, reply in
                run(args, reply) { s, o in try JSONSerialization.data(withJSONObject: list(s, o["name"] as? String ?? "", o["limit"] as? Int ?? 0)) }
            },
            "contact": { args, reply in run(args, reply) { s, o in try contact(s, id(o)) } },
            "create": { args, reply in run(args, reply) { s, o in Data(try create(s, o).utf8) } },
            "update": { args, reply in run(args, reply) { s, o in try update(s, o); return Data() } },
            "delete": { args, reply in run(args, reply) { s, o in try delete(s, id(o)); return Data() } },
            "image": { args, reply in run(args, reply) { s, o in Data(try image(s, id(o), thumbnail: o["thumbnail"] as? Bool ?? true).utf8) } },
            "setImage": { args, reply in run(args, reply) { s, o in try setImage(s, id(o), o["path"] as? String ?? ""); return Data() } },
        ]
        m.merge(feed.methods()) { a, _ in a }
        return m
    }

    /// The feed of CNContactStoreDidChange: watched once the app may read
    /// the contacts.
    @MainActor static func feed(access: @escaping () -> UInt8) -> AsukaChangeFeed {
        AsukaChangeFeed { feed in
            guard access() >= 2 else { return false }
            NotificationCenter.default.addObserver(forName: .CNContactStoreDidChange, object: nil, queue: .main) { [weak feed] _ in
                MainActor.assumeIsolated { feed?.changed() }
            }
            return true
        }
    }
}
#endif
