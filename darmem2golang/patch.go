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
	"math/bits"
)

type Patcher struct{}

func NewPatcher() *Patcher {
	return &Patcher{}
}

func (d *Patcher) Apply(originalData, patchData []byte) ([]byte, error) {
	// if larger than 2GB, return an error
	if len(originalData) > 2<<30 {
		return nil, ErrInvalidPatch
	}

	if len(patchData) < 12 {
		return nil, ErrInvalidPatch
	}

	patchFlag := patchData[0]
	patchVersion := patchData[1]
	numLaneCombinations := int(patchData[2])
	numLanes := bits.OnesCount(uint(numLaneCombinations))
	numWorkers := binary.LittleEndian.Uint32(patchData[4:])
	if numWorkers == 0 || (numWorkers&(numWorkers-1)) != 0 {
		return nil, ErrInvalidPatch
	}

	originalDataSize := binary.LittleEndian.Uint32(patchData[8:])
	if len(originalData) != int(originalDataSize) {
		return nil, ErrInvalidPatch
	}

	if patchFlag != 'd' && patchVersion != 0x01 {
		return nil, ErrInvalidPatch
	}

	readOffset := uint64(12)
	latestPositions := make([]uint32, numLaneCombinations)
	for workerIdx := 0; workerIdx < int(numWorkers); workerIdx++ {
		if readOffset >= uint64(len(patchData)) {
			return nil, ErrInvalidPatch
		}

		workerSectionSize, workerSectionSizeLen := binary.Uvarint(patchData[readOffset:])
		if workerSectionSizeLen == 0 {
			return nil, ErrInvalidPatch
		}

		readOffset += uint64(workerSectionSizeLen)
		if workerSectionSize == 0 {
			continue
		}

		for laneIdx := range latestPositions {
			latestPositions[laneIdx] = (originalDataSize / numWorkers) * uint32(workerIdx)
		}

		laneSectionOffset := readOffset
		for laneComboIdx := 0; laneComboIdx < numLaneCombinations; laneComboIdx++ {
			if laneSectionOffset >= uint64(len(patchData)) {
				return nil, ErrInvalidPatch
			}

			laneSectionSize, laneSectionSizeLen := binary.Uvarint(patchData[laneSectionOffset:])
			if laneSectionSizeLen == 0 {
				return nil, ErrInvalidPatch
			}

			laneSectionOffset += uint64(laneSectionSizeLen)
			if laneSectionSize == 0 {
				continue
			}

			laneMask := uint(laneComboIdx) + 1
			numEntries := laneSectionSize / uint64(bits.OnesCount(laneMask))
			indexesOffset := laneSectionSize
			dataOffset := laneSectionOffset
			for entryIdx := 0; entryIdx < int(numEntries); entryIdx++ {
				if (laneSectionOffset + indexesOffset) >= uint64(len(patchData)) {
					return nil, ErrInvalidPatch
				}

				deltaIndex, deltaIndexLen := binary.Uvarint(patchData[laneSectionOffset+indexesOffset:])
				indexesOffset += uint64(deltaIndexLen)

				latestPositions[laneComboIdx] += uint32(deltaIndex) * uint32(numLanes)

				for laneBit := 0; laneBit < numLanes; laneBit++ {
					if laneMask&(1<<laneBit) != 0 {
						position := latestPositions[laneComboIdx] + uint32(laneBit)
						if position >= uint32(len(originalData)) {
							return nil, ErrInvalidPatch
						}
						originalData[position] = patchData[dataOffset]
						dataOffset += 1
					}
				}
			}

			laneSectionOffset += indexesOffset
		}

		readOffset += workerSectionSize
	}

	return originalData, nil
}
