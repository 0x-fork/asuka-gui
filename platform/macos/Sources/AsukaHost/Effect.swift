// A view's shader effect (Effect, EffectUniforms; the visual part's): its
// content drawn into a texture, a GPU program run over its bounds reading
// it (image 3), and what the program draws shown in place of the content.
//
// Core Animation's filters on a layer-backed view take Core Image
// kernels, not the Metal library the compiler writes (a fragment program
// with its own entry points and texture slots), so the host draws it as
// the Shader element does: the view's layer tree rendered with
// CALayer.render(in:) (its model, as the batch left it; the views' own
// drawing called into it) into a bitmap over an IOSurface the texture
// reads; the program drawn into a CAMetalLayer, hosted by a view placed
// right above the view among its superview's (AppKit orders a superview's
// sublayers by its subviews: a layer of its own there wouldn't stay put),
// with its frame, opacity, transform (the animation that holds it) and
// shadow; the content hidden on screen by a transparent mask on the
// view's layer. The view stays where it is: clicks, the pointer and
// VoiceOver find it as before (the output's view takes none of them).
//
// It's drawn again before Core Animation commits a run of the run loop
// that applied a batch or placed a view (once however many came), as the
// view's window changes, and at each tick of the shaders' clock while
// animated.
import AppKit
import IOSurface
import Metal
import QuartzCore
#if canImport(AsukaOps)
import AsukaOps
#endif

/// What an effect keeps of its view (AsukaNode.fx).
@MainActor final class AsukaEffect {
    /// Hides the view's own content on screen: a mask with nothing in it.
    let hider = CALayer()
    /// A hidden subview: tells the effect when its view's window changes.
    let anchor = AsukaEffectAnchor()
    /// What the program draws, over the view, and the view that hosts it.
    let output = CAMetalLayer()
    let host = AsukaEffectOutputView()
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
    /// Frames drawn, and the content's last image's size (the automation's).
    var drawn = 0
    var pixels = CGSize.zero
    /// Its node is gone: it's let go of once its view leaves the window.
    var dead = false

    init(_ code: AsukaShaderCode) {
        self.code = code
        hider.actions = ["bounds": NSNull(), "position": NSNull()]
        output.device = AsukaShader.device
        output.pixelFormat = .bgra8Unorm
        output.isOpaque = false
        output.framebufferOnly = true
        output.presentsWithTransaction = true // in the transaction that hid the content and placed it
        output.colorspace = CGColorSpace(name: CGColorSpace.sRGB) // the content's, as it was captured
        output.actions = ["bounds": NSNull(), "position": NSNull(), "transform": NSNull(), "opacity": NSNull(), "hidden": NSNull(),
                          "anchorPoint": NSNull(), "contents": NSNull(), "shadowPath": NSNull(), "shadowOpacity": NSNull(),
                          "shadowColor": NSNull(), "shadowRadius": NSNull(), "shadowOffset": NSNull(), "zPosition": NSNull(),
                          "contentsScale": NSNull()]
        host.layer = output // layer-hosting: the layer is the host's, not AppKit's
        host.wantsLayer = true
    }
}

/// The view an effect's output layer is in: no clicks, no screen reader.
final class AsukaEffectOutputView: NSView {
    override func hitTest(_ point: NSPoint) -> NSView? { nil }
    override func isAccessibilityElement() -> Bool { false }
    override func accessibilityChildren() -> [Any]? { [] }
}

/// A zero-size hidden subview of an effect's view: its window is its
/// view's.
final class AsukaEffectAnchor: NSView {
    weak var node: AsukaNode?

    override init(frame: NSRect) {
        super.init(frame: frame)
        isHidden = true
        setAccessibilityElement(false)
    }
    required init?(coder: NSCoder) { fatalError() }

    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        if let n = node { AsukaRuntime.shared.effectMoved(n) }
    }
}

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
            d.storageMode = .managed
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

/// The effects the app shows, and when they're drawn (the runtime's: an
/// extension can't add stored properties).
@MainActor final class AsukaEffects {
    static let shared = AsukaEffects()
    /// The nodes with an effect.
    var nodes: [ObjectIdentifier: AsukaNode] = [:]
    /// They're drawn again before Core Animation's next commit.
    var dirty = false
    var observer: CFRunLoopObserver?
}

@MainActor extension AsukaNode {
    /// Sets the mask its box gives its layer (Box.swift): its layer's own,
    /// unless an effect hides its content, which puts it back as it draws
    /// the content.
    func setLayerMask(_ m: CALayer?) {
        ownMask = m
        guard fx == nil, let l = view?.layer, l.mask !== m else { return }
        l.mask = m
    }
}

@MainActor extension AsukaRuntime {
    var effects: AsukaEffects { AsukaEffects.shared }

    /// An animated effect shows: the shaders' clock runs (Shader.swift).
    var effectsAnimate: Bool { effects.nodes.values.contains { $0.fx?.animated == true && $0.view?.window != nil } }

    /// Effect: u8 flags (1: animated), then the program's code. Empty:
    /// none, and what it added goes.
    func setEffect(_ n: AsukaNode, _ v: AsukaValue) {
        let b = v.data
        guard b.count > 1, AsukaShader.device != nil, let code = AsukaShaderCode(b, at: 1), let view = n.view, let l = layer(n),
              let pipeline = AsukaShader.makePipeline(code.metal) else {
            // None, or a program this Mac can't run: the content shows as it is.
            releaseEffect(n)
            return
        }
        let animated = b[0] & 1 != 0
        if let e = n.fx {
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
            n.ownMask = l.mask
            n.fx = e
            effects.nodes[ObjectIdentifier(n)] = n
            view.addSubview(e.anchor)
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            l.mask = e.hider
            CATransaction.commit()
        }
        updateShaderClock()
        scheduleEffects()
    }

    /// EffectUniforms: the lanes, the program the same.
    func setEffectUniforms(_ n: AsukaNode, _ v: AsukaValue) {
        guard let e = n.fx else { return }
        let b = v.data
        let count = b.count / 4
        if e.words.count < max(count, e.code.lanes) { e.words += Array(repeating: 0, count: max(count, e.code.lanes) - e.words.count) }
        for i in 0..<count { e.words[i] = b.u32(i * 4) }
        scheduleEffects()
    }

    /// Lets go of n's effect: the view draws as it did without it.
    func releaseEffect(_ n: AsukaNode) {
        guard let e = n.fx else { return }
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        e.host.removeFromSuperview()
        n.fx = nil
        n.view?.layer?.mask = n.ownMask
        CATransaction.commit()
        e.anchor.node = nil
        e.anchor.removeFromSuperview()
        effects.nodes[ObjectIdentifier(n)] = nil
        updateShaderClock()
    }

    /// n is destroyed: its effect goes with its view (now, or once a
    /// transition has taken it out).
    func effectDestroyed(_ n: AsukaNode) {
        guard let e = n.fx else { return }
        e.dead = true
        if n.view?.window == nil { releaseEffect(n) }
    }

    /// n's view went into a window or out of one.
    func effectMoved(_ n: AsukaNode) {
        guard let e = n.fx else { return }
        if n.view?.window == nil {
            e.host.removeFromSuperview()
            if e.dead { releaseEffect(n) }
        } else {
            e.start = CACurrentMediaTime()
            scheduleEffects()
        }
        updateShaderClock()
    }

    /// A batch was applied, or a view placed: every effect is drawn again
    /// (what changed may be inside any of them).
    func effectsBatchApplied() {
        if !effects.nodes.isEmpty { scheduleEffects() }
    }

    func scheduleEffects() {
        effects.dirty = true
        guard effects.observer == nil else { return }
        // Before Core Animation commits (its observer's order is 2000000).
        let o = CFRunLoopObserverCreateWithHandler(nil, CFRunLoopActivity.beforeWaiting.rawValue, true, 1_999_500) { _, _ in
            MainActor.assumeIsolated {
                let rt = AsukaRuntime.shared
                guard rt.effects.dirty else { return }
                rt.effects.dirty = false
                for n in rt.effects.nodes.values { rt.drawEffect(n) }
            }
        }
        CFRunLoopAddObserver(CFRunLoopGetMain(), o, .commonModes)
        effects.observer = o
    }

    /// The shaders' clock ticked: the animated effects draw.
    func effectsTick() {
        for n in effects.nodes.values where n.fx?.animated == true { drawEffect(n) }
    }

    /// Places n's output over its view, draws its content into an image
    /// and runs the program over it.
    func drawEffect(_ n: AsukaNode) {
        guard let e = n.fx, let v = n.view, let l = v.layer else { return }
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        defer { CATransaction.commit() }
        guard placeEffect(n, e, v, l), let window = v.window, !v.isHiddenOrHasHiddenAncestor else { return }
        let b = l.bounds
        guard b.width > 0, b.height > 0, let device = AsukaShader.device, let queue = AsukaShader.queue else { return }
        if e.pipeline == nil && !e.failed {
            e.pipeline = AsukaShader.makePipeline(e.code.metal)
            e.failed = e.pipeline == nil
        }
        guard let pipeline = e.pipeline else { return }
        let scale = window.backingScaleFactor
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
        captureEffect(n, e, l, slot, b, scale)
        e.pixels = CGSize(width: w, height: h)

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
        for i in 0..<3 { enc.setFragmentTexture(AsukaShader.blank, index: i) }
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
    /// it's drawn: its frame, opacity, shadow, and the animations that
    /// move, fade or hold its transform. False: the view isn't in a layer
    /// tree.
    private func placeEffect(_ n: AsukaNode, _ e: AsukaEffect, _ v: NSView, _ l: CALayer) -> Bool {
        let o = e.output, h = e.host
        guard let sv = v.superview, let i = sv.subviews.firstIndex(of: v) else {
            h.removeFromSuperview()
            return false
        }
        if h.superview !== sv || i + 1 >= sv.subviews.count || sv.subviews[i + 1] !== h { sv.addSubview(h, positioned: .above, relativeTo: v) }
        if l.mask !== e.hider { l.mask = e.hider }
        e.hider.frame = l.bounds
        if h.frame != v.frame { h.frame = v.frame }
        o.anchorPoint = l.anchorPoint
        o.position = l.position
        o.bounds = CGRect(origin: .zero, size: l.bounds.size)
        // AppKit keeps a layer-backed view's own transform the identity; the
        // one Style.Transform sets is held by an animation (copied below).
        o.transform = l.animation(forKey: "asuka.transform") != nil ? n.held : l.transform
        o.opacity = l.opacity
        o.isHidden = l.isHidden
        o.zPosition = l.zPosition
        o.isGeometryFlipped = l.isGeometryFlipped
        // The shadow, from the view's shape, under the output.
        if l.shadowOpacity > 0 {
            o.shadowColor = l.shadowColor
            o.shadowOpacity = l.shadowOpacity
            o.shadowRadius = l.shadowRadius
            o.shadowOffset = l.shadowOffset
            o.shadowPath = l.shadowPath ?? CGPath(rect: o.bounds, transform: nil)
        } else if o.shadowOpacity != 0 {
            o.shadowOpacity = 0
            o.shadowPath = nil
        }
        // What's animated of the view (a frame, a fade, its transform): the
        // output goes along; what's gone from it goes from the output.
        let keys = l.animationKeys() ?? []
        for k in keys {
            guard let a = l.animation(forKey: k) as? CAPropertyAnimation, let path = a.keyPath,
                  ["position", "bounds", "transform", "opacity", "anchorPoint"].contains(where: { path == $0 || path.hasPrefix($0 + ".") }),
                  path != "bounds.origin", e.copied[k] != ObjectIdentifier(a) else { continue }
            e.copied[k] = ObjectIdentifier(a)
            let c = a.copy() as! CAPropertyAnimation
            if path == "bounds", let ba = c as? CABasicAnimation {
                // The output's bounds start at zero: only their size goes along.
                ba.keyPath = "bounds.size"
                ba.fromValue = (ba.fromValue as? NSValue).map { NSValue(size: $0.rectValue.size) }
                ba.toValue = (ba.toValue as? NSValue).map { NSValue(size: $0.rectValue.size) }
                ba.byValue = (ba.byValue as? NSValue).map { NSValue(size: $0.rectValue.size) }
            }
            o.add(c, forKey: k)
        }
        for k in e.copied.keys where !keys.contains(k) {
            o.removeAnimation(forKey: k)
            e.copied[k] = nil
        }
        return true
    }

    /// Renders the view's layer tree into the slot, top row first, at the
    /// window's scale: its content as it's drawn without the effect,
    /// before its opacity and transform, without its shadow. Its own mask
    /// goes back on for it, in the transaction, so nothing shows of it.
    private func captureEffect(_ n: AsukaNode, _ e: AsukaEffect, _ l: CALayer, _ s: AsukaEffectSlot, _ b: CGRect, _ scale: CGFloat) {
        n.view?.layoutSubtreeIfNeeded()
        s.surface.lock(options: [], seed: nil)
        let ctx = s.context
        ctx.clear(CGRect(x: 0, y: 0, width: s.width, height: s.height))
        ctx.saveGState()
        // Core Graphics' rows go up, the view's down.
        ctx.translateBy(x: 0, y: CGFloat(s.height))
        ctx.scaleBy(x: scale, y: -scale)
        ctx.translateBy(x: -b.minX, y: -b.minY)
        let shadow = l.shadowOpacity, opacity = l.opacity
        l.mask = n.ownMask
        l.shadowOpacity = 0
        l.opacity = 1
        withAppearance(n) { l.render(in: ctx) }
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

    /// What the automation's tree shows of n's effect.
    func effectJSON(_ n: AsukaNode, _ e: AsukaEffect, _ d: inout [String: Any]) {
        let o = e.output, sv = e.host.superview
        let above = sv.flatMap { s in n.view.flatMap { s.subviews.firstIndex(of: $0) } }.map { $0 + 1 } == sv?.subviews.firstIndex(of: e.host)
        d["effect"] = ["animated": e.animated, "drawn": e.drawn, "failed": e.failed, "pipeline": e.pipeline != nil,
                       "layerLane": e.code.layer, "pixels": [Double(e.pixels.width), Double(e.pixels.height)],
                       "drawableSize": [Double(o.drawableSize.width), Double(o.drawableSize.height)],
                       "above": sv != nil && above, "hidden": n.view?.layer?.mask === e.hider,
                       "shadow": Double(o.shadowOpacity), "opacity": Double(o.opacity)]
    }
}
