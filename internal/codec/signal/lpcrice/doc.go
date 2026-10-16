// Package lpcrice implements partitioned linear-predictive coding with Rice
// residuals for integer physiological signals.
// Dynamic partitions may be split at 256-sample boundaries when residual
// nonstationarity warrants fitting child models. A split is accepted only if
// its total encoded size, including both models and headers, is smaller.
package lpcrice
