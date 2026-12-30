// Package segment 负责分段编解码的时间窗与 EDBS 头。
//
// Delta+BitPack 长序列会切成多段（magic "EDBS"），避免整段共用一个 bit-width。
// 编码器根据当前通道的样本选择分段边界。
package segment
