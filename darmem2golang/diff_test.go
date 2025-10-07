/*
 * Copyright (c) 2025 Lucas Rodrigues (Inkeliz)
 *
 * Redistribution and use in source and binary forms, with or without modification, are permitted provided that the following conditions are met:
 *
 * 1. Redistributions of source code must retain the above copyright notice, this list of conditions and the following disclaimer.
 *
 * 2. Redistributions in binary form must reproduce the above copyright notice, this list of conditions and the following disclaimer in the documentation and/or other materials provided with the distribution.
 *
 * 3. Neither the name of the copyright holder nor the names of its contributors may be used to endorse or promote products derived from this software without specific prior written permission.
 *
 * THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS “AS IS” AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
 */

package darmem2

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"github.com/balacode/go-delta"
	"github.com/gabstv/go-bsdiff/pkg/bsdiff"
	"github.com/klauspost/compress/zstd"
	"golang.org/x/crypto/blake2b"
	"testing"
)

func TestNonPowerOfTwoWorkers(t *testing.T) {
	// Test with a non-power-of-two number of workers
	workersCount := uint16(10) // Non-power-of-two
	generator := NewDiff(ConfigDiff{Workers: workersCount})

	if len(generator.workers) != 8 { // Should round down to the nearest power of two
		t.Errorf("Expected 8 workers, got %d", len(generator.workers))
	}
}

func TestNonCompatibleSize(t *testing.T) {
	diff := NewDiff(ConfigDiff{})
	if diff == nil {
		t.Error("Expected non-nil Darmem2Diff instance")
		return
	}

	old := []byte("test data")
	new := []byte("test+data")

	_, err := diff.Generate(old, new, nil)
	if !errors.Is(err, ErrIncompatibleLength) {
		t.Errorf("Expected error %v, got %v", ErrIncompatibleLength, err)
	}
}

func TestCompatibleSize(t *testing.T) {
	diff := NewDiff(ConfigDiff{})
	if diff == nil {
		t.Error("Expected non-nil Darmem2Diff instance")
		return
	}

	{
		old := make([]byte, int(diff.lanes)*len(diff.workers))
		new := make([]byte, int(diff.lanes)*len(diff.workers))

		_, err := diff.Generate(old, new, nil)
		if err != nil {
			t.Errorf("Expected no error, got %v", err)
			return
		}
	}

	{
		_8mb := 8 * 1024 * 1024
		oldx := make([]byte, _8mb)
		newx := make([]byte, _8mb)

		patch, err := diff.Generate(oldx, newx, nil)
		if err != nil {
			t.Errorf("Expected no error, got %v", err)
			return
		}
		if len(patch) != 12+(int(diff.lanes)*len(diff.workers)*4) {
			t.Errorf("Expected empty patch, got %d bytes", len(patch))
		}
	}
}

func BenchmarkDarmem2DiffNoChange(b *testing.B) {
	diff := NewDiff(ConfigDiff{})
	if diff == nil {
		b.Error("Expected non-nil Darmem2Diff instance")
		return
	}

	old := make([]byte, 8*1024*1024) // 8 MB
	new := make([]byte, 8*1024*1024) // 8 MB

	var patch []byte
	var err error
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		patch, err = diff.Generate(old, new, nil)
		if err != nil {
			b.Errorf("Expected no error, got %v", err)
			return
		}
	}

	fmt.Print("Patch size: ", len(patch), " bytes\n")
}

func BenchmarkDarmem2DiffSingleByteChange(b *testing.B) {
	diff := NewDiff(ConfigDiff{})
	if diff == nil {
		b.Error("Expected non-nil Darmem2Diff instance")
		return
	}

	old := make([]byte, 8*1024*1024) // 8 MB
	h, _ := blake2b.NewXOF(uint32(len(old)), []byte("darmem2"))
	h.Read(old)
	new := make([]byte, 8*1024*1024) // 8 MB
	copy(new, old)

	new[len(new)/2] = 0xFF // Change a single byte in the middle

	var patch []byte
	var err error
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		patch, err = diff.Generate(old, new, nil)
		if err != nil {
			b.Errorf("Expected no error, got %v", err)
			return
		}
	}

	fmt.Print("Patch size: ", len(patch), " bytes\n")
}

func BenchmarkGoDelta2DiffSingleByteChange(b *testing.B) {
	old := make([]byte, 8*1024*1024) // 8 MB
	h, _ := blake2b.NewXOF(uint32(len(old)), []byte("darmem2"))
	h.Read(old)
	new := make([]byte, 8*1024*1024) // 8 MB
	copy(new, old)

	new[len(new)/2] = 0xFF // Change a single byte in the middle

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d := delta.Make(old, new)

		fmt.Print("GoDelta Patch size: ", len(d.Bytes()), " bytes\n")
	}
}

func BenchmarkGoBSDDIFFSingleByteChange(b *testing.B) {
	old := make([]byte, 8*1024*1024) // 8 MB
	h, _ := blake2b.NewXOF(uint32(len(old)), []byte("darmem2"))
	h.Read(old)
	new := make([]byte, 8*1024*1024) // 8 MB
	copy(new, old)

	new[len(new)/2] = 0xFF // Change a single byte in the middle

	w := &bytes.Buffer{}
	w.Grow(len(new))

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w.Reset()
		if err := bsdiff.Reader(bytes.NewReader(old), bytes.NewReader(new), w); err != nil {
			b.Errorf("Expected no error during bsdiff, got %v", err)
			return
		}

		fmt.Print("GoBSDDIFF Patch size: ", w.Len(), " bytes\n")
	}
}

func BenchmarkDarmem2DiffSmallChange(b *testing.B) {
	diff := NewDiff(ConfigDiff{})
	if diff == nil {
		b.Error("Expected non-nil Darmem2Diff instance")
		return
	}

	old := make([]byte, 8*1024*1024) // 8 MB
	h, _ := blake2b.NewXOF(uint32(len(old)), []byte("darmem2"))
	h.Read(old)
	new := make([]byte, 8*1024*1024) // 8 MB
	copy(new, old)

	// Introduce a small change
	for i := 0; i < 1200; i++ {
		// at "random position" jumps
		pos := i * 34 % len(old)
		new[pos] = 1
	}

	b.ReportAllocs()
	b.ResetTimer()
	var patch []byte
	var err error
	for i := 0; i < b.N; i++ {
		patch, err = diff.Generate(old, new, nil)
		if err != nil {
			b.Errorf("Expected no error, got %v", err)
			return
		}
	}

	fmt.Print("Patch size: ", len(patch), " bytes\n")
	fmt.Print("Patch content: ", patch, "...\n") // Print first 100 bytes of the patch
}

func BenchmarkDarmem2DiffMediumChange(b *testing.B) {
	diff := NewDiff(ConfigDiff{
		Lanes: 2,
	})
	if diff == nil {
		b.Error("Expected non-nil Darmem2Diff instance")
		return
	}

	old := make([]byte, 8*1024*1024) // 8 MB
	h, _ := blake2b.NewXOF(uint32(len(old)), []byte("darmem2"))
	h.Read(old)
	new := make([]byte, 8*1024*1024) // 8 MB
	copy(new, old)

	// Introduce a small change
	pos := 1
	for i := 0; i < 50000; i++ {
		// at "random position" jumps
		if old[pos%len(old)]%1 == 0 {
			pos = pos + i + (3 * (int(old[pos%len(old)]) % 6))
		} else {
			pos += 1
		}
		new[pos%len(old)] = byte(i) % 255
	}
	b.ReportAllocs()
	b.ResetTimer()
	var patch []byte
	var err error
	for i := 0; i < b.N; i++ {
		patch, err = diff.Generate(old, new, nil)
		if err != nil {
			b.Errorf("Expected no error, got %v", err)
			return
		}
	}
	fmt.Print("Patch size: ", len(patch), " bytes\n")
}

func BenchmarkDarmem2DiffMediumChange_Alloc(b *testing.B) {
	old := make([]byte, 8*1024*1024) // 8 MB
	h, _ := blake2b.NewXOF(uint32(len(old)), []byte("darmem2"))
	h.Read(old)
	new := make([]byte, 8*1024*1024) // 8 MB
	copy(new, old)

	// Introduce a small change
	pos := 1
	for i := 0; i < 50000; i++ {
		// at "random position" jumps
		if old[pos%len(old)]%1 == 0 {
			pos = pos + i + (3 * (int(old[pos%len(old)]) % 6))
		} else {
			pos += 1
		}
		new[pos%len(old)] = byte(i) % 255
	}
	b.ReportAllocs()
	b.ResetTimer()
	var patch []byte
	var err error
	for i := 0; i < b.N; i++ {
		diff := NewDiff(ConfigDiff{})
		if diff == nil {
			b.Error("Expected non-nil Darmem2Diff instance")
			return
		}

		patch, err = diff.Generate(old, new, nil)
		if err != nil {
			b.Errorf("Expected no error, got %v", err)
			return
		}
	}
	fmt.Print("Patch size: ", len(patch), " bytes\n")
}

func BenchmarkGoDelta2DiffMediumChange(b *testing.B) {
	old := make([]byte, 8*1024*1024) // 8 MB
	h, _ := blake2b.NewXOF(uint32(len(old)), []byte("darmem2"))
	h.Read(old)
	new := make([]byte, 8*1024*1024) // 8 MB
	copy(new, old)

	// Introduce a small change
	pos := 1
	for i := 0; i < 50000; i++ {
		// at "random position" jumps
		pos = pos + i + (3 * (int(old[pos%len(old)]) % 6))
		new[pos%len(old)] = byte(i) % 255
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d := delta.Make(old, new)

		fmt.Print("GoDelta Patch size: ", len(d.Bytes()), " bytes\n")
	}
}

func BenchmarkGoBSDDIFFMediumChange(b *testing.B) {
	diff := NewDiff(ConfigDiff{})
	if diff == nil {
		b.Error("Expected non-nil Darmem2Diff instance")
		return
	}

	old := make([]byte, 8*1024*1024) // 8 MB
	h, _ := blake2b.NewXOF(uint32(len(old)), []byte("darmem2"))
	h.Read(old)
	new := make([]byte, 8*1024*1024) // 8 MB
	copy(new, old)

	// Introduce a small change
	pos := 1
	for i := 0; i < 50000; i++ {
		// at "random position" jumps
		pos = pos + i + (3 * (int(old[pos%len(old)]) % 6))
		new[pos%len(old)] = byte(i) % 255
	}

	w := &bytes.Buffer{}
	w.Grow(len(new))

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w.Reset()
		if err := bsdiff.Reader(bytes.NewReader(old), bytes.NewReader(new), w); err != nil {
			b.Errorf("Expected no error during bsdiff, got %v", err)
			return
		}

		fmt.Print("GoBSDDIFF Patch size: ", w.Len(), " bytes\n")
	}
}

func BenchmarkDarmem2Diff_ZLibMediumChange(b *testing.B) {
	diff := NewDiff(ConfigDiff{})
	if diff == nil {
		b.Error("Expected non-nil Darmem2Diff instance")
		return
	}

	old := make([]byte, 8*1024*1024) // 8 MB
	h, _ := blake2b.NewXOF(uint32(len(old)), []byte("darmem2"))
	h.Read(old)
	new := make([]byte, 8*1024*1024) // 8 MB
	copy(new, old)

	// Introduce a small change
	pos := 1
	for i := 0; i < 50000; i++ {
		// at "random position" jumps
		pos = pos + i + (3 * (int(old[pos%len(old)]) % 6))
		new[pos%len(old)] = byte(i) % 255
	}
	b.ReportAllocs()
	b.ResetTimer()
	var patch []byte
	var patchZLib []byte
	var err error
	var buf bytes.Buffer
	buf.Grow(len(new)) // Preallocate buffer for zlib compression
	for i := 0; i < b.N; i++ {
		patch, err = diff.Generate(old, new, nil)
		if err != nil {
			b.Errorf("Expected no error, got %v", err)
			return
		}
		buf.Reset()
		w, _ := zlib.NewWriterLevel(&buf, zlib.BestSpeed)
		_, err = w.Write(patch)
		if err != nil {
			b.Errorf("Expected no error during zlib write, got %v", err)
			return
		}
		w.Close()
		patchZLib = buf.Bytes()
	}
	fmt.Print("Patch size: ", len(patch), " bytes\n", "ZLib Patch size: ", len(patchZLib), " bytes\n")
}

func BenchmarkDarmem2Diff_ZSTDMediumChange(b *testing.B) {
	diff := NewDiff(ConfigDiff{})
	if diff == nil {
		b.Error("Expected non-nil Darmem2Diff instance")
		return
	}

	old := make([]byte, 8*1024*1024) // 8 MB
	h, _ := blake2b.NewXOF(uint32(len(old)), []byte("darmem2"))
	h.Read(old)
	new := make([]byte, 8*1024*1024) // 8 MB
	copy(new, old)

	// Introduce a small change
	pos := 1
	for i := 0; i < 50000; i++ {
		// at "random position" jumps
		pos = pos + i + (3 * (int(old[pos%len(old)]) % 6))
		new[pos%len(old)] = byte(i) % 255
	}

	b.ReportAllocs()
	b.ResetTimer()
	var patch []byte
	var patchZLib []byte
	var err error
	var buf bytes.Buffer
	buf.Grow(len(new)) // Preallocate buffer for zlib compression
	for i := 0; i < b.N; i++ {
		patch, err = diff.Generate(old, new, nil)
		if err != nil {
			b.Errorf("Expected no error, got %v", err)
			return
		}
		buf.Reset()
		w, _ := zstd.NewWriter(&buf, zstd.WithEncoderLevel(zstd.SpeedFastest))
		_, err = w.Write(patch)
		if err != nil {
			b.Errorf("Expected no error during zlib write, got %v", err)
			return
		}
		w.Close()
		patchZLib = buf.Bytes()
	}
	fmt.Print("Patch size: ", len(patch), " bytes\n", "ZLib Patch size: ", len(patchZLib), " bytes\n")
}

func BenchmarkGoDelta2DZLibOnly(b *testing.B) {
	old := make([]byte, 8*1024*1024) // 8 MB
	h, _ := blake2b.NewXOF(uint32(len(old)), []byte("darmem2"))
	h.Read(old)

	var buf bytes.Buffer
	buf.Grow(len(old))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf.Reset()
		w, _ := zlib.NewWriterLevel(&buf, zlib.BestSpeed)
		_, err := w.Write(old)
		if err != nil {
			b.Errorf("Expected no error during zlib write, got %v", err)
			return
		}
		w.Close()
	}
}

func BenchmarkGoDelta2DZSTDOnly(b *testing.B) {
	old := make([]byte, 8*1024*1024) // 8 MB
	h, _ := blake2b.NewXOF(uint32(len(old)), []byte("darmem2"))
	h.Read(old)

	var buf bytes.Buffer
	buf.Grow(len(old))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf.Reset()
		w, _ := zstd.NewWriter(&buf, zstd.WithEncoderLevel(zstd.SpeedFastest))
		_, err := w.Write(old)
		if err != nil {
			b.Errorf("Expected no error during zlib write, got %v", err)
			return
		}
		w.Close()
	}

	fmt.Print("ZSTD Patch size: ", buf.Len(), " bytes\n")
}
