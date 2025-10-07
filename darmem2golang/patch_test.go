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
	"encoding/binary"
	"golang.org/x/crypto/blake2b"
	"testing"
)

func TestDarmemApplySmall(t *testing.T) {
	diff := NewDiff(ConfigDiff{
		Lanes: 8,
	})
	if diff == nil {
		t.Error("Expected non-nil Darmem2Diff instance")
		return
	}

	old := make([]byte, 8*1024*1024) // 8 MB
	h, _ := blake2b.NewXOF(uint32(len(old)), []byte("darmem2"))
	h.Read(old)
	new := make([]byte, 8*1024*1024) // 8 MB
	copy(new, old)

	for i := 0; i < 1200; i++ {
		pos := i * 34 % len(old)
		if old[pos] == 1 {
			new[pos+1] = old[pos] + 1
		}
		new[pos] = old[pos] + 1
	}

	patch, err := diff.Generate(old, new, nil)
	if err != nil {
		t.Errorf("Expected no error, got %v", err)
		return
	}

	patcher := NewPatcher()

	result, err := patcher.Apply(old, patch)
	if err != nil {
		t.Errorf("Expected no error, got %v", err)
		return
	}

	if len(result) != len(new) {
		t.Errorf("Expected result length %d, got %d", len(new), len(result))
		return
	}

	if !bytes.Equal(result, new) {
		t.Errorf("Expected result to be equal to new data, but they differ")
		return
	}
}

func BenchmarkDarmemApplySmall(b *testing.B) {
	diff := NewDiff(ConfigDiff{})
	old := make([]byte, 8*1024*1024) // 8 MB
	h, _ := blake2b.NewXOF(uint32(len(old)), []byte("darmem2"))
	h.Read(old)
	newData := make([]byte, 8*1024*1024)
	copy(newData, old)

	for i := 0; i < 1200; i++ {
		pos := i * 34 % len(old)
		if old[pos] == 1 {
			newData[pos+1] = 1
		}
		newData[pos] = 1
	}

	patch, err := diff.Generate(old, newData, nil)
	if err != nil {
		b.Fatalf("Generate failed: %v", err)
	}

	patcher := NewPatcher()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Use a fresh copy of old for each iteration
		orig := make([]byte, len(old))
		copy(orig, old)
		_, err := patcher.Apply(orig, patch)
		if err != nil {
			b.Fatalf("Apply failed: %v", err)
		}
	}
}

func FuzzDarmemApply(f *testing.F) {
	seed := make([]byte, 10000)
	seed[0] = 'd'                                        // Patch flag
	seed[1] = 0x01                                       // Patch version
	seed[2] = (1 << 4) - 1                               // Number of lane combinations
	seed[3] = 0                                          // Reserved
	binary.LittleEndian.PutUint32(seed[4:], 4)           // Number of workers
	binary.LittleEndian.PutUint32(seed[8:], 8*1024*1024) // Original data size
	f.Add(seed)

	// Define the fuzz target
	f.Fuzz(func(t *testing.T, patch []byte) {
		// Skip if patch is too small to contain header
		if len(patch) < 12 {
			return
		}

		// Create fresh data for each iteration
		old := make([]byte, 8*1024*1024)
		h, _ := blake2b.NewXOF(uint32(len(old)), []byte("darmem2"))
		h.Read(old)
		originalCopy := make([]byte, len(old))
		copy(originalCopy, old)

		// Set required patch header values
		patch[0] = 'd'                                             // Patch flag
		patch[1] = 0x01                                            // Patch version
		patch[2] = (1 << 4) - 1                                    // Number of lane combinations
		patch[3] = 0                                               // Reserved
		binary.LittleEndian.PutUint32(patch[4:], 4)                // Number of workers
		binary.LittleEndian.PutUint32(patch[8:], uint32(len(old))) // Original data size

		patcher := NewPatcher()
		_, _ = patcher.Apply(old, patch)
	})
}
