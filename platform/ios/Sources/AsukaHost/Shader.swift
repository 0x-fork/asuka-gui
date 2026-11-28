#if canImport(UIKit)
import UIKit
#if canImport(AsukaOps)
import AsukaOps
#endif
#if ASUKA_SHADER
import Metal

/// A compiled ui.Shader (package shader), as the core sends it: its Metal
/// library, and where each uniform lane goes in its buffer.
struct AsukaShaderCode {
    var metal = ""
    var lanes = 0, size = 0, scale = 0, time = -1
    var metalSize = 0
    var offsets: [Int] = [], bools: [Bool] = []
    /// The first of the two lanes of the size, in pixels, of the image an
    /// effect reads its view's content from (image 3); -1: none (a
    /// Shader's, or code from before it was on the wire).
    var layer = -1

    init?(_ b: UnsafeRawBufferPointer) {
        // Every read checked: past the end, the code is bad.
        var r = AsukaReader(b)
        var bad = false
        func has(_ n: Int) -> Bool {
            if bad || r.end - r.p < n { bad = true }
            return !bad
        }
        func u32() -> Int { has(4) ? Int(r.u32()) : 0 }
        func skip(_ n: Int) { if has(n) { r.p += n } }
        func string() -> String {
            let n = u32()
            guard has(n) else { return "" }
            let s = String(decoding: UnsafeRawBufferPointer(start: r.p, count: n), as: UTF8.self)
            r.p += n
            return s
        }
        skip(u32()) // the Kage source: the CPU's
        metal = string()
        skip(u32()) // AGSL: Android's
        lanes = u32(); size = u32(); scale = u32(); time = u32() - 1
        metalSize = u32()
        guard !bad, lanes <= 1 << 16 else { return nil } // as shadercode.Decode
        for _ in 0..<lanes {
            let o = UInt32(u32())
            offsets.append(Int(o & 0x7fff_ffff))
            bools.append(o & 0x8000_0000 != 0)
        }
        guard !bad, size + 1 < lanes, scale < lanes, time < lanes else { return nil }
        // Every lane in the buffer.
        let buf = max(metalSize, 16)
        for (i, o) in offsets.enumerated() where o + (bools[i] ? 1 : 4) > buf { return nil }
        // What follows, read only for Layer at its end: the uniforms' names,
        // then the GLSL, HLSL and GL programs and their offsets.
        guard !r.atEnd else { return }
        let uniforms = u32()
        guard uniforms <= 1 << 16 else { return }
        for _ in 0..<uniforms where !bad {
            skip(u32()) // the name
            skip(9) // lane, lanes, kind
        }
        skip(u32()) // GLSL
        if !bad && !r.atEnd { skip(u32()); skip(4 + 4 * lanes) } // HLSL, its cbuffer's size and offsets
        if !bad && !r.atEnd { skip(u32()); skip(4 + 4 * lanes) } // GL, likewise
        if !bad && !r.atEnd {
            let l = u32()
            if !bad, l + 1 < lanes { layer = l }
        }
    }
}

/// A Shader: a CAMetalLayer the shader's Metal library draws, a triangle
/// over the whole box (asuka_vertex, asuka_fragment), its uniforms in a
/// buffer as the code lays them out. The host sets the size, the scale
/// and Time. Pipelines are made once per library. Animated, it draws at
/// each frame of a display link; else when its size or uniforms change.
final class AsukaShaderView: UIView {
    override class var layerClass: AnyClass { CAMetalLayer.self }
    private var metal: CAMetalLayer { layer as! CAMetalLayer }

    static let device = MTLCreateSystemDefaultDevice()
    static let queue = device?.makeCommandQueue()
    static var pipelines: [String: MTLRenderPipelineState] = [:]
    static var failed: Set<String> = []
    /// What the library's image parameters take: ui.Shader reads no images.
    static let blank: MTLTexture? = {
        let d = MTLTextureDescriptor.texture2DDescriptor(pixelFormat: .rgba8Unorm, width: 1, height: 1, mipmapped: false)
        return device?.makeTexture(descriptor: d)
    }()

    var code: AsukaShaderCode? {
        didSet {
            pipeline = nil
            if words.count != code?.lanes ?? 0 { words = Array(repeating: 0, count: code?.lanes ?? 0) }
            draw()
        }
    }
    var words: [UInt32] = []
    var animated = false { didSet { updateLink() } }
    private var pipeline: MTLRenderPipelineState?
    private var link: CADisplayLink?
    private var start = CACurrentMediaTime()
    private var buffer: [UInt8] = []

    override init(frame: CGRect) {
        super.init(frame: frame)
        metal.device = Self.device
        metal.pixelFormat = .bgra8Unorm
        metal.isOpaque = false
        metal.framebufferOnly = true
        isAccessibilityElement = false
    }
    required init?(coder: NSCoder) { fatalError() }

    func setWords(_ b: UnsafeRawBufferPointer) {
        var r = AsukaReader(b)
        words = (0..<(b.count / 4)).map { _ in r.u32() }
        draw()
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        start = CACurrentMediaTime()
        updateLink()
        draw()
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        let s = window?.screen.scale ?? traitCollection.displayScale
        metal.contentsScale = s
        metal.drawableSize = CGSize(width: bounds.width * s, height: bounds.height * s)
        draw()
    }

    private func updateLink() {
        let on = animated && window != nil
        if on, link == nil {
            let l = CADisplayLink(target: self, selector: #selector(tick))
            l.add(to: .main, forMode: .common)
            link = l
        } else if !on, let l = link {
            l.invalidate()
            link = nil
        }
    }

    @objc private func tick() { draw() }

    static func makePipeline(_ source: String) -> MTLRenderPipelineState? {
        if let p = Self.pipelines[source] { return p }
        guard let device = Self.device, !Self.failed.contains(source) else { return nil }
        do {
            let lib = try device.makeLibrary(source: source, options: nil)
            let d = MTLRenderPipelineDescriptor()
            d.vertexFunction = lib.makeFunction(name: "asuka_vertex")
            d.fragmentFunction = lib.makeFunction(name: "asuka_fragment")
            d.colorAttachments[0].pixelFormat = .bgra8Unorm
            let p = try device.makeRenderPipelineState(descriptor: d)
            Self.pipelines[source] = p
            return p
        } catch {
            NSLog("asuka: a ui.Shader's Metal library doesn't compile: %@", "\(error)")
            Self.failed.insert(source)
            return nil
        }
    }

    func draw() {
        guard let code, window != nil, bounds.width > 0, bounds.height > 0 else { return }
        if pipeline == nil { pipeline = Self.makePipeline(code.metal) }
        guard let pipeline, let queue = Self.queue, let drawable = metal.nextDrawable(),
              let cmd = queue.makeCommandBuffer() else { return }
        if words.count < code.lanes { words += Array(repeating: 0, count: code.lanes - words.count) }
        let scale = Float(metal.contentsScale)
        words[code.size] = Float(bounds.width).bitPattern
        words[code.size + 1] = Float(bounds.height).bitPattern
        words[code.scale] = scale.bitPattern
        if code.time >= 0 { words[code.time] = Float(CACurrentMediaTime() - start).bitPattern }
        if buffer.count != max(code.metalSize, 16) { buffer = Array(repeating: 0, count: max(code.metalSize, 16)) }
        for i in 0..<code.lanes {
            let o = code.offsets[i]
            if code.bools[i] {
                buffer[o] = words[i] != 0 ? 1 : 0
            } else {
                buffer.withUnsafeMutableBytes { $0.storeBytes(of: words[i].littleEndian, toByteOffset: o, as: UInt32.self) }
            }
        }
        let pass = MTLRenderPassDescriptor()
        pass.colorAttachments[0].texture = drawable.texture
        pass.colorAttachments[0].loadAction = .clear
        pass.colorAttachments[0].clearColor = MTLClearColor(red: 0, green: 0, blue: 0, alpha: 0)
        pass.colorAttachments[0].storeAction = .store
        guard let enc = cmd.makeRenderCommandEncoder(descriptor: pass) else { return }
        enc.setRenderPipelineState(pipeline)
        buffer.withUnsafeBytes { enc.setFragmentBytes($0.baseAddress!, length: $0.count, index: 0) }
        for i in 0..<4 { enc.setFragmentTexture(Self.blank, index: i) }
        enc.drawPrimitives(type: .triangle, vertexStart: 0, vertexCount: 3)
        enc.endEncoding()
        cmd.present(drawable)
        cmd.commit()
    }
}
#endif

@MainActor extension AsukaRuntime {
    func makeShader() -> UIView {
        #if ASUKA_SHADER
        return AsukaShaderView(frame: .zero)
        #else
        return AsukaContainerView()
        #endif
    }

    func setShaderProp(_ n: AsukaNode, _ prop: UInt16, _ v: AsukaValue) {
        #if ASUKA_SHADER
        guard let s = n.view as? AsukaShaderView else { return }
        switch prop {
        case AsukaProp.Shader.code:
            if case .bytes(let b) = v { s.code = AsukaShaderCode(b) }
        case AsukaProp.Shader.uniforms:
            if case .bytes(let b) = v { s.setWords(b) }
        case AsukaProp.Shader.animated:
            s.animated = v.bool
        default:
            break
        }
        #endif
    }
}
#endif
