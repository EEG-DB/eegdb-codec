package codec

import (
	"fmt"

	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/columnar"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// PCMRangeIndex borrows immutable compressed bytes. Only the dictionary
// and partition offsets are allocated. Concurrent reads return owned samples.
type PCMRangeIndex struct {
	index  rice.Index
	levels []int32
	kind   wire.DataType
}

// NewPCMRangeIndex returns nil without error for formats without a seek index.
func NewPCMRangeIndex(data []byte, kind wire.DataType, algo wire.Algo, n int) (*PCMRangeIndex, error) {
	bits := 16
	if kind == wire.DataTypeADC_RAW_INT24 {
		bits = 24
	} else if kind != wire.DataTypeADC_RAW_INT16 {
		return nil, nil
	}
	var levels []int32
	if algo == wire.AlgoColumnar && columnar.IsRanked(data) {
		var err error
		levels, data, err = columnar.ParseRanked(data, n, bits)
		if err != nil {
			return nil, err
		}
	} else if algo != wire.AlgoPredictiveRice {
		return nil, nil
	}
	index, err := rice.NewIndex(data, n)
	if err != nil {
		return nil, err
	}
	return &PCMRangeIndex{index, levels, kind}, nil
}

// IndexBytes excludes the borrowed compressed payload.
func (x *PCMRangeIndex) IndexBytes() int { return 96 + x.index.IndexBytes() + 4*len(x.levels) }

func readIndexedPCM[T int16 | int32](x *PCMRangeIndex, kind wire.DataType, start, end int) ([]T, error) {
	if x.kind != kind {
		return nil, fmt.Errorf("indexed PCM data type mismatch")
	}
	values, err := rice.ReadRange[T](&x.index, start, end)
	if err != nil || x.levels == nil {
		return values, err
	}
	return columnar.ExpandRanks(x.levels, values)
}

func (x *PCMRangeIndex) ReadInt16(start, end int) ([]int16, error) {
	return readIndexedPCM[int16](x, wire.DataTypeADC_RAW_INT16, start, end)
}

func (x *PCMRangeIndex) ReadInt24(start, end int) ([]int32, error) {
	return readIndexedPCM[int32](x, wire.DataTypeADC_RAW_INT24, start, end)
}
