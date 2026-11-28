package dev.asuka

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.io.ByteArrayOutputStream
import java.nio.ByteBuffer
import java.nio.ByteOrder

// A compiled shader's code as the core sends it (internal/shadercode's
// Encode), read: the AGSL, the lanes the host sets (an effect's content's
// size among them) and the uniforms packed from the lanes.
class ShaderCodeTest {
    private class Enc {
        val out = ByteArrayOutputStream()
        fun u32(v: Int) { out.write(ByteBuffer.allocate(4).order(ByteOrder.LITTLE_ENDIAN).putInt(v).array()) }
        fun str(s: String) { val b = s.toByteArray(); u32(b.size); out.write(b) }
        fun u8(v: Int) { out.write(v) }
    }

    // Lanes: 0-1 size, 2 scale, 3 Time, 4-11 image sizes (layer: image 3's, lanes 10, 11), 12-13 a vec2, 14 an int.
    private fun code(withLayer: Boolean): ByteBuffer {
        val e = Enc()
        e.str("kage"); e.str("metal"); e.str("half4 main(float2 p) { return half4(0); }")
        val lanes = 15
        e.u32(lanes); e.u32(0); e.u32(2); e.u32(3 + 1)
        e.u32(64); repeat(lanes) { e.u32(it * 4) }
        val us = listOf(Triple(0, 2, 0), Triple(2, 1, 0), Triple(3, 1, 0), Triple(4, 8, 0), Triple(12, 2, 0), Triple(14, 1, 1))
        e.u32(us.size)
        for ((i, u) in us.withIndex()) { e.str("u$i"); e.u32(u.first); e.u32(u.second); e.u8(u.third) }
        if (withLayer) {
            e.str("glsl"); e.str("hlsl"); e.u32(64); repeat(lanes) { e.u32(it * 4) }
            e.str("gl"); e.u32(64); repeat(lanes) { e.u32(it * 4) }
            e.u32(10)
        }
        return ByteBuffer.wrap(e.out.toByteArray())
    }

    private fun f(v: Float) = java.lang.Float.floatToRawIntBits(v)

    @Test
    fun decodesAndPacks() {
        val c = AsukaShaderCode.decode(code(true))!!
        assertEquals("half4 main(float2 p) { return half4(0); }", c.agsl)
        assertEquals(15, c.lanes)
        assertEquals(10, c.layerLane)
        assertEquals(3, c.timeLane)
        assertEquals(6, c.uniformCount)

        val words = IntArray(15)
        words[12] = f(6f); words[13] = f(40f); words[14] = 7
        // A 300 by 96 point box at 2.625 px a point: 787 by 252 px.
        c.setHostLanes(words, 787, 252, 2.625f, 1.5f)
        c.pack(words)
        assertArrayEquals(floatArrayOf(787 / 2.625f, 252 / 2.625f), c.floats(0), 0f)
        assertArrayEquals(floatArrayOf(2.625f), c.floats(1), 0f)
        assertArrayEquals(floatArrayOf(1.5f), c.floats(2), 0f)
        // The content's size in pixels, image 3's of the image sizes.
        assertArrayEquals(floatArrayOf(0f, 0f, 0f, 0f, 0f, 0f, 787f, 252f), c.floats(3), 0f)
        assertArrayEquals(floatArrayOf(6f, 40f), c.floats(4), 0f)
        assertNull(c.floats(5))
        assertArrayEquals(intArrayOf(7), c.ints(5))

        // Packed again into the same arrays: nothing made as uniforms change.
        val before = c.floats(4)
        words[12] = f(8f)
        c.pack(words)
        assertEquals(before, c.floats(4))
        assertArrayEquals(floatArrayOf(8f, 40f), c.floats(4), 0f)
    }

    @Test
    fun olderCodeHasNoLayer() {
        val c = AsukaShaderCode.decode(code(false))!!
        assertEquals(-1, c.layerLane)
        val words = IntArray(15)
        c.setHostLanes(words, 100, 50, 2f, 0f)
        assertEquals(0, words[10])
    }

    @Test
    fun cutShort() {
        val b = code(true)
        val cut = ByteBuffer.wrap(b.array().copyOf(30))
        assertNull(AsukaShaderCode.decode(cut))
    }
}
