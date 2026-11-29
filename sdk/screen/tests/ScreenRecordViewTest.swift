// platform/screen's windows, a window's picture and recordings, on a Mac
// and the iOS simulator (platform/macos' TestStdSwiftViews). On a Mac
// that allows this process Screen Recording (a terminal that has it; the
// test never asks, which would show the system's prompt): a window of the
// test's own, one color, is in windows() with its title, its app and its
// bounds; captureWindow takes its picture at its pixels (its color, even
// under another window); record and recordWindow write H.264 movies of
// the display's and the window's size, ended by maxDuration or
// stopRecording; a second recording while one's under way is
// CaptureError.busy, and one cancelled deletes its file. Without the
// permission those are skipped. Everywhere: a window that isn't there is
// notAvailable, and on iOS there are no windows but the app's.
import Foundation
import AVFoundation
import CoreGraphics
#if os(macOS)
import AppKit
#else
import UIKit
#endif

var failures = 0

func check(_ ok: Bool, _ what: @autoclosure () -> String, line: Int = #line) {
    if !ok {
        print("ScreenRecordViewTest.swift:\(line): \(what())")
        failures += 1
    }
}

func isNotAvailable(_ e: Error) -> Bool { if case CaptureError.notAvailable = e { return true } else { return false } }

@main struct ScreenRecordViewTest {
    static func main() async {
        let s = SystemScreens()
        do {
            _ = try await s.captureWindow(window: "4294967295")
            check(false, "a window that isn't there captured")
        } catch {
            check(isNotAvailable(error), "a window that isn't there: \(error)")
        }
        #if os(macOS)
        if CGPreflightScreenCaptureAccess() {
            await mac(s)
        } else {
            print("skipped: this process may not record the screen (System Settings › Privacy & Security › Screen Recording)")
        }
        #else
        do {
            let ws = try await s.windows()
            check(ws.isEmpty, "iOS lists windows: \(ws)")
        } catch {
            check(false, "windows: \(error)")
        }
        #endif
        print(failures == 0 ? "ok" : "FAIL")
        exit(failures == 0 ? 0 : 1)
    }

    #if os(macOS)
    /// The video track's size and the movie's length.
    static func movie(_ path: String) async -> (CGSize, Double)? {
        let asset = AVURLAsset(url: URL(fileURLWithPath: path))
        guard let tracks = try? await asset.loadTracks(withMediaType: .video), let t = tracks.first,
              let size = try? await t.load(.naturalSize), let d = try? await asset.load(.duration) else { return nil }
        return (size, d.seconds)
    }

    /// Waits until f holds, or fails after many tries (never on the time
    /// it takes).
    static func until(_ what: String, _ f: () async -> Bool) async -> Bool {
        for _ in 0..<500 {
            if await f() { return true }
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        check(false, "never: \(what)")
        return false
    }

    static func mac(_ s: SystemScreens) async {
        let title = "asuka-screen-test-\(getpid())"
        let win: NSWindow = await MainActor.run {
            let app = NSApplication.shared
            app.setActivationPolicy(.accessory)
            let w = NSWindow(contentRect: NSRect(x: 200, y: 200, width: 320, height: 200), styleMask: [.titled], backing: .buffered, defer: false)
            w.title = title
            w.backgroundColor = NSColor(srgbRed: 1, green: 0, blue: 1, alpha: 1)
            w.isReleasedWhenClosed = false
            w.orderFrontRegardless()
            return w
        }
        defer { Task { @MainActor in win.close() } }

        // Listed, front to back, with its title, its app and where it is.
        var found: Window?
        _ = await until("the window listed") {
            found = (try? await s.windows())?.first { $0.title == title }
            return found != nil
        }
        guard let w = found else { return }
        let me = ProcessInfo.processInfo.processName
        check(w.app == me, "its app: \(w.app), want \(me)")
        // The window server's frame, within a few points of AppKit's (its
        // corners' and edges' insets differ by release).
        check(abs(w.bounds.width - 320) <= 8 && w.bounds.height >= 200 && w.bounds.height <= 240, "its bounds: \(w.bounds)")
        let number = await MainActor.run { win.windowNumber }
        check(w.id == String(number), "its id \(w.id), its number \(number)")

        // Its picture: its pixels, its color.
        do {
            let path = try await s.captureWindow(window: w.id)
            defer { try? FileManager.default.removeItem(atPath: path) }
            let scale = await MainActor.run { win.backingScaleFactor }
            if let src = CGImageSourceCreateWithURL(URL(fileURLWithPath: path) as CFURL, nil), let img = CGImageSourceCreateImageAtIndex(src, 0, nil) {
                check(abs(Double(img.width) - w.bounds.width * scale) <= 8 * scale && abs(Double(img.height) - w.bounds.height * scale) <= 8 * scale,
                      "the picture is \(img.width)x\(img.height), the window \(w.bounds) at \(scale)x")
                let ctx = CGContext(data: nil, width: 1, height: 1, bitsPerComponent: 8, bytesPerRow: 4, space: CGColorSpaceCreateDeviceRGB(),
                                    bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
                ctx.draw(img, in: CGRect(x: -CGFloat(img.width) / 2, y: -CGFloat(img.height) / 2 + 20, width: CGFloat(img.width), height: CGFloat(img.height)))
                let p = ctx.data!.assumingMemoryBound(to: UInt8.self)
                check(p[0] > 200 && p[1] < 80 && p[2] > 200, "its middle is \(p[0]),\(p[1]),\(p[2]), not magenta")
            } else {
                check(false, "\(path) isn't a picture")
            }
        } catch {
            check(false, "captureWindow: \(error)")
        }

        // The display for a moment (maxDuration): its size, in H.264.
        do {
            let path = try await s.record(window: false, id: "", maxDuration: 0.5, cursor: true)
            defer { try? FileManager.default.removeItem(atPath: path) }
            check(path.hasSuffix(".mp4"), "a movie's name: \(path)")
            let (pw, ph) = (CGDisplayPixelsWide(CGMainDisplayID()), CGDisplayPixelsHigh(CGMainDisplayID()))
            if let (size, length) = await movie(path) {
                check(size.width > 0 && size.height > 0 && abs(size.width / size.height - Double(pw) / Double(ph)) < 0.02, "the display's movie is \(size), the display \(pw)x\(ph)")
                check(length > 0, "the display's movie is \(length) s long")
            } else {
                check(false, "\(path) isn't a movie")
            }
        } catch {
            check(false, "record: \(error)")
        }

        // The window until stopRecording; a second one meanwhile is busy.
        let task = Task { try await s.record(window: true, id: w.id, maxDuration: 0, cursor: false) }
        if await until("the recording under way", { await MainActor.run { ScreenRecording.current != nil } }) {
            let rec = await MainActor.run { ScreenRecording.current }
            do {
                _ = try await s.record(window: false, id: "", maxDuration: 0, cursor: false)
                check(false, "a second recording at once")
            } catch {
                if case CaptureError.busy = error {} else { check(false, "a second recording: \(error)") }
            }
            // Its first frames in the movie, then stopped.
            _ = await until("the window's frames written") { (rec?.frames.value ?? 0) > 2 }
            await MainActor.run { try? s.stopRecording() }
        }
        do {
            let path = try await task.value
            defer { try? FileManager.default.removeItem(atPath: path) }
            if let (size, _) = await movie(path) {
                let scale = await MainActor.run { win.backingScaleFactor }
                check(abs(size.width - w.bounds.width * scale) <= 8 * scale && abs(size.height - w.bounds.height * scale) <= 8 * scale, "the window's movie is \(size)")
            } else {
                check(false, "\(path) isn't a movie")
            }
        } catch {
            check(false, "recordWindow: \(error)")
        }

        // Cancelled: no file is left.
        let dir = try? SystemScreens.newFile("probe", "mp4").deletingLastPathComponent()
        let before = Set((try? FileManager.default.contentsOfDirectory(atPath: dir?.path ?? "")) ?? [])
        let cancelled = Task { try await s.record(window: false, id: "", maxDuration: 0, cursor: true) }
        if await until("the recording to cancel under way", { await MainActor.run { ScreenRecording.current != nil } }) {
            let rec = await MainActor.run { ScreenRecording.current }
            _ = await until("the display's frames written") { (rec?.frames.value ?? 0) > 0 }
            cancelled.cancel()
        }
        do {
            _ = try await cancelled.value
            check(false, "a cancelled recording answered")
        } catch {
            check(error is CancellationError, "a cancelled recording: \(error)")
        }
        let after = Set((try? FileManager.default.contentsOfDirectory(atPath: dir?.path ?? "")) ?? [])
        check(after.subtracting(before).filter { $0.hasPrefix("recording-") }.isEmpty, "a cancelled recording left \(after.subtracting(before))")
    }
    #endif
}
