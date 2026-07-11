package compress

import "math"

// SignalQuality summarizes distortion between an original and reconstructed signal.
// PRD and relative band-power errors are percentages; SNR is in dB.
type SignalQuality struct {
	Samples      int
	RMSE         float64
	PRD          float64
	SNRDB        float64
	Correlation  float64
	MaxAbsError  float64
	BandPowerPRD map[string]float64
}

// EEGQuality computes waveform and canonical EEG-band power distortion.
func EEGQuality(original, reconstructed []float64, sampleRate float64) SignalQuality {
	n := len(original)
	if len(reconstructed) < n {
		n = len(reconstructed)
	}
	q := SignalQuality{Samples: n, BandPowerPRD: make(map[string]float64)}
	if n == 0 {
		return q
	}
	var errorEnergy, signalEnergy, sumX, sumY float64
	for i := 0; i < n; i++ {
		x, y := original[i], reconstructed[i]
		d := x - y
		errorEnergy += d * d
		signalEnergy += x * x
		sumX, sumY = sumX+x, sumY+y
		if math.Abs(d) > q.MaxAbsError {
			q.MaxAbsError = math.Abs(d)
		}
	}
	q.RMSE = math.Sqrt(errorEnergy / float64(n))
	if signalEnergy > 0 {
		q.PRD = 100 * math.Sqrt(errorEnergy/signalEnergy)
		if errorEnergy == 0 {
			q.SNRDB = math.Inf(1)
		} else {
			q.SNRDB = 10 * math.Log10(signalEnergy/errorEnergy)
		}
	}
	mx, my := sumX/float64(n), sumY/float64(n)
	var covariance, varianceX, varianceY float64
	for i := 0; i < n; i++ {
		dx, dy := original[i]-mx, reconstructed[i]-my
		covariance += dx * dy
		varianceX += dx * dx
		varianceY += dy * dy
	}
	if varianceX > 0 && varianceY > 0 {
		q.Correlation = covariance / math.Sqrt(varianceX*varianceY)
	}
	if sampleRate > 0 {
		bands := []struct {
			name      string
			low, high float64
		}{
			{"delta", .5, 4}, {"theta", 4, 8}, {"alpha", 8, 13}, {"beta", 13, 30}, {"gamma", 30, 80},
		}
		for _, b := range bands {
			a := dftBandPower(original[:n], sampleRate, b.low, b.high)
			c := dftBandPower(reconstructed[:n], sampleRate, b.low, b.high)
			if a > 0 {
				q.BandPowerPRD[b.name] = 100 * math.Abs(c-a) / a
			}
		}
	}
	return q
}

// dftBandPower is intentionally dependency-free and intended for validation
// windows, not the codec hot path.
func dftBandPower(samples []float64, sampleRate, low, high float64) float64 {
	n := len(samples)
	if n == 0 {
		return 0
	}
	first := int(math.Ceil(low * float64(n) / sampleRate))
	last := int(math.Floor(high * float64(n) / sampleRate))
	if nyquist := n / 2; last > nyquist {
		last = nyquist
	}
	var power float64
	for k := first; k <= last; k++ {
		var real, imag float64
		for i, x := range samples {
			angle := -2 * math.Pi * float64(k*i) / float64(n)
			real += x * math.Cos(angle)
			imag += x * math.Sin(angle)
		}
		power += real*real + imag*imag
	}
	return power / float64(n*n)
}
