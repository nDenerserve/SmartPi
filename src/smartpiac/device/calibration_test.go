package smartpiacDevice

import (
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
