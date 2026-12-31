package codec

import (
	"fmt"

	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/columnar"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/lpcrice"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// PCMRangeIndex borrows immutable compressed bytes. Only the dictionary
// and partition offsets are allocated. Concurrent reads return owned samples.
type PCMRangeIndex struct {
	data   []byte
	dir    segment.Directory
	n      int
	algo   wire.Algo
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
	if algo == wire.AlgoDeltaBitPack || algo == wire.AlgoLPCRice {
		if n <= 0 {
			return nil, fmt.Errorf("invalid PCM sample count")
		}
		x := &PCMRangeIndex{data: data, kind: kind, n: n, algo: algo}
		var err error
		if algo == wire.AlgoDeltaBitPack {
			x.dir, err = deltabp.NewDirectory(data, n, bits == 24)
		} else {
			x.dir, err = lpcrice.NewDirectory(data, n)
		}
		if err != nil {
			return nil, err
		}
		return x, nil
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
	return &PCMRangeIndex{index: index, levels: levels, kind: kind}, nil
}

// IndexBytes excludes the borrowed compressed payload.
func (x *PCMRangeIndex) IndexBytes() int {
	return 160 + 16*cap(x.dir) + x.index.IndexBytes() + 4*len(x.levels)
}

func readIndexedPCM[T int16 | int32](x *PCMRangeIndex, kind wire.DataType, start, end int) ([]T, error) {
	if x.kind != kind {
		return nil, fmt.Errorf("indexed PCM data type mismatch")
	}
	if x.n > 0 && start == end && start >= 0 && end <= x.n {
		return []T{}, nil
	}
	switch x.algo {
	case wire.AlgoDeltaBitPack:
		return deltabp.ReadIndexed[T](x.data, x.n, start, end, x.dir)
	case wire.AlgoLPCRice:
		return lpcrice.ReadIndexed[T](x.data, x.n, start, end, x.dir)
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
