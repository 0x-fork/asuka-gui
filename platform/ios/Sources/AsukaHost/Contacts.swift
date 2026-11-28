#if canImport(UIKit) && ASUKA_CONTACTS // an app that calls platform/contacts (see the CLI's iosFeatures)
import UIKit
import Contacts
import ContactsUI

/// platform/contacts' module: "request" (u8 access: not asked, denied,
/// limited, full), "list" (JSON: name, limit) and "pick" answer contacts
/// as JSON; "add" (a contact's JSON) shows the new contact screen and
/// answers u8 saved. What reads and writes without a form, and
/// "nextChange", is ContactsStore.swift's (the Mac's too).
@MainActor final class AsukaContacts: NSObject, CNContactPickerDelegate, CNContactViewControllerDelegate {
    static let shared = AsukaContacts()
    private let store = CNContactStore()
    private var picking: ((Result<Data, Error>) -> Void)?
    private var adding: ((Result<Data, Error>) -> Void)?

    static func access() -> UInt8 {
        switch CNContactStore.authorizationStatus(for: .contacts) {
        case .authorized: return 3
        case .denied, .restricted: return 1
        case .notDetermined: return 0
        default: return 2 // limited (iOS 18)
        }
    }

    nonisolated static func json(_ c: CNContact) -> [String: Any] { AsukaContactKit.json(c) }

    /// CNContactStoreDidChange, once someone waits for it with access.
    private lazy var feed = AsukaContactKit.feed(access: { Self.access() })

    func methods(_ rt: AsukaRuntime) -> [String: AsukaModuleMethod] {
        var m: [String: AsukaModuleMethod] = [
            "request": { [unowned self] _, reply in
                guard CNContactStore.authorizationStatus(for: .contacts) == .notDetermined else { reply(.success(Data([Self.access()]))); return }
                self.store.requestAccess(for: .contacts) { _, _ in
                    DispatchQueue.main.async { reply(.success(Data([Self.access()]))) }
                }
            },
            "pick": { [unowned self, weak rt] _, reply in
                guard let top = rt?.topController else { reply(.failure(AsukaModuleError("no screen"))); return }
                let p = CNContactPickerViewController()
                p.delegate = self
                self.picking = reply
                top.present(p, animated: true)
            },
            "add": { [unowned self, weak rt] args, reply in
                guard let top = rt?.topController else { reply(.failure(AsukaModuleError("no screen"))); return }
                let o = (try? JSONSerialization.jsonObject(with: args)) as? [String: Any] ?? [:]
                let c = AsukaContactKit.build(o)
                let vc = CNContactViewController(forNewContact: c)
                vc.contactStore = self.store
                vc.delegate = self
                self.adding = reply
                top.present(UINavigationController(rootViewController: vc), animated: true)
            },
        ]
        m.merge(AsukaContactKit.methods({ [unowned self] in self.store }, access: { Self.access() }, feed: feed)) { a, _ in a }
        return m
    }

    nonisolated func contactPicker(_ picker: CNContactPickerViewController, didSelect contact: CNContact) {
        let d = (try? JSONSerialization.data(withJSONObject: Self.json(contact))) ?? Data()
        MainActor.assumeIsolated {
            picking?(.success(d))
            picking = nil
        }
    }

    nonisolated func contactPickerDidCancel(_ picker: CNContactPickerViewController) {
        MainActor.assumeIsolated {
            picking?(.success(Data()))
            picking = nil
        }
    }

    nonisolated func contactViewController(_ vc: CNContactViewController, didCompleteWith contact: CNContact?) {
        MainActor.assumeIsolated {
            vc.dismiss(animated: true)
            adding?(.success(Data([contact == nil ? 0 : 1])))
            adding = nil
        }
    }
}
#endif
