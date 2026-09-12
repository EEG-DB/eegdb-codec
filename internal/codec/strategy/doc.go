// Package strategy 负责编码侧候选算法选择。
//
// BlockCodecSmallest 从当前信号画像预筛候选并估算压缩载荷，只执行入选编码器；
// 入选编码失败或不如原始载荷时再回退。指定编码器时直接执行对应路径。
package strategy
