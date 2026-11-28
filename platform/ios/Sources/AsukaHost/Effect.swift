#if canImport(UIKit)
import UIKit
#if canImport(AsukaOps)
import AsukaOps
#endif
#if ASUKA_SHADER
import IOSurface
import Metal
#endif

// A view's shader effect (Effect, EffectUniforms): its content drawn into
// a texture, a GPU program run over its bounds reading it (image 3), and
// what the program draws shown in place of the content.
//
// UIKit has no public filters on a layer, so the host does it in the
// open: the view's layer tree, rendered with CALayer.render(in:) (its
// model, as this batch left it) into a bitmap over an IOSurface the
// texture reads; the program, drawn into a CAMetalLayer placed right
// above the view's layer in its superlayer, with its geometry, opacity
// and animations; the content hidden on screen by a transparent mask on
// the view's layer. The view itself stays where it was, as it was: it
// still takes touches and VoiceOver (UIKit skips views that are hidden or
// nearly transparent; a mask it doesn't look at). Its shadow, which the
// mask would hide with it, is cast by the output layer, from its shape.
//
// It's drawn again before Core Animation commits a run of the run loop
// that applied a batch (once however many batches came), as the view's
// window changes, and at every frame of a display link while animated.

/// What an effect keeps of its view (AsukaNode.effect).
@MainActor final class AsukaEffect {
    /// Hides the view's own content on screen: a mask with nothing in it.
    let hider = CALayer()
    /// A hidden subview: tells the effect when its view's window changes
    /// (it's shown, or gone).
    let anchor = AsukaEffectAnchor()
    #if ASUKA_SHADER
    /// What the program draws, over the view.
    let output = CAMetalLayer()
    var code: AsukaShaderCode
    var animated = false
    /// The uniforms' lanes, and the Metal buffer they're laid out in.
    var words: [UInt32] = []
    var buf: [UInt8] = []
    var pipeline: MTLRenderPipelineState?
    var failed = false
    var start = CACurrentMediaTime()
    /// The content's images: two, one being written while the GPU may
    /// still read the other.
    var slots: [AsukaEffectSlot] = []
    var next = 0
    /// The view's layer's animations the output layer was given, by key.
    var copied: [String: ObjectIdentifier] = [:]
    /// Frames drawn (the automation's).
    var drawn = 0
    /// Its node is gone: it's let go of once its view leaves the window.
    var dead = false

    init(_ code: AsukaShaderCode) {
        self.code = code
        hider.actions = ["bounds": NSNull(), "position": NSNull()]
        output.device = AsukaShaderView.device
        output.pixelFormat = .bgra8Unorm
        output.isOpaque = false
        output.framebufferOnly = true
        output.presentsWithTransaction = true // in the transaction that hid the content and placed it
        output.colorspace = CGColorSpace(name: CGColorSpace.sRGB)
        output.actions = ["bounds": NSNull(), "position": NSNull(), "transform": NSNull(), "opacity": NSNull(), "hidden": NSNull(),
                          "anchorPoint": NSNull(), "contents": NSNull(), "shadowPath": NSNull(), "shadowOpacity": NSNull(),
                          "shadowColor": NSNull(), "shadowRadius": NSNull(), "shadowOffset": NSNull(), "zPosition": NSNull()]
    }
    #endif
}

/// A zero-size hidden subview of an effect's view: its window is its
/// view's.
final class AsukaEffectAnchor: UIView {
    weak var node: AsukaNode?

    override init(frame: CGRect) {
        super.init(frame: frame)
        isHidden = true
        isUserInteractionEnabled = false
        isAccessibilityElement = false
        accessibilityElementsHidden = true
    }
    required init?(coder: NSCoder) { fatalError() }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        if let n = node { AsukaEffects.shared.moved(n) }
    }
}

#if ASUKA_SHADER
/// One image of a view's content: an IOSurface Core Graphics draws in and
/// Metal reads (or, where Metal can't read one, a texture copied from it).
@MainActor final class AsukaEffectSlot {
    let width: Int, height: Int
    let surface: IOSurface
    let context: CGContext
    let texture: MTLTexture
    /// The texture is a copy, not the surface's.
    let copies: Bool
    /// The last command buffer that read it.
    var reading: MTLCommandBuffer?

    init?(_ device: MTLDevice, _ w: Int, _ h: Int) {
        guard let s = IOSurface(properties: [.width: w, .height: h, .bytesPerElement: 4, .pixelFormat: UInt32(kCVPixelFormatType_32BGRA)]) else { return nil }
        s.lock(options: [], seed: nil)
        defer { s.unlock(options: [], seed: nil) }
        // Premultiplied BGRA, little endian: Metal's bgra8Unorm.
        guard let ctx = CGContext(data: s.baseAddress, width: w, height: h, bitsPerComponent: 8, bytesPerRow: s.bytesPerRow,
                                  space: CGColorSpace(name: CGColorSpace.sRGB)!,
                                  bitmapInfo: CGImageAlphaInfo.premultipliedFirst.rawValue | CGBitmapInfo.byteOrder32Little.rawValue) else { return nil }
        let d = MTLTextureDescriptor.texture2DDescriptor(pixelFormat: .bgra8Unorm, width: w, height: h, mipmapped: false)
        d.usage = .shaderRead
        if let t = device.makeTexture(descriptor: d, iosurface: s, plane: 0) {
            texture = t
            copies = false
        } else {
            d.storageMode = .shared
            guard let t = device.makeTexture(descriptor: d) else { return nil }
            texture = t
            copies = true
        }
        width = w
        height = h
        surface = s
        context = ctx
    }
}
#endif

/// The effects the app shows, and what draws them.
@MainActor final class AsukaEffects {
    static let shared = AsukaEffects()

    /// The nodes with an effect.
    var nodes: [ObjectIdentifier: AsukaNode] = [:]
    /// They're drawn again before Core Animation's next commit.
    var dirty = false
    private var observer: CFRunLoopObserver?
    #if ASUKA_SHADER
    private var link: CADisplayLink?
    private var linkTarget: AsukaEffectTick?
    #endif

    /// A batch was applied: every effect is drawn again (what changed may
    /// be inside any of them).
    func batchApplied() {
        guard !nodes.isEmpty else { return }
        schedule()
    }

    func schedule() {
        dirty = true
        guard observer == nil else { return }
        // Before Core Animation commits (its observer's order is 2000000),
        // after UIKit's layout (1999000).
        let o = CFRunLoopObserverCreateWithHandler(nil, CFRunLoopActivity.beforeWaiting.rawValue, true, 1_999_500) { _, _ in
            MainActor.assumeIsolated { AsukaEffects.shared.flush() }
        }
        CFRunLoopAddObserver(CFRunLoopGetMain(), o, .commonModes)
        observer = o
    }

    func flush() {
        guard dirty else { return }
        dirty = false
        #if ASUKA_SHADER
        for n in nodes.values { draw(n) }
        #endif
    }

    /// n's view went into a window or out of one.
    func moved(_ n: AsukaNode) {
        #if ASUKA_SHADER
        guard let e = n.effect else { return }
        if n.view.window == nil {
            e.output.removeFromSuperlayer()
            if e.dead { release(n) }
        } else {
            e.start = CACurrentMediaTime()
            schedule()
        }
        updateLink()
        #endif
    }

    #if ASUKA_SHADER
    /// Lets go of n's effect: the view draws as it did without it.
    func release(_ n: AsukaNode) {
        guard let e = n.effect else { return }
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        e.output.removeFromSuperlayer()
        n.effect = nil
        n.view.layer.mask = n.ownMask
        CATransaction.commit()
        e.anchor.node = nil
        e.anchor.removeFromSuperview()
        nodes[ObjectIdentifier(n)] = nil
        updateLink()
    }

    /// The display link runs while an animated effect shows.
    func updateLink() {
        let on = nodes.values.contains { $0.effect?.animated == true && $0.view.window != nil }
        if on, link == nil {
            let t = AsukaEffectTick()
            let l = CADisplayLink(target: t, selector: #selector(AsukaEffectTick.tick))
            l.add(to: .main, forMode: .common)
            link = l
            linkTarget = t
        } else if !on, let l = link {
            l.invalidate()
            link = nil
            linkTarget = nil
        }
    }

    func tick() {
        for n in nodes.values where n.effect?.animated == true { draw(n) }
    }

    /// Places n's output over its view, draws its content into an image
    /// and runs the program over it.
    func draw(_ n: AsukaNode) {
        guard let e = n.effect else { return }
        let v = n.view, l = v.layer
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        defer { CATransaction.commit() }
        guard place(n, e), v.window != nil, !l.isHidden else { return }
        let b = l.bounds
        guard b.width > 0, b.height > 0, let device = AsukaShaderView.device, let queue = AsukaShaderView.queue else { return }
        if e.pipeline == nil && !e.failed {
            e.pipeline = AsukaShaderView.makePipeline(e.code.metal)
            e.failed = e.pipeline == nil
        }
        guard let pipeline = e.pipeline else { return }
        let scale = v.window?.screen.scale ?? v.traitCollection.displayScale
        let w = Int((b.width * scale).rounded(.up)), h = Int((b.height * scale).rounded(.up))
        guard w > 0, h > 0, w <= 16384, h <= 16384 else { return }

        // The content's image: a slot of its size, not being read.
        if e.slots.count < 2 || e.slots[e.next].width != w || e.slots[e.next].height != h {
            guard let s = AsukaEffectSlot(device, w, h) else { return }
            if e.slots.count < 2 { e.slots.append(s); e.next = e.slots.count - 1 } else { e.slots[e.next] = s }
        }
        let slot = e.slots[e.next]
        e.next = (e.next + 1) % 2
        if let c = slot.reading, c.status != .completed, c.status != .error { c.waitUntilCompleted() }
        capture(n, e, slot, b, scale)

        // The program, over the view's bounds.
        if e.output.contentsScale != scale { e.output.contentsScale = scale }
        let size = CGSize(width: w, height: h)
        if e.output.drawableSize != size { e.output.drawableSize = size }
        let c = e.code
        if e.words.count < c.lanes { e.words += Array(repeating: 0, count: c.lanes - e.words.count) }
        e.words[c.size] = Float(b.width).bitPattern
        e.words[c.size + 1] = Float(b.height).bitPattern
        e.words[c.scale] = Float(scale).bitPattern
        if c.time >= 0 { e.words[c.time] = Float(CACurrentMediaTime() - e.start).bitPattern }
        if c.layer >= 0 {
            e.words[c.layer] = Float(w).bitPattern
            e.words[c.layer + 1] = Float(h).bitPattern
        }
        let bytes = max(c.metalSize, 16)
        if e.buf.count != bytes { e.buf = Array(repeating: 0, count: bytes) }
        for i in 0..<c.lanes {
            let o = c.offsets[i]
            if c.bools[i] {
                e.buf[o] = e.words[i] != 0 ? 1 : 0
            } else {
                let x = e.words[i]
                e.buf.withUnsafeMutableBytes { $0.storeBytes(of: x.littleEndian, toByteOffset: o, as: UInt32.self) }
            }
        }
        guard let drawable = e.output.nextDrawable(), let cmd = queue.makeCommandBuffer() else { return }
        let pass = MTLRenderPassDescriptor()
        pass.colorAttachments[0].texture = drawable.texture
        pass.colorAttachments[0].loadAction = .dontCare // the triangle covers every pixel
        pass.colorAttachments[0].storeAction = .store
        guard let enc = cmd.makeRenderCommandEncoder(descriptor: pass) else { return }
        enc.setRenderPipelineState(pipeline)
        e.buf.withUnsafeBytes { enc.setFragmentBytes($0.baseAddress!, length: $0.count, index: 0) }
        for i in 0..<3 { enc.setFragmentTexture(AsukaShaderView.blank, index: i) }
        enc.setFragmentTexture(slot.texture, index: 3)
        enc.drawPrimitives(type: .triangle, vertexStart: 0, vertexCount: 3)
        enc.endEncoding()
        slot.reading = cmd
        cmd.commit()
        cmd.waitUntilScheduled()
        drawable.present() // with the transaction (presentsWithTransaction)
        e.drawn += 1
    }

    /// Puts the output right above the view's layer, where it is and as
    /// it's drawn: its frame, transform, opacity, shadow and the
    /// animations UIKit gave it. False: the view isn't in a layer tree.
    private func place(_ n: AsukaNode, _ e: AsukaEffect) -> Bool {
        let l = n.view.layer, o = e.output
        guard let sup = l.superlayer, let i = sup.sublayers?.firstIndex(of: l) else {
            o.removeFromSuperlayer()
            return false
        }
        if o.superlayer !== sup || sup.sublayers?.firstIndex(of: o) != i + 1 { sup.insertSublayer(o, above: l) }
        if l.mask !== e.hider { l.mask = e.hider }
        e.hider.frame = l.bounds
        o.bounds = CGRect(origin: .zero, size: l.bounds.size)
        o.anchorPoint = l.anchorPoint
        o.position = l.position
        o.transform = l.transform
        o.opacity = l.opacity
        o.isHidden = l.isHidden
        o.zPosition = l.zPosition
        // The shadow, from the view's shape, under the output.
        if l.shadowOpacity > 0 {
            o.shadowColor = l.shadowColor
            o.shadowOpacity = l.shadowOpacity
            o.shadowRadius = l.shadowRadius
            o.shadowOffset = l.shadowOffset
            o.shadowPath = l.shadowPath ?? n.shapePath
        } else if o.shadowOpacity != 0 {
            o.shadowOpacity = 0
            o.shadowPath = nil
        }
        // What UIKit animates of the view (a frame, a fade, a transition's
        // way in or out): the output goes along.
        let keys = l.animationKeys() ?? []
        for k in keys {
            guard let a = l.animation(forKey: k) as? CAPropertyAnimation, let path = a.keyPath,
                  ["position", "bounds", "bounds.size", "bounds.origin", "transform", "opacity", "anchorPoint"].contains(where: { path == $0 || path.hasPrefix($0 + ".") }),
                  e.copied[k] != ObjectIdentifier(a) else { continue }
            e.copied[k] = ObjectIdentifier(a)
            let c = a.copy() as! CAPropertyAnimation
            if path.hasPrefix("bounds") {
                // The output's bounds start at zero: only their size goes along.
                guard path != "bounds.origin" else { continue }
                if path == "bounds", let from = c as? CABasicAnimation {
                    from.keyPath = "bounds.size"
                    from.fromValue = (from.fromValue as? NSValue).map { NSValue(cgSize: $0.cgRectValue.size) }
                    from.toValue = (from.toValue as? NSValue).map { NSValue(cgSize: $0.cgRectValue.size) }
                    from.byValue = (from.byValue as? NSValue).map { NSValue(cgSize: $0.cgRectValue.size) }
                }
            }
            o.add(c, forKey: k)
        }
        if keys.isEmpty { e.copied.removeAll() } else { e.copied = e.copied.filter { keys.contains($0.key) } }
        return true
    }

    /// Renders the view's layer tree into the slot, top row first, at the
    /// view's scale: its content as it's drawn without the effect, before
    /// its opacity and transform, without its shadow. Its own mask goes
    /// back on for it, in the transaction, so nothing shows of it.
    private func capture(_ n: AsukaNode, _ e: AsukaEffect, _ s: AsukaEffectSlot, _ b: CGRect, _ scale: CGFloat) {
        let v = n.view, l = v.layer
        v.layoutIfNeeded()
        s.surface.lock(options: [], seed: nil)
        let ctx = s.context
        ctx.clear(CGRect(x: 0, y: 0, width: s.width, height: s.height))
        ctx.saveGState()
        ctx.translateBy(x: 0, y: CGFloat(s.height))
        ctx.scaleBy(x: scale, y: -scale)
        ctx.translateBy(x: -b.minX, y: -b.minY)
        let shadow = l.shadowOpacity, opacity = l.opacity
        l.mask = n.ownMask
        l.shadowOpacity = 0
        l.opacity = 1
        l.render(in: ctx)
        l.mask = e.hider
        l.shadowOpacity = shadow
        l.opacity = opacity
        ctx.restoreGState()
        ctx.flush()
        if s.copies {
            s.texture.replace(region: MTLRegionMake2D(0, 0, s.width, s.height), mipmapLevel: 0, withBytes: s.surface.baseAddress, bytesPerRow: s.surface.bytesPerRow)
        }
        s.surface.unlock(options: [], seed: nil)
    }
    #endif
}

#if ASUKA_SHADER
/// The display link's target (the link keeps it).
final class AsukaEffectTick: NSObject {
    @objc func tick() { MainActor.assumeIsolated { AsukaEffects.shared.tick() } }
}
#endif

@MainActor extension AsukaNode {
    /// Sets the mask its shape or clip gives its layer (Outline.swift): its
    /// layer's own, unless an effect hides its content, which puts it back
    /// as it draws the content.
    func setLayerMask(_ m: CALayer?) {
        ownMask = m
        if effect == nil, view.layer.mask !== m { view.layer.mask = m }
    }
}

@MainActor extension AsukaRuntime {
    /// Effect: u8 flags (1: animated), then the program's code. Empty:
    /// none, and what it added goes.
    func setEffect(_ n: AsukaNode, _ v: AsukaValue) {
        #if ASUKA_SHADER
        guard case .bytes(let b) = v, b.count > 1, AsukaShaderView.device != nil,
              let code = AsukaShaderCode(UnsafeRawBufferPointer(rebasing: b[1...])),
              let pipeline = AsukaShaderView.makePipeline(code.metal) else {
            // None, or a program this device can't run: the content shows as it is.
            AsukaEffects.shared.release(n)
            return
        }
        let animated = b[0] & 1 != 0
        let fx = AsukaEffects.shared
        if let e = n.effect {
            e.pipeline = pipeline
            e.failed = false
            e.code = code
            if e.words.count != code.lanes { e.words = Array(repeating: 0, count: code.lanes) }
            e.animated = animated
        } else {
            let e = AsukaEffect(code)
            e.pipeline = pipeline
            e.animated = animated
            e.words = Array(repeating: 0, count: code.lanes)
            e.anchor.node = n
            n.effect = e
            fx.nodes[ObjectIdentifier(n)] = n
            n.view.addSubview(e.anchor)
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            n.view.layer.mask = e.hider
            CATransaction.commit()
        }
        fx.updateLink()
        fx.schedule()
        #endif
    }

    /// EffectUniforms: the lanes, the program the same.
    func setEffectUniforms(_ n: AsukaNode, _ v: AsukaValue) {
        #if ASUKA_SHADER
        guard case .bytes(let b) = v, let e = n.effect else { return }
        var r = AsukaReader(b)
        let count = b.count / 4
        if e.words.count < max(count, e.code.lanes) { e.words += Array(repeating: 0, count: max(count, e.code.lanes) - e.words.count) }
        for i in 0..<count { e.words[i] = r.u32() }
        AsukaEffects.shared.schedule()
        #endif
    }

    /// n is destroyed: its effect goes with its view (now, or once a
    /// transition has taken it out).
    func effectDestroyed(_ n: AsukaNode) {
        #if ASUKA_SHADER
        guard let e = n.effect else { return }
        e.dead = true
        if n.view.window == nil { AsukaEffects.shared.release(n) }
        #endif
    }
}
#endif
