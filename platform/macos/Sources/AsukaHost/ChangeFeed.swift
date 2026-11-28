// ChangeFeed.swift (the same file in platform/ios and platform/macos): a
// module's "nextChange", for a store whose changes the system tells
// without saying what (EventKit's, Contacts'): platform/calendar's and
// platform/contacts' changes().
// Where the host has modules: iOS (UIKit) and the Mac's (no AsukaOps
// module); not the iOS host's package built for the Mac (swift test).
#if canImport(UIKit) || !canImport(AsukaOps)
import Foundation

/// "nextChange" answers (empty) once what's watched changed: what came
/// while nobody waited is one change, answered at the next call. Its
/// watching starts on the first call that may (start answers whether it
/// did: without access it tries again at the next call); "stop" fails the
/// waiting calls with "stopped".
@MainActor final class AsukaChangeFeed {
    private let start: (AsukaChangeFeed) -> Bool
    private var started = false
    private var pending = false
    private var waiting: [(Result<Data, Error>) -> Void] = []

    init(start: @escaping (AsukaChangeFeed) -> Bool) { self.start = start }

    func next(_ reply: @escaping (Result<Data, Error>) -> Void) {
        if !started { started = start(self) }
        if pending {
            pending = false
            reply(.success(Data()))
            return
        }
        waiting.append(reply)
    }

    func stop() {
        let ws = waiting
        waiting = []
        for w in ws { w(.failure(AsukaModuleError("stopped"))) }
    }

    /// What's watched changed.
    func changed() {
        guard !waiting.isEmpty else {
            pending = true
            return
        }
        let ws = waiting
        waiting = []
        for w in ws { w(.success(Data())) }
    }

    /// The module's "nextChange" and "stop" methods.
    func methods() -> [String: AsukaModuleMethod] {
        [
            "nextChange": { [unowned self] _, reply in self.next(reply) },
            "stop": { [unowned self] args, reply in
                if String(decoding: args, as: UTF8.self) == "nextChange" { self.stop() }
                reply(.success(Data()))
            },
        ]
    }
}
#endif
