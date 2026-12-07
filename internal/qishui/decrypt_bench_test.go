package qishui

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"testing"
)

func BenchmarkDecryptAudio1MB(b *testing.B) {
	key := []byte("synthetic-key-16")
	iv := []byte("nonce-01")
	plain := bytes.Repeat([]byte("0123456789abcdef"), 65536) // 1 MiB
	encrypted := bytes.Clone(plain)
	block, err := aes.NewCipher(key)
	if err != nil {
		b.Fatal(err)
	}
	initial := make([]byte, aes.BlockSize)
	copy(initial, iv)
	cipher.NewCTR(block, initial).XORKeyStream(encrypted, encrypted)

	ftyp := boxBytes("ftyp", []byte("isom"))
	mdat := boxBytes("mdat", encrypted)
	stbl := boxBytes("stbl",
		boxBytes("stsd", words(0, 1), boxBytes("enca", make([]byte, 28), boxBytes("sinf"))),
		boxBytes("stsz", words(0, uint32(len(plain)), 1)),
		boxBytes("stsc", words(0, 1, 1, 1, 1)),
		boxBytes("stco", words(0, 1, uint32(len(ftyp)+8))),
		boxBytes("senc", words(0, 1), iv))
	source := bytes.Join([][]byte{ftyp, mdat, boxBytes("moov", boxBytes("trak", boxBytes("mdia", boxBytes("minf", stbl))))}, nil)
	authKey := hex.EncodeToString(key)

	b.SetBytes(int64(len(source)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		out, _, err := decryptAudio(source, authKey)
		if err != nil || len(out) == 0 {
			b.Fatalf("decrypt failed: err=%v len=%d", err, len(out))
		}
	}
}
