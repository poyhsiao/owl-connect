package productivity

import (
	"encoding/binary"
	"encoding/hex"
	"math/bits"
)

// SM3 (GB/T 32905-2016), implemented in pure Go for the sm3 signatureAlgorithm
// credential option; Go's standard library has no SM3 digest.

var sfExpressSM3IV = [8]uint32{
	0x7380166f, 0x4914b2b9, 0x172442d7, 0xda8a0600,
	0xa96f30bc, 0x163138aa, 0xe38dee4d, 0xb0fb0e4e,
}

func sfExpressSM3P0(x uint32) uint32 {
	return x ^ bits.RotateLeft32(x, 9) ^ bits.RotateLeft32(x, 17)
}

func sfExpressSM3P1(x uint32) uint32 {
	return x ^ bits.RotateLeft32(x, 15) ^ bits.RotateLeft32(x, 23)
}

// sfExpressSM3Hex returns the lowercase 64-character SM3 digest of UTF-8 text.
func sfExpressSM3Hex(message string) string {
	data := []byte(message)
	bitLength := uint64(len(data)) * 8
	paddedLength := ((len(data) + 9 + 63) / 64) * 64
	padded := make([]byte, paddedLength)
	copy(padded, data)
	padded[len(data)] = 0x80
	binary.BigEndian.PutUint64(padded[paddedLength-8:], bitLength)

	state := sfExpressSM3IV
	for offset := 0; offset < paddedLength; offset += 64 {
		var w [68]uint32
		for i := range 16 {
			w[i] = binary.BigEndian.Uint32(padded[offset+i*4:])
		}
		for i := 16; i < 68; i++ {
			w[i] = sfExpressSM3P1(w[i-16]^w[i-9]^bits.RotateLeft32(w[i-3], 15)) ^
				bits.RotateLeft32(w[i-13], 7) ^ w[i-6]
		}

		a, b, c, d, e, f, g, h := state[0], state[1], state[2], state[3], state[4], state[5], state[6], state[7]
		for round := range 64 {
			constant := uint32(0x79cc4519)
			ff := a ^ b ^ c
			gg := e ^ f ^ g
			if round >= 16 {
				constant = 0x7a879d8a
				ff = (a & b) | (a & c) | (b & c)
				gg = (e & f) | (^e & g)
			}
			constant = bits.RotateLeft32(constant, round%32)
			rotatedA := bits.RotateLeft32(a, 12)
			ss1 := bits.RotateLeft32(rotatedA+e+constant, 7)
			ss2 := ss1 ^ rotatedA
			tt1 := ff + d + ss2 + (w[round] ^ w[round+4])
			tt2 := gg + h + ss1 + w[round]

			d = c
			c = bits.RotateLeft32(b, 9)
			b = a
			a = tt1
			h = g
			g = bits.RotateLeft32(f, 19)
			f = e
			e = sfExpressSM3P0(tt2)
		}

		state[0] ^= a
		state[1] ^= b
		state[2] ^= c
		state[3] ^= d
		state[4] ^= e
		state[5] ^= f
		state[6] ^= g
		state[7] ^= h
	}

	var digest [32]byte
	for i, word := range state {
		binary.BigEndian.PutUint32(digest[i*4:], word)
	}
	return hex.EncodeToString(digest[:])
}
