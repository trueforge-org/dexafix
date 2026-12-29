package matlive

import (
	"encoding/binary"
	"math/bits"
	"testing"
)

// referenceSipHash is a second SipHash-2-4 written here from the Aumasson-Bernstein pseudocode,
// as an independent oracle: the tests make expected tags with it and never with the package's
// siphash24. It is first checked against the published SipHash-2-4 vectors below.
func referenceSipHash(key [16]byte, msg []byte) uint64 {
	k0 := binary.LittleEndian.Uint64(key[0:8])
	k1 := binary.LittleEndian.Uint64(key[8:16])
	v0 := uint64(0x736f6d6570736575) ^ k0
	v1 := uint64(0x646f72616e646f6d) ^ k1
	v2 := uint64(0x6c7967656e657261) ^ k0
	v3 := uint64(0x7465646279746573) ^ k1
	step := func() {
		v0 += v1
		v1 = bits.RotateLeft64(v1, 13) ^ v0
		v0 = bits.RotateLeft64(v0, 32)
		v2 += v3
		v3 = bits.RotateLeft64(v3, 16) ^ v2
		v0 += v3
		v3 = bits.RotateLeft64(v3, 21) ^ v0
		v2 += v1
		v1 = bits.RotateLeft64(v1, 17) ^ v2
		v2 = bits.RotateLeft64(v2, 32)
	}
	n := len(msg)
	for i := 0; i+8 <= n; i += 8 {
		m := binary.LittleEndian.Uint64(msg[i : i+8])
		v3 ^= m
		step()
		step()
		v0 ^= m
	}
	var b uint64
	for i := (n / 8) * 8; i < n; i++ {
		b |= uint64(msg[i]) << (8 * uint(i%8))
	}
	b |= uint64(n&0xff) << 56
	v3 ^= b
	step()
	step()
	v0 ^= b
	v2 ^= 0xff
	step()
	step()
	step()
	step()
	return v0 ^ v1 ^ v2 ^ v3
}

// The published SipHash-2-4 test vectors (Aumasson and Bernstein, vectors.h): key 00..0f and
// messages 00 01 .. (n-1), lengths 0 to 15.
var sipHashVectors = []struct {
	n    int
	want uint64
}{
	{0, 0x726fdb47dd0e0e31},
	{1, 0x74f839c593dc67fd},
	{2, 0x0d6c8009d9a94f5a},
	{3, 0x85676696d7fb7e2d},
	{4, 0xcf2794e0277187b7},
	{5, 0x18765564cd99a68d},
	{6, 0xcbc9466e58fee3ce},
	{7, 0xab0200f58b01d137},
	{8, 0x93f5f5799a932462},
	{9, 0x9e0082df0ba9e4b0},
	{10, 0x7a5dbbc594ddb9f3},
	{11, 0xf4b32f46226bada7},
	{12, 0x751e8fbc860ee5fb},
	{13, 0x14ea5627c0843d90},
	{14, 0xf723ca908e7af2ee},
	{15, 0xa129ca6149be45e5},
}

func TestSipHash24MatchesThePublishedVectors(t *testing.T) {
	var key Key
	for i := range key {
		key[i] = byte(i)
	}
	for _, v := range sipHashVectors {
		msg := make([]byte, v.n)
		for i := range msg {
			msg[i] = byte(i)
		}
		if got := siphash24(key, msg); got != v.want {
			t.Errorf("siphash24 length %d = %#016x, want %#016x", v.n, got, v.want)
		}
		if got := referenceSipHash([16]byte(key), msg); got != v.want {
			t.Errorf("referenceSipHash length %d = %#016x, want %#016x", v.n, got, v.want)
		}
	}
}

func TestSipHash24MatchesTheReferenceOnLongerMessages(t *testing.T) {
	key := Key{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}
	for n := 0; n <= 100; n++ {
		msg := make([]byte, n)
		for i := range msg {
			msg[i] = byte(i*37 + 11)
		}
		if got, want := siphash24(key, msg), referenceSipHash([16]byte(key), msg); got != want {
			t.Fatalf("length %d: siphash24 %#016x, reference %#016x", n, got, want)
		}
	}
}
