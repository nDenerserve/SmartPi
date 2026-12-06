package config

import (
	"testing"

	"github.com/nDenerserve/SmartPi/models"
	"gopkg.in/ini.v1"
)

func TestReadCalibrationFactors(t *testing.T) {
	f, err := ini.Load([]byte(`[device]
calibrationfactorP_1 = 1.0125
calibrationfactorP_2 = 0
calibrationfactorP_3 = abc
calibrationfactorE_1 = -2
`))
	if err != nil {
		t.Fatal(err)
	}
	p := readCalibrationFactors(f.Section("device"), "calibrationfactorP_", models.PhaseA, models.PhaseB, models.PhaseC)
	want := map[models.SmartPiPhase]float64{models.PhaseA: 1.0125, models.PhaseB: 1, models.PhaseC: 1}
	for phase, w := range want {
		if p[phase] != w {
			t.Errorf("P phase %v: got %v, want %v", phase, p[phase], w)
		}
	}
	if len(p) != 3 {
		t.Errorf("P: %d phases, want 3", len(p))
	}
	e := readCalibrationFactors(f.Section("device"), "calibrationfactorE_", models.PhaseA, models.PhaseB)
	if e[models.PhaseA] != 1 || e[models.PhaseB] != 1 {
		t.Errorf("E: got %v, want 1 for a negative and a missing value", e)
	}
}

func TestCalibrationFactorDefaultsToOne(t *testing.T) {
	if got := CalibrationFactor(nil, models.PhaseA); got != 1 {
		t.Errorf("nil map: got %v, want 1", got)
	}
	m := map[models.SmartPiPhase]float64{models.PhaseB: 0.98}
	if got := CalibrationFactor(m, models.PhaseA); got != 1 {
		t.Errorf("missing phase: got %v, want 1", got)
	}
	if got := CalibrationFactor(m, models.PhaseB); got != 0.98 {
		t.Errorf("phase B: got %v, want 0.98", got)
	}
}

func TestReadCalibrationoffsetI(t *testing.T) {
	f, err := ini.Load([]byte("[device]\ncalibrationoffsetI_1 = 0.15\ncalibrationoffsetI_2 = -0.1\ncalibrationoffsetI_4 = 0.08\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := readCalibrationoffsetI(f.Section("device"), models.PhaseA, models.PhaseB, models.PhaseC, models.PhaseN)
	want := map[models.SmartPiPhase]float64{models.PhaseA: 0.15, models.PhaseB: 0, models.PhaseC: 0, models.PhaseN: 0.08}
	for phase, w := range want {
		if got[phase] != w {
			t.Errorf("phase %v: got %v, want %v", phase, got[phase], w)
		}
	}
}

func TestReadCalibrationoffsetPhi(t *testing.T) {
	f, err := ini.Load([]byte("[device]\ncalibrationoffsetPhi_1 = -1.25\ncalibrationoffsetPhi_3 = 0.3\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := readCalibrationoffsetPhi(f.Section("device"), models.PhaseA, models.PhaseB, models.PhaseC)
	want := map[models.SmartPiPhase]float64{models.PhaseA: -1.25, models.PhaseB: 0, models.PhaseC: 0.3}
	for phase, w := range want {
		if got[phase] != w {
			t.Errorf("phase %v: got %v, want %v", phase, got[phase], w)
		}
	}
}

func TestReadCalibrationoffsetP(t *testing.T) {
	f, err := ini.Load([]byte("[device]\ncalibrationoffsetP_1 = 2.2\ncalibrationoffsetP_3 = -0.8\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := readCalibrationoffsetP(f.Section("device"), models.PhaseA, models.PhaseB, models.PhaseC)
	want := map[models.SmartPiPhase]float64{models.PhaseA: 2.2, models.PhaseB: 0, models.PhaseC: -0.8}
	for phase, w := range want {
		if got[phase] != w {
			t.Errorf("phase %v: got %v, want %v", phase, got[phase], w)
		}
	}
}
