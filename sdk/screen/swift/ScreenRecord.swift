// platform/screen's windows and recordings on iOS and the Mac.
//
// The Mac: the windows are the window server's list
// (CGWindowListCopyWindowInfo, front to back: layer 0, on screen), named
// once Screen Recording is allowed. A window's picture is
// ScreenCaptureKit's on macOS 14 and later (SCScreenshotManager, the
// window alone, without its shadow), CGWindowListCreateImage before; one
// the user picks is SCContentSharingPicker's (macOS 14). A recording is an
// SCStream of the display or the window (macOS 12.3 and later), its
// frames written as they come by AVAssetWriter, H.264 in an MPEG-4 file;
// the window closing or the system's Stop ends it as stopRecording does.
//
// iOS and Apple TV: no windows but the app's; a recording is ReplayKit's
// (RPScreenRecorder: the app's own screen, the system asking the user
// first), written to a movie as it stops.
import Foundation
import Asuka
#if canImport(UIKit)
import UIKit
import ReplayKit
#else
import AppKit
import AVFoundation
import CoreMedia
@_weakLinked import ScreenCaptureKit
#endif

extension SystemScreens {
    func windows() async throws -> [Window] {
        #if canImport(UIKit)
        return [] // the app's one window
        #else
        try Self.allowed()
        return Self.listWindows()
        #endif
    }

    func captureWindow(window: String) async throws -> String {
        #if canImport(UIKit)
        // The app's own window is the one there is.
        guard window.isEmpty else { throw CaptureError.notAvailable }
        let image = try await MainActor.run { try Self.drawWindow("") }
        #else
        let image = try await Self.shootWindow(window)
        #endif
        return try Self.save(image)
    }

    func record(window: Bool, id: String, maxDuration: TimeInterval, cursor: Bool) async throws -> String {
        try await ScreenRecording.record(window: window, id: id, maxDuration: maxDuration, cursor: cursor)
    }

    @MainActor func stopRecording() throws { ScreenRecording.current?.gate.open() }
}

/// Opens once, from any thread: what a recording waits on (stopRecording,
/// maxDuration, its task cancelled, its source gone).
final class Gate: @unchecked Sendable {
    private let lock = NSLock()
    private var opened = false
    private var waiting: CheckedContinuation<Void, Never>?

    func open() {
        lock.lock()
        opened = true
        let w = waiting
        waiting = nil
        lock.unlock()
        w?.resume()
    }

    func wait() async {
        await withCheckedContinuation { (c: CheckedContinuation<Void, Never>) in
            lock.lock()
            if opened {
                lock.unlock()
                c.resume()
                return
            }
            waiting = c
            lock.unlock()
        }
    }
}

/// A count kept from any thread: the frames a recording has written.
final class Counter: @unchecked Sendable {
    private let lock = NSLock()
    private var n = 0

    var value: Int {
        lock.lock()
        defer { lock.unlock() }
        return n
    }

    func add() {
        lock.lock()
        n += 1
        lock.unlock()
    }
}

/// The recording under way: one at a time.
@MainActor final class ScreenRecording {
    static var current: ScreenRecording?
    let gate = Gate()
    let frames = Counter()

    /// Records until stopped (stopRecording, maxDuration, the source gone)
    /// or cancelled (its file deleted): the movie's path.
    nonisolated static func record(window: Bool, id: String, maxDuration: TimeInterval, cursor: Bool) async throws -> String {
        let r: ScreenRecording = try await MainActor.run {
            if current != nil { throw CaptureError.busy }
            let r = ScreenRecording()
            current = r
            return r
        }
        defer { Task { @MainActor in if current === r { current = nil } } }
        #if canImport(UIKit)
        return try await r.replayKit(maxDuration)
        #else
        guard #available(macOS 12.3, *) else { throw CaptureError.notAvailable }
        return try await r.stream(window: window, id: id, maxDuration: maxDuration, cursor: cursor)
        #endif
    }

    /// Waits for the gate (stopRecording, the source gone), maxDuration
    /// or the task's cancel: whether it was cancelled.
    nonisolated func until(_ maxDuration: TimeInterval) async -> Bool {
        let g = gate
        let timer = maxDuration > 0 ? Task {
            try? await Task.sleep(nanoseconds: UInt64(maxDuration * 1_000_000_000))
            g.open()
        } : nil
        await withTaskCancellationHandler { await g.wait() } onCancel: { g.open() }
        timer?.cancel()
        return Task.isCancelled
    }

    #if canImport(UIKit)
    /// ReplayKit's recording of the app's screen.
    nonisolated func replayKit(_ maxDuration: TimeInterval) async throws -> String {
        let recorder = RPScreenRecorder.shared()
        let watch = await MainActor.run { () -> StopWatch in
            let w = StopWatch(gate)
            recorder.delegate = w
            return w
        }
        defer { Task { @MainActor in if recorder.delegate === watch { recorder.delegate = nil } } }
        guard recorder.isAvailable else { throw CaptureError.notAvailable }
        do {
            try await recorder.startRecording()
        } catch let e as NSError where e.domain == RPRecordingErrorDomain {
            throw e.code == RPRecordingErrorCode.userDeclined.rawValue ? CaptureError.notAllowed : CaptureError.notAvailable
        }
        let cancelled = await until(maxDuration)
        let url = try SystemScreens.newFile("recording", "mp4")
        do {
            try await recorder.stopRecording(withOutput: url)
        } catch {
            try? FileManager.default.removeItem(at: url)
            if cancelled { throw CancellationError() }
            throw error
        }
        if cancelled {
            try? FileManager.default.removeItem(at: url)
            throw CancellationError()
        }
        // The simulator's ReplayKit records nothing: no movie is written.
        guard FileManager.default.fileExists(atPath: url.path) else { throw CaptureError.notAvailable }
        return url.path
    }
    #endif
}

#if canImport(UIKit)
/// Opens the gate as the system stops the recording (Control Center's
/// Stop, a call).
final class StopWatch: NSObject, RPScreenRecorderDelegate {
    let gate: Gate
    init(_ gate: Gate) { self.gate = gate }
    func screenRecorder(_ screenRecorder: RPScreenRecorder, didStopRecordingWith previewViewController: RPPreviewViewController?, error: Error?) { gate.open() }
}
#else

extension SystemScreens {
    /// The windows on screen, front to back: those of layer 0 (not the
    /// menu bar's, the Dock's, a menu's), visible, with a title or an app.
    static func listWindows() -> [Window] {
        let opts: CGWindowListOption = [.optionOnScreenOnly, .excludeDesktopElements]
        guard let info = CGWindowListCopyWindowInfo(opts, kCGNullWindowID) as? [[String: Any]] else { return [] }
        var out: [Window] = []
        for w in info {
            guard (w[kCGWindowLayer as String] as? Int) == 0,
                  let n = w[kCGWindowNumber as String] as? NSNumber,
                  let b = w[kCGWindowBounds as String] as? NSDictionary,
                  let r = CGRect(dictionaryRepresentation: b), r.width >= 1, r.height >= 1 else { continue }
            if let a = w[kCGWindowAlpha as String] as? Double, a <= 0 { continue }
            let title = w[kCGWindowName as String] as? String ?? ""
            let app = w[kCGWindowOwnerName as String] as? String ?? ""
            if title.isEmpty && app.isEmpty { continue }
            // CoreGraphics' global coordinates are Asuka's: points from
            // the primary display's top left, y down.
            out.append(Window(id: String(n.uint32Value), title: title, app: app, bounds: Rect(x: r.minX, y: r.minY, width: r.width, height: r.height)))
        }
        return out
    }

    /// The window's picture (its CGWindowID; "": one the user picks).
    static func shootWindow(_ id: String) async throws -> CGImage {
        try allowed()
        if id.isEmpty {
            guard #available(macOS 14, *) else { throw CaptureError.notAvailable }
            return try await screenshot(Picker.pick(window: true))
        }
        guard let wid = UInt32(id) else { throw CaptureError.notAvailable }
        if #available(macOS 14, *) {
            let content = try await shareable(onScreenOnly: false)
            guard let w = content.windows.first(where: { $0.windowID == wid }) else { throw CaptureError.notAvailable }
            return try await screenshot(SCContentFilter(desktopIndependentWindow: w))
        }
        guard listWindowIDs().contains(wid), let image = legacyWindowImage(wid) else { throw CaptureError.notAvailable }
        return image
    }

    /// The window server's windows, on screen or not.
    static func listWindowIDs() -> Set<UInt32> {
        guard let info = CGWindowListCopyWindowInfo([.optionAll], kCGNullWindowID) as? [[String: Any]] else { return [] }
        return Set(info.compactMap { ($0[kCGWindowNumber as String] as? NSNumber)?.uint32Value })
    }

    /// What can be captured, Screen Recording's refusal as notAllowed.
    @available(macOS 12.3, *)
    static func shareable(onScreenOnly: Bool) async throws -> SCShareableContent {
        do {
            return try await SCShareableContent.excludingDesktopWindows(true, onScreenWindowsOnly: onScreenOnly)
        } catch let e as NSError where e.domain == SCStreamErrorDomain && e.code == SCStreamError.Code.userDeclined.rawValue {
            throw CaptureError.notAllowed
        }
    }

    /// The filter's picture at its pixels, without the pointer (as the
    /// system's screenshots) or a window's shadow.
    @available(macOS 14, *)
    static func screenshot(_ filter: SCContentFilter) async throws -> CGImage {
        let config = SCStreamConfiguration()
        let scale = CGFloat(filter.pointPixelScale)
        config.width = max(1, Int((filter.contentRect.width * scale).rounded()))
        config.height = max(1, Int((filter.contentRect.height * scale).rounded()))
        config.captureResolution = .best
        config.showsCursor = false
        config.ignoreShadowsSingleWindow = true
        do {
            return try await SCScreenshotManager.captureImage(contentFilter: filter, configuration: config)
        } catch let e as NSError where e.domain == SCStreamErrorDomain && e.code == SCStreamError.Code.userDeclined.rawValue {
            throw CaptureError.notAllowed
        }
    }

    /// CGWindowListCreateImage of one window, at its pixels without its
    /// frame's shadow: macOS 11 to 13's way, found at run time, since
    /// newer SDKs leave it out.
    static func legacyWindowImage(_ id: CGWindowID) -> CGImage? {
        typealias Create = @convention(c) (CGRect, UInt32, CGWindowID, UInt32) -> Unmanaged<CGImage>?
        guard let f = dlsym(UnsafeMutableRawPointer(bitPattern: -2), "CGWindowListCreateImage") else { return nil } // RTLD_DEFAULT
        let options = CGWindowListOption.optionIncludingWindow.rawValue
        let image = CGWindowImageOption([.boundsIgnoreFraming, .bestResolution]).rawValue
        return unsafeBitCast(f, to: Create.self)(.null, options, id, image)?.takeRetainedValue()
    }
}

/// SCContentSharingPicker: the system's picker of a window or a display,
/// once (macOS 14). Cancelled: CaptureError.notAllowed.
@available(macOS 14, *)
final class Picker: NSObject, SCContentSharingPickerObserver, @unchecked Sendable {
    private let lock = NSLock()
    private var answer: CheckedContinuation<SCContentFilter, Error>?

    static func pick(window: Bool) async throws -> SCContentFilter {
        let p = Picker()
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { (c: CheckedContinuation<SCContentFilter, Error>) in
                p.lock.lock()
                p.answer = c
                p.lock.unlock()
                DispatchQueue.main.async {
                    let picker = SCContentSharingPicker.shared
                    var config = SCContentSharingPickerConfiguration()
                    config.allowedPickerModes = window ? [.singleWindow] : [.singleDisplay]
                    picker.defaultConfiguration = config
                    picker.add(p)
                    picker.isActive = true
                    picker.present(using: window ? .window : .display)
                }
            }
        } onCancel: {
            p.done(.failure(CancellationError()))
        }
    }

    private func done(_ r: Result<SCContentFilter, Error>) {
        lock.lock()
        let c = answer
        answer = nil
        lock.unlock()
        guard let c else { return }
        DispatchQueue.main.async {
            let picker = SCContentSharingPicker.shared
            picker.remove(self)
            picker.isActive = false
        }
        c.resume(with: r)
    }

    func contentSharingPicker(_ picker: SCContentSharingPicker, didCancelFor stream: SCStream?) { done(.failure(CaptureError.notAllowed)) }
    func contentSharingPicker(_ picker: SCContentSharingPicker, didUpdateWith filter: SCContentFilter, for stream: SCStream?) { done(.success(filter)) }
    func contentSharingPickerStartDidFailWithError(_ error: Error) { done(.failure(error)) }
}

extension ScreenRecording {
    /// An SCStream of the display (its id; "": the main one) or the window
    /// (its id; "": one the user picks), written as it comes.
    @available(macOS 12.3, *)
    nonisolated func stream(window: Bool, id: String, maxDuration: TimeInterval, cursor: Bool) async throws -> String {
        try SystemScreens.allowed()
        let (filter, points, scale) = try await Self.source(window: window, id: id)
        // H.264's sizes are even.
        let width = max(2, Int((points.width * scale).rounded()) & ~1), height = max(2, Int((points.height * scale).rounded()) & ~1)
        let config = SCStreamConfiguration()
        config.width = width
        config.height = height
        config.minimumFrameInterval = CMTime(value: 1, timescale: 60)
        config.showsCursor = cursor
        config.pixelFormat = kCVPixelFormatType_32BGRA
        config.queueDepth = 6
        let url = try SystemScreens.newFile("recording", "mp4")
        let w = try StreamWriter(url: url, width: width, height: height, gate: gate, frames: frames)
        let s = SCStream(filter: filter, configuration: config, delegate: w)
        do {
            try s.addStreamOutput(w, type: .screen, sampleHandlerQueue: w.queue)
            try await s.startCapture()
        } catch let e as NSError where e.domain == SCStreamErrorDomain && e.code == SCStreamError.Code.userDeclined.rawValue {
            w.discard()
            throw CaptureError.notAllowed
        } catch {
            w.discard()
            throw error
        }
        let cancelled = await until(maxDuration)
        let end = CMClockGetTime(CMClockGetHostTimeClock())
        if !w.sourceGone { try? await s.stopCapture() }
        if cancelled {
            w.discard()
            throw CancellationError()
        }
        try await w.finish(at: end)
        return url.path
    }

    /// The filter, size in points and pixels per point of what's recorded.
    @available(macOS 12.3, *)
    nonisolated static func source(window: Bool, id: String) async throws -> (SCContentFilter, CGSize, CGFloat) {
        if window && id.isEmpty {
            guard #available(macOS 14, *) else { throw CaptureError.notAvailable }
            let f = try await Picker.pick(window: true)
            return (f, f.contentRect.size, CGFloat(f.pointPixelScale))
        }
        let content = try await SystemScreens.shareable(onScreenOnly: !window)
        let f: SCContentFilter
        let size: CGSize
        if window {
            guard let wid = UInt32(id), let w = content.windows.first(where: { $0.windowID == wid }) else { throw CaptureError.notAvailable }
            f = SCContentFilter(desktopIndependentWindow: w)
            size = w.frame.size
        } else {
            let did = id.isEmpty ? CGMainDisplayID() : UInt32(id)
            guard let did, let d = content.displays.first(where: { $0.displayID == did }) else { throw CaptureError.notAvailable }
            f = SCContentFilter(display: d, excludingWindows: [])
            size = CGSize(width: d.width, height: d.height)
        }
        if #available(macOS 14, *) { return (f, f.contentRect.size, CGFloat(f.pointPixelScale)) }
        let scale = await MainActor.run { NSScreen.screens.map(\.backingScaleFactor).max() ?? 2 }
        return (f, size, scale)
    }
}

/// An SCStream's frames into an MPEG-4 file, on its own queue: complete
/// frames only, the movie starting at the first and ending when it's
/// stopped (a still screen sends none between).
@available(macOS 12.3, *)
final class StreamWriter: NSObject, SCStreamOutput, SCStreamDelegate, @unchecked Sendable {
    let queue = DispatchQueue(label: "asuka.screen.record")
    private let writer: AVAssetWriter
    private let input: AVAssetWriterInput
    private let gate: Gate
    private let frames: Counter
    private let url: URL
    private var started = false, last = CMTime.invalid // the queue's
    private let lock = NSLock()
    private var gone = false

    /// The stream stopped of itself: the window closed, the system's Stop.
    var sourceGone: Bool {
        lock.lock()
        defer { lock.unlock() }
        return gone
    }

    init(url: URL, width: Int, height: Int, gate: Gate, frames: Counter) throws {
        self.url = url
        self.gate = gate
        self.frames = frames
        writer = try AVAssetWriter(outputURL: url, fileType: .mp4)
        input = AVAssetWriterInput(mediaType: .video, outputSettings: [
            AVVideoCodecKey: AVVideoCodecType.h264,
            AVVideoWidthKey: width,
            AVVideoHeightKey: height,
        ])
        input.expectsMediaDataInRealTime = true
        guard writer.canAdd(input) else { throw CocoaError(.fileWriteUnknown, userInfo: [NSFilePathErrorKey: url.path]) }
        writer.add(input)
        super.init()
        guard writer.startWriting() else { throw writer.error ?? CocoaError(.fileWriteUnknown, userInfo: [NSFilePathErrorKey: url.path]) }
    }

    func stream(_ stream: SCStream, didOutputSampleBuffer sb: CMSampleBuffer, of type: SCStreamOutputType) {
        guard type == .screen, sb.isValid, CMSampleBufferGetImageBuffer(sb) != nil else { return }
        if let atts = CMSampleBufferGetSampleAttachmentsArray(sb, createIfNecessary: false) as? [[SCStreamFrameInfo: Any]],
           let raw = atts.first?[.status] as? Int, let status = SCFrameStatus(rawValue: raw), status != .complete { return }
        let t = sb.presentationTimeStamp
        if !started {
            writer.startSession(atSourceTime: t)
            started = true
        }
        last = t
        if input.isReadyForMoreMediaData, input.append(sb) { frames.add() }
    }

    func stream(_ stream: SCStream, didStopWithError error: Error) {
        lock.lock()
        gone = true
        lock.unlock()
        gate.open()
    }

    /// Ends the movie at end (host time; its last frame's, if later) and
    /// writes it out.
    func finish(at end: CMTime) async throws {
        let ok: Bool = queue.sync {
            guard started else { return false }
            input.markAsFinished()
            writer.endSession(atSourceTime: CMTimeMaximum(end, last))
            return true
        }
        guard ok else {
            discard()
            throw CaptureError.notAvailable // nothing was shown
        }
        await writer.finishWriting()
        if writer.status != .completed {
            try? FileManager.default.removeItem(at: url)
            throw writer.error ?? CocoaError(.fileWriteUnknown, userInfo: [NSFilePathErrorKey: url.path])
        }
    }

    /// Lets the movie go: its file deleted.
    func discard() {
        queue.sync {
            if writer.status == .writing { writer.cancelWriting() }
        }
        try? FileManager.default.removeItem(at: url)
    }
}
#endif
