package bench_test

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/eegdb/eegdb-codec/internal/codec/signal/lpcrice"
	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// BenchmarkRealEDFOracle models the production storage path: EDF signals are
// encoded as signed INT16 values in one-second chunks, and one adaptive selector
// is retained across consecutive chunks. The setup phase exhaustively encodes
// every scalar and bundle candidate to establish an exact byte-size oracle.
//
// EEGDB_BENCH_EDF_DIR is required. EEGDB_BENCH_MAX_WINDOWS can cap the number
// of one-second windows per recording for quick local iterations; zero means all.
func BenchmarkRealEDFOracle(b *testing.B) {
	dir := os.Getenv("EEGDB_BENCH_EDF_DIR")
	if dir == "" {
		b.Skip("set EEGDB_BENCH_EDF_DIR")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.edf"))
	if err != nil || len(paths) == 0 {
		b.Fatal("no EDF recordings")
	}
	sort.Strings(paths)
	maxWindows := 0
	if value := os.Getenv("EEGDB_BENCH_MAX_WINDOWS"); value != "" {
		maxWindows, err = strconv.Atoi(value)
		if err != nil || maxWindows < 0 {
			b.Fatalf("invalid EEGDB_BENCH_MAX_WINDOWS %q", value)
		}
	}

	for _, path := range paths {
		path := path
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		b.Run(name, func(b *testing.B) {
			dataset := prepareRealEDFOracle(b, path, maxWindows)
			for _, mode := range []struct {
				name  string
				codec codec.BlockCodec
			}{
				{name: "fast", codec: codec.BlockCodecFast},
				{name: "balanced", codec: codec.BlockCodecBalanced},
				{name: "smallest", codec: codec.BlockCodecSmallest},
			} {
				mode := mode
				b.Run(mode.name, func(b *testing.B) {
					// Validate every selected scalar/bundle payload before timing.
					if _, err := runRealEDFSelector(dataset, mode.codec, true, false); err != nil {
						b.Fatal(err)
					}
					b.SetBytes(int64(dataset.rawBytes))
					b.ReportAllocs()
					b.ResetTimer()
					var total realEDFSelectorStats
					for i := 0; i < b.N; i++ {
						stats, err := runRealEDFSelector(dataset, mode.codec, false, false)
						if err != nil {
							b.Fatal(err)
						}
						total.add(stats)
					}
					b.StopTimer()
					reportRealEDFSelectorStats(b, dataset, total, b.N)
				})
			}
		})
	}
}

type realEDFOracleDataset struct {
	channels16 [][]int16
	channels24 [][]int32
	bits       int
	rate       float64
	ids        []uint16
	windows    []realEDFOracleWindow
	rawBytes   int
}

type realEDFOracleWindow struct {
	start, end   int
	scalarBytes  []int
	scalarAlgos  []wire.Algo
	scalarTotal  int
	globalBytes  int
	globalAlgo   wire.Algo
	globalBundle bool
}

type realEDFOracleChoice struct {
	bytes   int
	algo    wire.Algo
	payload []byte
}

func prepareRealEDFOracle(b *testing.B, path string, maxWindows int) *realEDFOracleDataset {
	b.Helper()
	digital, bits, rate, err := readDigitalEDF(path)
	if err != nil {
		b.Fatal(err)
	}
	if bits != 16 && bits != 24 {
		b.Fatalf("unsupported EDF/BDF sample width %d", bits)
	}
	dataset := &realEDFOracleDataset{bits: bits, rate: rate}
	if bits == 16 {
		dataset.channels16 = make([][]int16, len(digital))
		for channel := range digital {
			dataset.channels16[channel] = make([]int16, len(digital[channel]))
			for index, value := range digital[channel] {
				if value < math.MinInt16 || value > math.MaxInt16 {
					b.Fatalf("channel %d sample %d exceeds INT16: %d", channel, index, value)
				}
				dataset.channels16[channel][index] = int16(value)
			}
		}
	} else {
		dataset.channels24 = digital
	}
	channelCount := len(digital)
	dataset.ids = make([]uint16, channelCount)
	for index := range dataset.ids {
		dataset.ids[index] = uint16(index)
	}
	windowSamples := max(1, int(math.Round(rate)))
	windows := (len(digital[0]) + windowSamples - 1) / windowSamples
	if maxWindows > 0 && windows > maxWindows {
		windows = maxWindows
	}
	dataset.windows = make([]realEDFOracleWindow, 0, windows)
	for window := 0; window < windows; window++ {
		start := window * windowSamples
		end := min(start+windowSamples, len(digital[0]))
		entry := realEDFOracleWindow{
			start:       start,
			end:         end,
			scalarBytes: make([]int, channelCount),
			scalarAlgos: make([]wire.Algo, channelCount),
		}
		for channel := 0; channel < channelCount; channel++ {
			var choice realEDFOracleChoice
			var encodeErr error
			if bits == 16 {
				choice, encodeErr = exactInt16Oracle(dataset.channels16[channel][start:end], rate)
			} else {
				choice, encodeErr = exactInt24Oracle(dataset.channels24[channel][start:end], rate)
			}
			if encodeErr != nil {
				b.Fatalf("window %d channel %d oracle: %v", window, channel, encodeErr)
			}
			if bits == 16 {
				decoded, decodeErr := codec.DecodeInt16Samples(choice.payload, choice.algo, end-start)
				if decodeErr != nil || !equalInt16(dataset.channels16[channel][start:end], decoded) {
					b.Fatalf("window %d channel %d oracle INT16 round trip: %v", window, channel, decodeErr)
				}
			} else {
				decoded, decodeErr := codec.DecodeInt32Samples(choice.payload, choice.algo, end-start)
				if decodeErr != nil || !equalInt32(dataset.channels24[channel][start:end], decoded) {
					b.Fatalf("window %d channel %d oracle INT24 round trip: %v", window, channel, decodeErr)
				}
			}
			entry.scalarBytes[channel] = choice.bytes
			entry.scalarAlgos[channel] = choice.algo
			entry.scalarTotal += choice.bytes
		}
		entry.globalBytes = entry.scalarTotal
		entry.globalAlgo = wire.AlgoNone
		var bundles []realEDFOracleChoice
		if bits == 16 {
			chunkChannels := sliceInt16Channels(dataset.channels16, start, end)
			bundles = exactInt16BundleCandidates(chunkChannels, dataset.ids, rate)
		} else {
			chunkChannels := sliceInt24Channels(dataset.channels24, start, end)
			bundles = exactInt24BundleCandidates(chunkChannels, dataset.ids, rate)
		}
		for _, candidate := range bundles {
			if candidate.bytes < entry.globalBytes {
				entry.globalBytes = candidate.bytes
				entry.globalAlgo = candidate.algo
				entry.globalBundle = true
			}
		}
		dataset.rawBytes += (end - start) * channelCount * bits / 8
		dataset.windows = append(dataset.windows, entry)
	}
	// A cached LPC model from an earlier stable chunk can occasionally beat a
	// fresh per-chunk LPC search. Include the temporal candidates produced by
	// every adaptive mode in the oracle before measuring any one mode.
	for _, mode := range []codec.BlockCodec{codec.BlockCodecFast, codec.BlockCodecBalanced, codec.BlockCodecSmallest} {
		if _, err := runRealEDFSelector(dataset, mode, false, true); err != nil {
			b.Fatalf("expand temporal oracle with %s: %v", mode, err)
		}
	}
	for index := range dataset.windows {
		entry := &dataset.windows[index]
		entry.scalarTotal = 0
		for _, size := range entry.scalarBytes {
			entry.scalarTotal += size
		}
		if entry.scalarTotal < entry.globalBytes {
			entry.globalBytes = entry.scalarTotal
			entry.globalAlgo = wire.AlgoNone
			entry.globalBundle = false
		}
	}
	b.Logf("oracle prepared: bits=%d channels=%d rate=%.3f windows=%d raw=%d B", bits, channelCount, rate, len(dataset.windows), dataset.rawBytes)
	return dataset
}

var realEDFScalarCandidates = [...]wire.Algo{
	wire.AlgoNone,
	wire.AlgoDeltaBitPack,
	wire.AlgoFrameBitPack,
	wire.AlgoLZ4,
	wire.AlgoZstd,
	wire.AlgoPredictiveRice,
	wire.AlgoAdaptivePCM,
	wire.AlgoLPCRice,
	wire.AlgoFLAC,
	wire.AlgoWavPack,
}

func exactInt16Oracle(samples []int16, rate float64) (realEDFOracleChoice, error) {
	best := realEDFOracleChoice{bytes: math.MaxInt}
	for _, requested := range realEDFScalarCandidates {
		if requested == wire.AlgoFrameBitPack {
			continue
		}
		var payload []byte
		var actual wire.Algo
		var err error
		if requested == wire.AlgoLPCRice {
			var prepared *lpcrice.Prepared
			prepared, err = lpcrice.PrepareInt16Smallest(samples)
			if err == nil {
				payload, actual = prepared.Encode(), wire.AlgoLPCRice
			}
		} else {
			payload, actual, err = codec.EncodeInt16SamplesPreferred(samples, requested, rate, wire.DefaultSegmentDurationSec)
		}
		if err != nil {
			return realEDFOracleChoice{}, fmt.Errorf("encode %s: %w", requested, err)
		}
		if len(payload) < best.bytes {
			best = realEDFOracleChoice{bytes: len(payload), algo: actual, payload: payload}
		}
	}
	return best, nil
}

func exactInt24Oracle(samples []int32, rate float64) (realEDFOracleChoice, error) {
	best := realEDFOracleChoice{bytes: math.MaxInt}
	for _, requested := range realEDFScalarCandidates {
		var payload []byte
		var actual wire.Algo
		var err error
		if requested == wire.AlgoLPCRice {
			var prepared *lpcrice.Prepared
			prepared, err = lpcrice.PrepareInt32Smallest(samples)
			if err == nil {
				payload, actual = prepared.Encode(), wire.AlgoLPCRice
			}
		} else {
			payload, actual, err = codec.EncodeInt32SamplesPreferred(samples, requested, rate, wire.DefaultSegmentDurationSec)
		}
		if err != nil {
			return realEDFOracleChoice{}, fmt.Errorf("encode %s: %w", requested, err)
		}
		if len(payload) < best.bytes {
			best = realEDFOracleChoice{bytes: len(payload), algo: actual, payload: payload}
		}
	}
	return best, nil
}

func exactInt16BundleCandidates(channels [][]int16, ids []uint16, rate float64) []realEDFOracleChoice {
	if len(channels) < 2 {
		return nil
	}
	overhead := len(channels) * codec.BundleChannelDescSize
	candidates := make([]realEDFOracleChoice, 0, 3)
	if payload, err := codec.EncodeMCRiceInt16(channels, ids, rate); err == nil {
		candidates = append(candidates, realEDFOracleChoice{bytes: len(payload) + overhead, algo: wire.AlgoMultiChannelRice})
	}
	if payload, err := codec.EncodeGraphRiceInt16(channels, ids, rate); err == nil {
		candidates = append(candidates, realEDFOracleChoice{bytes: len(payload) + overhead, algo: wire.AlgoGraphRice})
	}
	if len(channels) <= 8 {
		if payload, err := codec.EncodeMCFBInt16(channels, ids, rate); err == nil {
			candidates = append(candidates, realEDFOracleChoice{bytes: len(payload) + overhead, algo: wire.AlgoMultiChannelFLAC})
		}
	}
	return candidates
}

func exactInt24BundleCandidates(channels [][]int32, ids []uint16, rate float64) []realEDFOracleChoice {
	if len(channels) < 2 {
		return nil
	}
	overhead := len(channels) * codec.BundleChannelDescSize
	candidates := make([]realEDFOracleChoice, 0, 3)
	if payload, err := codec.EncodeMCRiceInt24(channels, ids, rate); err == nil {
		candidates = append(candidates, realEDFOracleChoice{bytes: len(payload) + overhead, algo: wire.AlgoMultiChannelRice})
	}
	if payload, err := codec.EncodeGraphRiceInt24(channels, ids, rate); err == nil {
		candidates = append(candidates, realEDFOracleChoice{bytes: len(payload) + overhead, algo: wire.AlgoGraphRice})
	}
	if len(channels) <= 8 {
		if payload, err := codec.EncodeMCFBInt24(channels, ids, rate); err == nil {
			candidates = append(candidates, realEDFOracleChoice{bytes: len(payload) + overhead, algo: wire.AlgoMultiChannelFLAC})
		}
	}
	return candidates
}

func sliceInt16Channels(channels [][]int16, start, end int) [][]int16 {
	result := make([][]int16, len(channels))
	for channel := range channels {
		result[channel] = channels[channel][start:end]
	}
	return result
}

func sliceInt24Channels(channels [][]int32, start, end int) [][]int32 {
	result := make([][]int32, len(channels))
	for channel := range channels {
		result[channel] = channels[channel][start:end]
	}
	return result
}

type realEDFSelectorStats struct {
	rawBytes          int64
	scalarBytes       int64
	oracleScalar      int64
	finalBytes        int64
	oracleFinal       int64
	scalarChoices     int64
	scalarHits        int64
	reused            int64
	windows           int64
	globalHits        int64
	bundles           int64
	cachedBundles     int64
	explorations      int64
	plannedOracleHits int64
	estimatedBytes    int64
	estimatedActual   int64
	estimateAbsError  int64
	runnerUpBytes     int64
	exploredBytes     int64
	exploredOracle    int64
	cachedBytes       int64
	cachedOracle      int64
	scalarAlgorithms  map[wire.Algo]int64
	plannedAlgorithms map[wire.Algo]int64
	planOraclePairs   map[realEDFAlgoPair]int64
	bundleAlgorithms  map[wire.Algo]int64
	oracleScalarAlgos map[wire.Algo]int64
	oracleGlobalAlgos map[wire.Algo]int64
}

func (stats *realEDFSelectorStats) add(other realEDFSelectorStats) {
	stats.rawBytes += other.rawBytes
	stats.scalarBytes += other.scalarBytes
	stats.oracleScalar += other.oracleScalar
	stats.finalBytes += other.finalBytes
	stats.oracleFinal += other.oracleFinal
	stats.scalarChoices += other.scalarChoices
	stats.scalarHits += other.scalarHits
	stats.reused += other.reused
	stats.windows += other.windows
	stats.globalHits += other.globalHits
	stats.bundles += other.bundles
	stats.cachedBundles += other.cachedBundles
	stats.explorations += other.explorations
	stats.plannedOracleHits += other.plannedOracleHits
	stats.estimatedBytes += other.estimatedBytes
	stats.estimatedActual += other.estimatedActual
	stats.estimateAbsError += other.estimateAbsError
	stats.runnerUpBytes += other.runnerUpBytes
	stats.exploredBytes += other.exploredBytes
	stats.exploredOracle += other.exploredOracle
	stats.cachedBytes += other.cachedBytes
	stats.cachedOracle += other.cachedOracle
	if stats.scalarAlgorithms == nil {
		stats.scalarAlgorithms = make(map[wire.Algo]int64)
	}
	if stats.bundleAlgorithms == nil {
		stats.bundleAlgorithms = make(map[wire.Algo]int64)
	}
	if stats.plannedAlgorithms == nil {
		stats.plannedAlgorithms = make(map[wire.Algo]int64)
	}
	if stats.planOraclePairs == nil {
		stats.planOraclePairs = make(map[realEDFAlgoPair]int64)
	}
	if stats.oracleScalarAlgos == nil {
		stats.oracleScalarAlgos = make(map[wire.Algo]int64)
	}
	if stats.oracleGlobalAlgos == nil {
		stats.oracleGlobalAlgos = make(map[wire.Algo]int64)
	}
	for algorithm, count := range other.scalarAlgorithms {
		stats.scalarAlgorithms[algorithm] += count
	}
	for algorithm, count := range other.plannedAlgorithms {
		stats.plannedAlgorithms[algorithm] += count
	}
	for pair, count := range other.planOraclePairs {
		stats.planOraclePairs[pair] += count
	}
	for algorithm, count := range other.bundleAlgorithms {
		stats.bundleAlgorithms[algorithm] += count
	}
	for algorithm, count := range other.oracleScalarAlgos {
		stats.oracleScalarAlgos[algorithm] += count
	}
	for algorithm, count := range other.oracleGlobalAlgos {
		stats.oracleGlobalAlgos[algorithm] += count
	}
}

func runRealEDFSelector(dataset *realEDFOracleDataset, mode codec.BlockCodec, validate, expandOracle bool) (realEDFSelectorStats, error) {
	if dataset.bits == 24 {
		return runRealEDFSelector24(dataset, mode, validate, expandOracle)
	}
	selector := codec.NewAdaptiveSelector(wire.DefaultSegmentDurationSec, mode)
	stats := newRealEDFSelectorStats()
	for windowIndex := range dataset.windows {
		oracle := &dataset.windows[windowIndex]
		channels := make([][]int16, len(dataset.channels16))
		profiles := make([]codec.AdaptiveProfile, len(dataset.channels16))
		separateBytes := 0
		for channel := range dataset.channels16 {
			channels[channel] = dataset.channels16[channel][oracle.start:oracle.end]
			result, err := selector.EncodeInt16(uint64(channel), channels[channel], dataset.rate)
			if err != nil {
				return stats, fmt.Errorf("window %d channel %d: %w", windowIndex, channel, err)
			}
			profiles[channel] = result.Profile
			separateBytes += len(result.Payload)
			stats.scalarBytes += int64(len(result.Payload))
			if expandOracle && len(result.Payload) < oracle.scalarBytes[channel] {
				oracle.scalarBytes[channel] = len(result.Payload)
				oracle.scalarAlgos[channel] = result.Algo
			}
			stats.oracleScalar += int64(oracle.scalarBytes[channel])
			stats.scalarChoices++
			stats.scalarAlgorithms[result.Algo]++
			stats.oracleScalarAlgos[oracle.scalarAlgos[channel]]++
			observeRealEDFScalarDecision(&stats, result, oracle.scalarBytes[channel], oracle.scalarAlgos[channel])
			if len(result.Payload) == oracle.scalarBytes[channel] {
				stats.scalarHits++
			}
			if result.Reused {
				stats.reused++
			}
			if validate {
				decoded, decodeErr := codec.DecodeInt16Samples(result.Payload, result.Algo, oracle.end-oracle.start)
				if decodeErr != nil {
					return stats, fmt.Errorf("window %d channel %d selected decode: %w", windowIndex, channel, decodeErr)
				}
				if !equalInt16(channels[channel], decoded) {
					return stats, fmt.Errorf("window %d channel %d selected round trip mismatch", windowIndex, channel)
				}
			}
		}

		bundle, decided, err := selector.TryCachedBundleInt16WithProfiles(dataset.ids, channels, profiles, dataset.rate, separateBytes)
		if err != nil {
			return stats, fmt.Errorf("window %d cached bundle: %w", windowIndex, err)
		}
		if decided {
			stats.cachedBundles++
		} else {
			bundle, err = selector.ExploreBundleInt16WithProfiles(dataset.ids, channels, profiles, dataset.rate, separateBytes)
			if err != nil {
				return stats, fmt.Errorf("window %d bundle exploration: %w", windowIndex, err)
			}
		}
		finalBytes := separateBytes
		if bundle.Used {
			finalBytes = len(bundle.Payload) + len(channels)*codec.BundleChannelDescSize
			stats.bundles++
			stats.bundleAlgorithms[bundle.Algo]++
			if validate {
				if err := validateInt16Bundle(bundle, channels); err != nil {
					return stats, fmt.Errorf("window %d: %w", windowIndex, err)
				}
			}
		}
		stats.rawBytes += int64((oracle.end - oracle.start) * len(channels) * 2)
		stats.finalBytes += int64(finalBytes)
		stats.oracleFinal += int64(oracle.globalBytes)
		stats.windows++
		stats.oracleGlobalAlgos[oracle.globalAlgo]++
		if expandOracle && finalBytes < oracle.globalBytes {
			oracle.globalBytes = finalBytes
			oracle.globalAlgo = bundle.Algo
			oracle.globalBundle = bundle.Used
		}
		if finalBytes == oracle.globalBytes {
			stats.globalHits++
		}
		if !expandOracle && finalBytes < oracle.globalBytes {
			return stats, fmt.Errorf("window %d selected %d B below oracle %d B", windowIndex, finalBytes, oracle.globalBytes)
		}
	}
	return stats, nil
}

func runRealEDFSelector24(dataset *realEDFOracleDataset, mode codec.BlockCodec, validate, expandOracle bool) (realEDFSelectorStats, error) {
	selector := codec.NewAdaptiveSelector(wire.DefaultSegmentDurationSec, mode)
	stats := newRealEDFSelectorStats()
	for windowIndex := range dataset.windows {
		oracle := &dataset.windows[windowIndex]
		channels := make([][]int32, len(dataset.channels24))
		profiles := make([]codec.AdaptiveProfile, len(dataset.channels24))
		separateBytes := 0
		for channel := range dataset.channels24 {
			channels[channel] = dataset.channels24[channel][oracle.start:oracle.end]
			result, err := selector.EncodeInt24(uint64(channel), channels[channel], dataset.rate)
			if err != nil {
				return stats, fmt.Errorf("window %d channel %d: %w", windowIndex, channel, err)
			}
			profiles[channel] = result.Profile
			separateBytes += len(result.Payload)
			stats.scalarBytes += int64(len(result.Payload))
			if expandOracle && len(result.Payload) < oracle.scalarBytes[channel] {
				oracle.scalarBytes[channel] = len(result.Payload)
				oracle.scalarAlgos[channel] = result.Algo
			}
			stats.oracleScalar += int64(oracle.scalarBytes[channel])
			stats.scalarChoices++
			stats.scalarAlgorithms[result.Algo]++
			stats.oracleScalarAlgos[oracle.scalarAlgos[channel]]++
			observeRealEDFScalarDecision(&stats, result, oracle.scalarBytes[channel], oracle.scalarAlgos[channel])
			if len(result.Payload) == oracle.scalarBytes[channel] {
				stats.scalarHits++
			}
			if result.Reused {
				stats.reused++
			}
			if validate {
				decoded, decodeErr := codec.DecodeInt32Samples(result.Payload, result.Algo, oracle.end-oracle.start)
				if decodeErr != nil {
					return stats, fmt.Errorf("window %d channel %d selected decode: %w", windowIndex, channel, decodeErr)
				}
				if !equalInt32(channels[channel], decoded) {
					return stats, fmt.Errorf("window %d channel %d selected round trip mismatch", windowIndex, channel)
				}
			}
		}

		bundle, decided, err := selector.TryCachedBundleInt24WithProfiles(dataset.ids, channels, profiles, dataset.rate, separateBytes)
		if err != nil {
			return stats, fmt.Errorf("window %d cached bundle: %w", windowIndex, err)
		}
		if decided {
			stats.cachedBundles++
		} else {
			bundle, err = selector.ExploreBundleInt24WithProfiles(dataset.ids, channels, profiles, dataset.rate, separateBytes)
			if err != nil {
				return stats, fmt.Errorf("window %d bundle exploration: %w", windowIndex, err)
			}
		}
		finalBytes := separateBytes
		if bundle.Used {
			finalBytes = len(bundle.Payload) + len(channels)*codec.BundleChannelDescSize
			stats.bundles++
			stats.bundleAlgorithms[bundle.Algo]++
			if validate {
				if err := validateInt24Bundle(bundle, channels); err != nil {
					return stats, fmt.Errorf("window %d: %w", windowIndex, err)
				}
			}
		}
		stats.rawBytes += int64((oracle.end - oracle.start) * len(channels) * 3)
		stats.finalBytes += int64(finalBytes)
		stats.oracleFinal += int64(oracle.globalBytes)
		stats.windows++
		stats.oracleGlobalAlgos[oracle.globalAlgo]++
		if expandOracle && finalBytes < oracle.globalBytes {
			oracle.globalBytes = finalBytes
			oracle.globalAlgo = bundle.Algo
			oracle.globalBundle = bundle.Used
		}
		if finalBytes == oracle.globalBytes {
			stats.globalHits++
		}
		if !expandOracle && finalBytes < oracle.globalBytes {
			return stats, fmt.Errorf("window %d selected %d B below oracle %d B", windowIndex, finalBytes, oracle.globalBytes)
		}
	}
	return stats, nil
}

func newRealEDFSelectorStats() realEDFSelectorStats {
	return realEDFSelectorStats{
		scalarAlgorithms:  make(map[wire.Algo]int64),
		plannedAlgorithms: make(map[wire.Algo]int64),
		planOraclePairs:   make(map[realEDFAlgoPair]int64),
		bundleAlgorithms:  make(map[wire.Algo]int64),
		oracleScalarAlgos: make(map[wire.Algo]int64),
		oracleGlobalAlgos: make(map[wire.Algo]int64),
	}
}

type realEDFAlgoPair struct {
	planned wire.Algo
	oracle  wire.Algo
}

func observeRealEDFScalarDecision(stats *realEDFSelectorStats, result codec.AdaptiveEncoding, oracleBytes int, oracleAlgo wire.Algo) {
	actualBytes := len(result.Payload)
	if !result.Explored {
		stats.cachedBytes += int64(actualBytes)
		stats.cachedOracle += int64(oracleBytes)
		return
	}
	stats.explorations++
	stats.exploredBytes += int64(actualBytes)
	stats.exploredOracle += int64(oracleBytes)
	stats.plannedAlgorithms[result.PlannedAlgo]++
	stats.planOraclePairs[realEDFAlgoPair{planned: result.PlannedAlgo, oracle: oracleAlgo}]++
	if plannedMatchesRealEDFOracle(result.PlannedAlgo, oracleAlgo) {
		stats.plannedOracleHits++
	}
	if result.EstimatedBytes > 0 {
		stats.estimatedBytes += int64(result.EstimatedBytes)
		stats.estimatedActual += int64(actualBytes)
		errorBytes := result.EstimatedBytes - actualBytes
		if errorBytes < 0 {
			errorBytes = -errorBytes
		}
		stats.estimateAbsError += int64(errorBytes)
	}
	if result.RunnerUpBytes > 0 {
		stats.runnerUpBytes += int64(result.RunnerUpBytes)
	}
}

func plannedMatchesRealEDFOracle(planned, oracle wire.Algo) bool {
	if planned == oracle {
		return true
	}
	return planned == wire.AlgoDeltaBitPack && (oracle == wire.AlgoLZ4 || oracle == wire.AlgoZstd)
}

func validateInt16Bundle(bundle codec.BundleEncoding, channels [][]int16) error {
	for channel := range channels {
		var decoded []int16
		var err error
		switch bundle.Algo {
		case wire.AlgoMultiChannelRice:
			decoded, err = codec.DecodeMCRiceInt16Channel(bundle.Payload, channel, 0, len(channels[channel]))
		case wire.AlgoGraphRice:
			decoded, err = codec.DecodeGraphRiceInt16Channel(bundle.Payload, channel, 0, len(channels[channel]))
		case wire.AlgoMultiChannelFLAC:
			decoded, err = codec.DecodeMCFBInt16Channel(bundle.Payload, channel, 0, len(channels[channel]))
		default:
			return fmt.Errorf("unsupported selected bundle algorithm %s", bundle.Algo)
		}
		if err != nil {
			return fmt.Errorf("bundle channel %d decode: %w", channel, err)
		}
		if !equalInt16(channels[channel], decoded) {
			return fmt.Errorf("bundle channel %d round trip mismatch", channel)
		}
	}
	return nil
}

func validateInt24Bundle(bundle codec.BundleEncoding, channels [][]int32) error {
	for channel := range channels {
		var decoded []int32
		var err error
		switch bundle.Algo {
		case wire.AlgoMultiChannelRice:
			decoded, err = codec.DecodeMCRiceInt24Channel(bundle.Payload, channel, 0, len(channels[channel]))
		case wire.AlgoGraphRice:
			decoded, err = codec.DecodeGraphRiceInt24Channel(bundle.Payload, channel, 0, len(channels[channel]))
		case wire.AlgoMultiChannelFLAC:
			decoded, err = codec.DecodeMCFBInt24Channel(bundle.Payload, channel, 0, len(channels[channel]))
		default:
			return fmt.Errorf("unsupported selected bundle algorithm %s", bundle.Algo)
		}
		if err != nil {
			return fmt.Errorf("bundle channel %d decode: %w", channel, err)
		}
		if !equalInt32(channels[channel], decoded) {
			return fmt.Errorf("bundle channel %d round trip mismatch", channel)
		}
	}
	return nil
}

func reportRealEDFSelectorStats(b *testing.B, dataset *realEDFOracleDataset, stats realEDFSelectorStats, iterations int) {
	b.Helper()
	if iterations <= 0 || stats.scalarChoices == 0 || stats.windows == 0 {
		return
	}
	scalarRegret := 100 * float64(stats.scalarBytes-stats.oracleScalar) / float64(stats.oracleScalar)
	globalRegret := 100 * float64(stats.finalBytes-stats.oracleFinal) / float64(stats.oracleFinal)
	b.ReportMetric(float64(stats.rawBytes)/float64(stats.finalBytes), "ratio")
	b.ReportMetric(float64(stats.oracleFinal)/float64(iterations), "oracle-B")
	b.ReportMetric(float64(stats.finalBytes)/float64(iterations), "selected-B")
	b.ReportMetric(scalarRegret, "scalar-regret-%")
	b.ReportMetric(globalRegret, "global-regret-%")
	b.ReportMetric(100*float64(stats.scalarHits)/float64(stats.scalarChoices), "scalar-hit-%")
	b.ReportMetric(100*float64(stats.globalHits)/float64(stats.windows), "global-hit-%")
	b.ReportMetric(100*float64(stats.reused)/float64(stats.scalarChoices), "reuse-%")
	b.ReportMetric(100*float64(stats.bundles)/float64(stats.windows), "bundle-use-%")
	b.ReportMetric(100*float64(stats.cachedBundles)/float64(stats.windows), "bundle-cache-%")
	b.ReportMetric(100*float64(stats.explorations)/float64(stats.scalarChoices), "explore-%")
	if stats.explorations > 0 {
		b.ReportMetric(100*float64(stats.plannedOracleHits)/float64(stats.explorations), "plan-oracle-hit-%")
	}
	if stats.estimatedActual > 0 {
		b.ReportMetric(100*float64(stats.estimatedBytes-stats.estimatedActual)/float64(stats.estimatedActual), "estimate-bias-%")
		b.ReportMetric(100*float64(stats.estimateAbsError)/float64(stats.estimatedActual), "estimate-mae-%")
		b.ReportMetric(100*float64(stats.runnerUpBytes-stats.estimatedActual)/float64(stats.estimatedActual), "runner-gap-%")
	}
	if stats.exploredOracle > 0 {
		b.ReportMetric(100*float64(stats.exploredBytes-stats.exploredOracle)/float64(stats.exploredOracle), "explore-regret-%")
	}
	if stats.cachedOracle > 0 {
		b.ReportMetric(100*float64(stats.cachedBytes-stats.cachedOracle)/float64(stats.cachedOracle), "cache-regret-%")
	}
	algorithms := make([]int, 0, len(stats.scalarAlgorithms))
	for algorithm := range stats.scalarAlgorithms {
		algorithms = append(algorithms, int(algorithm))
	}
	sort.Ints(algorithms)
	for _, value := range algorithms {
		algorithm := wire.Algo(value)
		unit := "algo-" + strings.ReplaceAll(algorithm.String(), "_", "-") + "-%"
		b.ReportMetric(100*float64(stats.scalarAlgorithms[algorithm])/float64(stats.scalarChoices), unit)
	}
	algorithms = algorithms[:0]
	for algorithm := range stats.plannedAlgorithms {
		algorithms = append(algorithms, int(algorithm))
	}
	sort.Ints(algorithms)
	for _, value := range algorithms {
		algorithm := wire.Algo(value)
		unit := "plan-" + strings.ReplaceAll(algorithm.String(), "_", "-") + "-%"
		b.ReportMetric(100*float64(stats.plannedAlgorithms[algorithm])/float64(stats.explorations), unit)
	}
	algorithms = algorithms[:0]
	for algorithm := range stats.bundleAlgorithms {
		algorithms = append(algorithms, int(algorithm))
	}
	sort.Ints(algorithms)
	for _, value := range algorithms {
		algorithm := wire.Algo(value)
		unit := "bundle-algo-" + strings.ReplaceAll(algorithm.String(), "_", "-") + "-%"
		b.ReportMetric(100*float64(stats.bundleAlgorithms[algorithm])/float64(stats.bundles), unit)
	}
	algorithms = algorithms[:0]
	for algorithm := range stats.oracleScalarAlgos {
		algorithms = append(algorithms, int(algorithm))
	}
	sort.Ints(algorithms)
	for _, value := range algorithms {
		algorithm := wire.Algo(value)
		unit := "oracle-scalar-" + strings.ReplaceAll(algorithm.String(), "_", "-") + "-%"
		b.ReportMetric(100*float64(stats.oracleScalarAlgos[algorithm])/float64(stats.scalarChoices), unit)
	}
	algorithms = algorithms[:0]
	for algorithm := range stats.oracleGlobalAlgos {
		algorithms = append(algorithms, int(algorithm))
	}
	sort.Ints(algorithms)
	for _, value := range algorithms {
		algorithm := wire.Algo(value)
		name := strings.ReplaceAll(algorithm.String(), "_", "-")
		if algorithm == wire.AlgoNone {
			name = "separate"
		}
		b.ReportMetric(100*float64(stats.oracleGlobalAlgos[algorithm])/float64(stats.windows), "oracle-global-"+name+"-%")
	}
	b.Logf("windows=%d channels=%d scalar=%d oracle_scalar=%d final=%d oracle_final=%d",
		len(dataset.windows), len(dataset.ids), stats.scalarBytes/int64(iterations), stats.oracleScalar/int64(iterations),
		stats.finalBytes/int64(iterations), stats.oracleFinal/int64(iterations))
	reportRealEDFPlanConfusions(b, stats)
}

func reportRealEDFPlanConfusions(b *testing.B, stats realEDFSelectorStats) {
	type confusion struct {
		pair  realEDFAlgoPair
		count int64
	}
	confusions := make([]confusion, 0, len(stats.planOraclePairs))
	for pair, count := range stats.planOraclePairs {
		if plannedMatchesRealEDFOracle(pair.planned, pair.oracle) {
			continue
		}
		confusions = append(confusions, confusion{pair: pair, count: count})
	}
	sort.Slice(confusions, func(i, j int) bool {
		if confusions[i].count != confusions[j].count {
			return confusions[i].count > confusions[j].count
		}
		if confusions[i].pair.planned != confusions[j].pair.planned {
			return confusions[i].pair.planned < confusions[j].pair.planned
		}
		return confusions[i].pair.oracle < confusions[j].pair.oracle
	})
	if len(confusions) > 5 {
		confusions = confusions[:5]
	}
	parts := make([]string, len(confusions))
	for index, item := range confusions {
		parts[index] = fmt.Sprintf("%s->%s:%d", item.pair.planned, item.pair.oracle, item.count)
	}
	if len(parts) > 0 {
		b.Logf("top plan/oracle mismatches: %s", strings.Join(parts, ", "))
	}
}

func equalInt16(left, right []int16) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func equalInt32(left, right []int32) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
