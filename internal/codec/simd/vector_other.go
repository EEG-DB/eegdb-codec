//go:build !amd64 || purego

package simd

const enabled = false

func Stats16([]int16) (uint64, uint64, bool)           { return 0, 0, false }
func Stats32([]int32) (uint64, uint64, bool)           { return 0, 0, false }
func Pack16([]byte, []int16, uint) bool                { return false }
func PredictPrevious([]int32, []uint64) (uint64, bool) { return 0, false }

func PredictHigher([]int32, []uint64, bool) (uint64, bool) { return 0, false }
