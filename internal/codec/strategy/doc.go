// Package strategy 负责编码侧候选算法选择。
//
// 例如 BlockCodecBest 时同时尝试 Delta+BitPack(+块压缩)、Predictive Rice、
// FLAC、WavPack，取最短 payload。指定 LZ4/Zstd/FLAC/WavPack 则缩小候选集。
package strategy
