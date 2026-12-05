package smartpiacDevice

import (
	"math"
	"testing"

	"github.com/nDenerserve/SmartPi/models"
	"github.com/nDenerserve/SmartPi/smartpi/config"
)

func calibrationConfig(measureVoltage bool) *config.SmartPiACConfig {
	var a models.SmartPiPhase = models.PhaseA
	return &config.SmartPiACConfig{
		MeasureVoltage:     map[models.SmartPiPhase]bool{a: measureVoltage},
		CalibrationfactorI: map[models.SmartPiPhase]float64{a: 0.99},
		CalibrationfactorU: map[models.SmartPiPhase]float64{a: 1.005},
		CalibrationfactorP: map[models.SmartPiPhase]float64{a: 1.02},
		CalibrationfactorE: map[models.SmartPiPhase]float64{a: 1.003},
	}
}

func TestPowerCalibrationFactors(t *testing.T) {
	c := calibrationConfig(true)
	// Apparent and reactive power follow the RMS values only.
	if got := powerCalibrationFactor(c, models.PhaseA); !near(got, 0.99*1.005) {
		t.Errorf("apparent/reactive: got %v, want %v", got, 0.99*1.005)
	}
	// The active power gets CalibrationfactorP on top.
	if got := activePowerCalibrationFactor(c, models.PhaseA); !near(got, 0.99*1.005*1.02) {
		t.Errorf("active: got %v, want %v", got, 0.99*1.005*1.02)
	}
	if got := EnergyCalibrationFactor(c, models.PhaseA); got != 1.003 {
		t.Errorf("energy: got %v, want 1.003", got)
	}

	// Without a measured voltage the voltage factor does not apply.
	c = calibrationConfig(false)
	if got := activePowerCalibrationFactor(c, models.PhaseA); !near(got, 0.99*1.02) {
		t.Errorf("active, voltage not measured: got %v, want %v", got, 0.99*1.02)
	}
}

// A configuration built without the new factors keeps the former behaviour.
func TestPowerCalibrationWithoutNewFactors(t *testing.T) {
	var a models.SmartPiPhase = models.PhaseA
	c := &config.SmartPiACConfig{
		MeasureVoltage:     map[models.SmartPiPhase]bool{a: true},
		CalibrationfactorI: map[models.SmartPiPhase]float64{a: 1.01},
		CalibrationfactorU: map[models.SmartPiPhase]float64{a: 0.995},
	}
	if got := activePowerCalibrationFactor(c, a); !near(got, 1.01*0.995) {
		t.Errorf("active: got %v, want %v", got, 1.01*0.995)
	}
	if got := EnergyCalibrationFactor(c, a); got != 1 {
		t.Errorf("energy: got %v, want 1", got)
	}
}

func TestCurrentOffsetCorrection(t *testing.T) {
	for _, c := range []struct{ current, offset, want float64 }{
		{1.0, 0, 1.0},                         // no offset configured
		{1.0, -0.1, 1.0},                      // negative offsets are ignored
		{1.0, 0.14, math.Sqrt(1 - 0.0196)},    // 0.99015: -1 %
		{10.0, 0.14, math.Sqrt(100 - 0.0196)}, // 9.99902: negligible at higher currents
		{0.1, 0.14, 0},                        // noise only
		{0.14, 0.14, 0},
	} {
		if got := CurrentOffsetCorrection(c.current, c.offset); !near(got, c.want) {
			t.Errorf("%g A with offset %g A: got %v, want %v", c.current, c.offset, got, c.want)
		}
	}
}

func TestPhaseCalibrationRegister(t *testing.T) {
	for _, c := range []struct {
		degrees, frequency float64
		want               uint16
		limited            bool
	}{
		{0, 50, 0, false},
		{-1, 50, 57, false},          // data sheet example: 1 degree lead at 50 Hz
		{-1, 60, 47, false},          // 1/0.0211 = 47.4
		{-6.732, 50, 383, false},     // end of the range
		{-10, 50, 383, true},         // limited
		{0.5, 50, 512 + 28, false},   // lag: 0.5/0.017578 = 28.4
		{1.107, 50, 512 + 63, false}, // end of the range
		{3, 50, 512 + 63, true},      // limited
	} {
		got, limited := PhaseCalibrationRegister(c.degrees, c.frequency)
		if got != c.want || limited != c.limited {
			t.Errorf("%g degrees at %g Hz: got %d (limited %v), want %d (limited %v)", c.degrees, c.frequency, got, limited, c.want, c.limited)
		}
	}
}
