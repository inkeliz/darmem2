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
	"encoding/binary"
	"runtime"
	"sync"
	"unsafe"
)

type Diff struct {
	wait    *sync.WaitGroup
	mutex   *sync.Mutex
	workers []chan [2][]byte

	resultsIndexes [][][]byte
	resultsBytes   [][][]byte

	lanes uint8
}

// ConfigDiff holds the configuration for creating a new Diff instance.
type ConfigDiff struct {
	// LanesCount specifies the number of lanes to use for processing, MUST be
	// between [1, 2, 4, 8].
	Lanes uint8
	// WorkersCount specifies the number of worker goroutines to use.
	// If WorkersCount is less than or equal to 0, it defaults to the number of CPU cores.
	// It must be a power of 2 (1, 2, 4, 8, 16, etc.).
	Workers uint16
}

// NewDiff creates a new Diff instance with the specified number of lanes, workers, and chunk size.
//
// If workersCount is less than or equal to 0, it defaults to the number of CPU cores.
// If workersCount is not power of 2, it will be rounded up to the previous power of 2.
//
// The maximum lanes are determined based on the architecture capabilities (e.g., AVX2, SSE2, NEON, MSA).
func NewDiff(config ConfigDiff) *Diff {
	workersCount := int(config.Workers)
	if workersCount <= 0 {
		workersCount = runtime.NumCPU()
	}
	if workersCount&(workersCount-1) != 0 {
		power := 1
		for power < workersCount {
			power <<= 1
		}
		workersCount = power >> 1
	}
	if workersCount < 1 {
		workersCount = 1
	}

	lanesCount := config.Lanes
	if lanesCount&(lanesCount-1) != 0 {
		power := uint8(1)
		for power < lanesCount {
			power <<= 1
		}
		lanesCount = power >> 1
	}
	if lanesCount <= 0 {
		lanesCount = 4 // Default to 4 lanes
	}
	if lanesCount > 8 {
		lanesCount = 8 // Maximum lanes supported
	}

	d := &Diff{
		workers:        make([]chan [2][]byte, workersCount),
		resultsIndexes: make([][][]byte, workersCount),
		resultsBytes:   make([][][]byte, workersCount),
		lanes:          lanesCount,
		wait:           &sync.WaitGroup{},
		mutex:          &sync.Mutex{},
	}

	for i := range d.workers {
		d.resultsIndexes[i] = make([][]byte, (1<<lanesCount)-1)
		d.resultsBytes[i] = make([][]byte, (1<<lanesCount)-1)
	}

	for i := range d.workers {
		i := i

		c := make(chan [2][]byte, 1)
		d.workers[i] = c
		go d.worker(i, c)
	}

	return d
}

// Generate generates a patch string based on the differences between old and new byte slices.
// The result can be retrieved using the Read method.
//
// If the result is larger than the new byte slice, it will return an error (ErrPatchLargerThanNew).
//
// The size must be multiple of lanes * threads, otherwise it will return an error.
//
// If patch is not nil, it will be used to store the patch data, it will be resized to fit the result,
// and return the patch data.
// If old and new are different length, an error will be returned.
//
// Note: old and new can't be aliased/overlapped, they MUST be different slices.
func (d *Diff) Generate(old, new []byte, patch []byte) ([]byte, error) {
	size := len(old)
	if size != len(new) {
		return nil, ErrInvalidLength
	}

	d.mutex.Lock()
	defer d.mutex.Unlock()

	split := len(old) / len(d.workers)
	lanesBits := 1 << d.lanes
	if split%int(d.lanes) != 0 {
		return nil, ErrIncompatibleLength
	}

	for i := range d.workers {
		for j := range d.resultsBytes[i] {
			if cap(d.resultsBytes[i][j]) < split {
				d.resultsBytes[i][j] = make([]byte, 0, split/lanesBits)
			} else {
				d.resultsBytes[i][j] = d.resultsBytes[i][j][:0]
			}
		}
		for j := range d.resultsBytes[i] {
			if n := (split / lanesBits) * 2; cap(d.resultsIndexes[i][j]) < n {
				d.resultsIndexes[i][j] = make([]byte, 0, n)
			} else {
				d.resultsIndexes[i][j] = d.resultsIndexes[i][j][:0]
			}
		}
	}

	for _, w := range d.workers {
		d.wait.Add(1)
		w <- [2][]byte{old[:split], new[:split]}
		old, new = old[split:], new[split:]
	}

	d.wait.Wait()

	expectedSize := 0
	for i := range d.workers {
		for j := range d.resultsIndexes[i] {
			expectedSize += len(d.resultsIndexes[i][j])
		}
		for j := range d.resultsBytes[i] {
			expectedSize += len(d.resultsBytes[i][j])
		}
	}

	if expectedSize > size {
		return nil, ErrPatchLargerThanNew
	}

	if patch == nil {
		patch = make([]byte, 0, 8+expectedSize)
	} else {
		if cap(patch) < 8+expectedSize {
			patch = append(patch[:0], make([]byte, 8+expectedSize)...)
		}
		patch = patch[:0]
	}

	patch = append(patch, make([]byte, 12)...)

	patch[0] = 'd'
	patch[1] = 0x01
	patch[2] = (1 << d.lanes) - 1
	patch[3] = 0 // Reserved
	binary.LittleEndian.PutUint32(patch[4:], uint32(len(d.workers)))
	binary.LittleEndian.PutUint32(patch[8:], uint32(size))

	for i := range d.workers {
		workerByteSize := 0
		for j := range d.resultsBytes[i] {
			lenResults := [9]byte{}
			workerByteSize += binary.PutUvarint(lenResults[:], uint64(len(d.resultsBytes[i][j])))
			workerByteSize += len(d.resultsBytes[i][j]) + len(d.resultsIndexes[i][j])
		}

		workerByteSizeHeader := make([]byte, 9)
		workerByteSizeL := binary.PutUvarint(workerByteSizeHeader, uint64(workerByteSize))
		patch = append(patch, workerByteSizeHeader[:workerByteSizeL]...)

		if workerByteSize == 0 {
			continue
		}

		for j := range d.resultsBytes[i] {
			lenResults := [9]byte{}
			lenResultsSizeL := binary.PutUvarint(lenResults[:], uint64(len(d.resultsBytes[i][j])))
			patch = append(patch, lenResults[:lenResultsSizeL]...)
			patch = append(patch, d.resultsBytes[i][j]...)
			patch = append(patch, d.resultsIndexes[i][j]...)
		}
	}

	runtime.KeepAlive(new)
	runtime.KeepAlive(old)

	return patch, nil
}

// worker processes the work for each worker channel.
func (d *Diff) worker(workerIndex int, c chan [2][]byte) {
	switch d.lanes {
	case 1:
		d.worker1(workerIndex, c)
	case 2:
		d.worker2(workerIndex, c)
	case 4:
		d.worker4(workerIndex, c)
	case 8:
		d.worker8(workerIndex, c)
	}
}

func (d *Diff) worker1(workerIndex int, c chan [2][]byte) {
	lastIndexes := [1<<1 - 1]uint64{}
	for work := range c {
		for i := range lastIndexes {
			lastIndexes[i] = 0
		}

		old64H := *(*[3]uintptr)(unsafe.Pointer(&work[0]))
		old64H[1], old64H[2] = old64H[1]/1, old64H[2]/1
		old64 := *(*[][1]byte)(unsafe.Pointer(&old64H))

		new64H := *(*[3]uintptr)(unsafe.Pointer(&work[1]))
		new64H[1], new64H[2] = new64H[1]/1, new64H[2]/1
		new64 := *(*[][1]byte)(unsafe.Pointer(&new64H))

		for i := range old64 {
			if new64[i][0] == old64[i][0] {
				continue
			}

			const lut = 0
			offset := uint64(i) - lastIndexes[lut]
			lastIndexes[lut] = uint64(i)

			sv := [9]byte{}
			svSize := binary.PutUvarint(sv[:], offset)

			d.resultsIndexes[workerIndex][lut] = append(d.resultsIndexes[workerIndex][lut], sv[:svSize]...)
			d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][0])
		}

		d.wait.Done()
	}
}

func (d *Diff) worker2(workerIndex int, c chan [2][]byte) {
	lastIndexes := [1<<2 - 1]uint64{}
	for work := range c {
		for i := range lastIndexes {
			lastIndexes[i] = 0
		}

		old64H := *(*[3]uintptr)(unsafe.Pointer(&work[0]))
		old64H[1], old64H[2] = old64H[1]/8, old64H[2]/8
		old64 := *(*[][8]byte)(unsafe.Pointer(&old64H))

		new64H := *(*[3]uintptr)(unsafe.Pointer(&work[1]))
		new64H[1], new64H[2] = new64H[1]/8, new64H[2]/8
		new64 := *(*[][8]byte)(unsafe.Pointer(&new64H))

		for i := range old64 {
			mask := byte(0)
			if new64[i][0] != old64[i][0] {
				mask |= 0b00000001 // First byte changed
			}
			if new64[i][1] != old64[i][1] {
				mask |= 0b00000010 // Second byte changed
			}
			if new64[i][2] != old64[i][2] {
				mask |= 0b00000100 // Third byte changed
			}
			if new64[i][3] != old64[i][3] {
				mask |= 0b00001000 // Fourth byte changed
			}
			if new64[i][4] != old64[i][4] {
				mask |= 0b00010000 // Fifth byte changed
			}
			if new64[i][5] != old64[i][5] {
				mask |= 0b00100000 // Sixth byte changed
			}
			if new64[i][6] != old64[i][6] {
				mask |= 0b01000000 // Seventh byte changed
			}
			if new64[i][7] != old64[i][7] {
				mask |= 0b10000000 // Eighth byte changed
			}

			if mask == 0 {
				continue // Likely
			}

			if mask := (mask & 0b00000011) >> 0; mask != 0 {
				lut := mask - 1
				offset := uint64(i*4) - lastIndexes[lut]
				lastIndexes[lut] = uint64(i * 4)

				sv := [9]byte{}
				svSize := binary.PutUvarint(sv[:], offset)

				d.resultsIndexes[workerIndex][lut] = append(d.resultsIndexes[workerIndex][lut], sv[:svSize]...)

				if (mask & 0b0001) == 0b0001 {
					d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][0])
				}
				if (mask & 0b0010) == 0b0010 {
					d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][1])
				}
			}

			if mask := (mask & 0b00001100) >> 2; mask != 0 {
				lut := mask - 1
				offset := uint64(i*4+1) - lastIndexes[lut]
				lastIndexes[lut] = uint64(i*4 + 1)

				sv := [9]byte{}
				svSize := binary.PutUvarint(sv[:], offset)

				d.resultsIndexes[workerIndex][lut] = append(d.resultsIndexes[workerIndex][lut], sv[:svSize]...)

				if (mask & 0b0001) == 0b0001 {
					d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][2])
				}
				if (mask & 0b0010) == 0b0010 {
					d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][3])
				}
			}

			if mask := (mask & 0b00110000) >> 4; mask != 0 {
				lut := mask - 1
				offset := uint64(i*4+2) - lastIndexes[lut]
				lastIndexes[lut] = uint64(i*4 + 2)

				sv := [9]byte{}
				svSize := binary.PutUvarint(sv[:], offset)

				d.resultsIndexes[workerIndex][lut] = append(d.resultsIndexes[workerIndex][lut], sv[:svSize]...)

				if (mask & 0b0001) == 0b0001 {
					d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][4])
				}
				if (mask & 0b0010) == 0b0010 {
					d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][5])
				}
			}

			if mask := (mask & 0b11000000) >> 6; mask != 0 {
				lut := mask - 1
				offset := uint64(i*4+3) - lastIndexes[lut]
				lastIndexes[lut] = uint64(i*4 + 3)

				sv := [9]byte{}
				svSize := binary.PutUvarint(sv[:], offset)

				d.resultsIndexes[workerIndex][lut] = append(d.resultsIndexes[workerIndex][lut], sv[:svSize]...)

				if (mask & 0b0001) == 0b0001 {
					d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][6])
				}
				if (mask & 0b0010) == 0b0010 {
					d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][7])
				}
			}
		}

		d.wait.Done()
	}
}

func (d *Diff) worker4(workerIndex int, c chan [2][]byte) {
	lastIndexes := [1<<4 - 1]uint64{}
	for work := range c {
		for i := range lastIndexes {
			lastIndexes[i] = 0
		}

		old64H := *(*[3]uintptr)(unsafe.Pointer(&work[0]))
		old64H[1], old64H[2] = old64H[1]/8, old64H[2]/8
		old64 := *(*[][8]byte)(unsafe.Pointer(&old64H))

		new64H := *(*[3]uintptr)(unsafe.Pointer(&work[1]))
		new64H[1], new64H[2] = new64H[1]/8, new64H[2]/8
		new64 := *(*[][8]byte)(unsafe.Pointer(&new64H))

		for i := range old64 {
			mask := byte(0)
			if new64[i][0] != old64[i][0] {
				mask |= 0b00000001 // First byte changed
			}
			if new64[i][1] != old64[i][1] {
				mask |= 0b00000010 // Second byte changed
			}
			if new64[i][2] != old64[i][2] {
				mask |= 0b00000100 // Third byte changed
			}
			if new64[i][3] != old64[i][3] {
				mask |= 0b00001000 // Fourth byte changed
			}
			if new64[i][4] != old64[i][4] {
				mask |= 0b00010000 // Fifth byte changed
			}
			if new64[i][5] != old64[i][5] {
				mask |= 0b00100000 // Sixth byte changed
			}
			if new64[i][6] != old64[i][6] {
				mask |= 0b01000000 // Seventh byte changed
			}
			if new64[i][7] != old64[i][7] {
				mask |= 0b10000000 // Eighth byte changed
			}

			if mask == 0 {
				continue // Likely
			}

			if mask := (mask & 0b00001111) >> 0; mask != 0 {
				lut := mask - 1
				offset := uint64(i*2) - lastIndexes[lut]
				lastIndexes[lut] = uint64(i * 2)

				sv := [9]byte{}
				svSize := binary.PutUvarint(sv[:], offset)

				d.resultsIndexes[workerIndex][lut] = append(d.resultsIndexes[workerIndex][lut], sv[:svSize]...)

				if (mask & 0b0001) == 0b0001 {
					d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][0])
				}
				if (mask & 0b0010) == 0b0010 {
					d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][1])
				}
				if (mask & 0b0100) == 0b0100 {
					d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][2])
				}
				if (mask & 0b1000) == 0b1000 {
					d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][3])
				}
			}

			if mask := (mask & 0b11110000) >> 4; mask != 0 {
				lut := mask - 1
				offset := uint64(i*2+1) - lastIndexes[lut]
				lastIndexes[lut] = uint64(i*2 + 1)

				sv := [9]byte{}
				svSize := binary.PutUvarint(sv[:], offset)

				d.resultsIndexes[workerIndex][lut] = append(d.resultsIndexes[workerIndex][lut], sv[:svSize]...)

				if (mask & 0b0001) == 0b0001 {
					d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][4])
				}
				if (mask & 0b0010) == 0b0010 {
					d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][5])
				}
				if (mask & 0b0100) == 0b0100 {
					d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][6])
				}
				if (mask & 0b1000) == 0b1000 {
					d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][7])
				}
			}
		}

		d.wait.Done()
	}
}

func (d *Diff) worker8(workerIndex int, c chan [2][]byte) {
	lastIndexes := [1<<8 - 1]uint64{}
	for work := range c {
		for i := range lastIndexes {
			lastIndexes[i] = 0
		}

		old64H := *(*[3]uintptr)(unsafe.Pointer(&work[0]))
		old64H[1], old64H[2] = old64H[1]/8, old64H[2]/8
		old64 := *(*[][8]byte)(unsafe.Pointer(&old64H))

		new64H := *(*[3]uintptr)(unsafe.Pointer(&work[1]))
		new64H[1], new64H[2] = new64H[1]/8, new64H[2]/8
		new64 := *(*[][8]byte)(unsafe.Pointer(&new64H))

		for i := range old64 {
			mask := byte(0)
			if new64[i][0] != old64[i][0] {
				mask |= 0b00000001 // First byte changed
			}
			if new64[i][1] != old64[i][1] {
				mask |= 0b00000010 // Second byte changed
			}
			if new64[i][2] != old64[i][2] {
				mask |= 0b00000100 // Third byte changed
			}
			if new64[i][3] != old64[i][3] {
				mask |= 0b00001000 // Fourth byte changed
			}
			if new64[i][4] != old64[i][4] {
				mask |= 0b00010000 // Fifth byte changed
			}
			if new64[i][5] != old64[i][5] {
				mask |= 0b00100000 // Sixth byte changed
			}
			if new64[i][6] != old64[i][6] {
				mask |= 0b01000000 // Seventh byte changed
			}
			if new64[i][7] != old64[i][7] {
				mask |= 0b10000000 // Eighth byte changed
			}

			if mask == 0 {
				continue // Likely
			}

			lut := mask - 1
			offset := uint64(i) - lastIndexes[lut]
			lastIndexes[lut] = uint64(i)

			sv := [9]byte{}
			svSize := binary.PutUvarint(sv[:], offset)

			d.resultsIndexes[workerIndex][lut] = append(d.resultsIndexes[workerIndex][lut], sv[:svSize]...)

			if (mask & 0b00000001) == 0b00000001 {
				d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][0])
			}
			if (mask & 0b00000010) == 0b00000010 {
				d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][1])
			}
			if (mask & 0b00000100) == 0b00000100 {
				d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][2])
			}
			if (mask & 0b00001000) == 0b00001000 {
				d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][3])
			}
			if (mask & 0b00010000) == 0b00010000 {
				d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][4])
			}
			if (mask & 0b00100000) == 0b00100000 {
				d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][5])
			}
			if (mask & 0b01000000) == 0b01000000 {
				d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][6])
			}
			if (mask & 0b10000000) == 0b10000000 {
				d.resultsBytes[workerIndex][lut] = append(d.resultsBytes[workerIndex][lut], new64[i][7])
			}
		}

		d.wait.Done()
	}
}
