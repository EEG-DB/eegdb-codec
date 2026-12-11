// Package rice 实现预测残差 + Rice 编码（wire algo 0x17，magic "ERCE"）。
//
// 适合近似平稳的 EEG/PCM：用前值或线性预测，对残差做自适应 Rice。
//
// Version 3 stores a 9-byte header: magic[4], version[1], partition size[2],
// partition count[2]. Each partition stores predictor | k<<2 in one byte,
// a ZigZag first value as an unsigned varint, the payload byte length as an
// unsigned varint, then Rice bits. Partition sample counts are derived from
// the caller's sample count and partition size. All fixed fields are LE.
// Predictors, Rice codewords and lowest-cost tie breaking retain their meaning.
package rice
