// Package segment 负责分段编解码的时间窗与 EDBS 头。
//
// Delta+BitPack 长序列会切成多段（magic "EDBS"），避免整段共用一个 bit-width。
// 段长默认 = sampleRate × wire.DefaultSegmentDurationSec；采样率未知时用 FallbackSamples。
package segment
