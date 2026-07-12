// Package rice 实现预测残差 + Rice 编码（wire algo 0x17，magic "ERCE"）。
//
// 适合近似平稳的 EEG/PCM：用前值或线性预测，对残差做自适应 Rice。
package rice
