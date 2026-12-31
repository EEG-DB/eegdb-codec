package codec

import (
	"fmt"

	"github.com/EEG-DB/eegdb-codec/internal/codec/format/flac"
	"github.com/EEG-DB/eegdb-codec/internal/codec/multichannel"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/sharedhuffman"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// ReadStoredRice decodes an EDB bundle without rechecking embedded CRCs.
// Standalone wire decoders continue to validate them.
func ReadStoredRice[T int16 | int32](data []byte, algo wire.Algo, indices []int, start, end int) ([][]T, error) {
	switch algo {
	case wire.AlgoGraphRice:
		return multichannel.DecodeGraphChannels[T](data, indices, start, end, false)
	case wire.AlgoMultiChannelRice:
		return multichannel.DecodeMCRiceChannels[T](data, indices, start, end, false)
	default:
		return nil, fmt.Errorf("unsupported Rice bundle %d", algo)
	}
}

// ReadStoredFLAC skips the EDB bundle wrapper CRCs. The FLAC decoder
// still enforces the native stream format.
func ReadStoredFLAC(data []byte, channel int, kind wire.DataType, start, end int) ([]int32, error) {
	var bits uint8
	switch kind {
	case wire.DataTypeADC_RAW_INT16:
		bits = 16
	case wire.DataTypeADC_RAW_INT24:
		bits = 24
	default:
		return nil, fmt.Errorf("invalid FLAC data type")
	}
	return flac.DecodeMCFBChannel(data, channel, start, end, bits, false)
}

// StoredHuffmanModelID reads the reference without scanning the payload.
func StoredHuffmanModelID(data []byte) (uint32, error) { return sharedhuffman.ModelID(data, false) }

// ReadStoredHuffman borrows the EDB payload for a single range read. Model
// ID zero denotes an inline dictionary. Only maintenance scans verify CRCs.
func ReadStoredHuffman(data []byte, kind wire.DataType, n, start, end int, model *SharedHuffmanModel, id uint32) ([]int32, error) {
	bits := sharedHuffmanBits(kind)
	var d *sharedhuffman.Decoder
	var err error
	if id == 0 {
		d, err = sharedhuffman.OpenPayload(data, bits, n, false)
	} else if model == nil || model.bits != bits {
		return nil, fmt.Errorf("invalid EDB Huffman model")
	} else {
		d, err = sharedhuffman.OpenModelPayload(data, bits, n, model.parsed, id, false)
	}
	if err != nil {
		return nil, err
	}
	return d.DecodeRange(start, end)
}
