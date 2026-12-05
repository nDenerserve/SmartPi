package models

import "testing"

// sample returns a readout with the given active power on phase A.
func sample(watts float64) *ADE7878Readout {
	return &ADE7878Readout{ActiveWatts: Readings{PhaseA: watts}}
}

// publish runs the publication loop of the readout daemon over the given
// samples and returns the number of samples of each published window and the
// mean active power on phase A each window was published with.
func publish(interval int, samplerate int, watts []float64) (sizes []int, means []float64) {
	a := NewReadoutAggregator()
	for _, w := range watts {
		a.Add(sample(w), 0)
		if a.WindowComplete(interval, samplerate) {
			sizes = append(sizes, a.Samples())
			r, _ := a.Snapshot()
			means = append(means, r.ActiveWatts[PhaseA])
			a.Reset()
		}
	}
	return sizes, means
}

func TestWindowCompleteClosesAfterInterval(t *testing.T) {
	cases := []struct {
		interval, samplerate, samples int
		want                          int
	}{
		{interval: 1, samplerate: 1, samples: 10, want: 1},
		{interval: 2, samplerate: 1, samples: 10, want: 2},
		{interval: 60, samplerate: 1, samples: 180, want: 60},
		{interval: 2, samplerate: 4, samples: 40, want: 8},
	}
	for _, c := range cases {
		sizes, _ := publish(c.interval, c.samplerate, make([]float64, c.samples))
		if len(sizes) != c.samples/c.want {
			t.Errorf("interval %d s at %d/s: %d windows in %d samples, want %d",
				c.interval, c.samplerate, len(sizes), c.samples, c.samples/c.want)
		}
		for _, n := range sizes {
			if n != c.want {
				t.Errorf("interval %d s at %d/s: window of %d samples, want %d",
					c.interval, c.samplerate, n, c.want)
			}
		}
	}
}

func TestWindowCompletePublishesTheMeanOfItsWindow(t *testing.T) {
	_, means := publish(2, 1, []float64{100, 300, 1000, 2000, 50})
	want := []float64{200, 1500}
	if len(means) != len(want) {
		t.Fatalf("published %v, want %v", means, want)
	}
	for i := range want {
		if means[i] != want[i] {
			t.Errorf("window %d: mean %v W, want %v W", i, means[i], want[i])
		}
	}
}

func TestWindowCompleteEmptyWindow(t *testing.T) {
	if NewReadoutAggregator().WindowComplete(2, 1) {
		t.Error("an empty window is complete")
	}
}
