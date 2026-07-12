// Package wire defines stable EEGDB wire-format constants and event types.
//
// These values are the single source of truth for Go, Python, and C ABI bindings.
// Run `make gen` to regenerate derived constant files.
package wire

//go:generate go run ../../gen/constants
