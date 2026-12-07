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

func TestPowerOffsetRegister(t *testing.T) {
	const wpl = 0.019413 // watts per LSB of xWATT, YHDC_SCT013 without calibration
	for _, c := range []struct {
		watts, wattsPerLSB float64
		want               int32
		limited            bool
	}{
		{0, wpl, 0, false},
		{2.2, wpl, 1813, false},   // 2.2 / 0.019413 * 16 = 1813.2
		{-1.5, wpl, -1236, false}, // -1.5 / 0.019413 * 16 = -1236.3
		{2.2, -wpl, -1813, false}, // CurrentDirection inverts the phase
		{2.2, 0, 0, false},        // phase does not measure power
		{1e6, wpl, powerOffsetMax, true},
		{-1e6, wpl, powerOffsetMin, true},
	} {
		got, limited := PowerOffsetRegister(c.watts, c.wattsPerLSB)
		if got != c.want || limited != c.limited {
			t.Errorf("%g W at %g W/LSB: got %d (limited %v), want %d (limited %v)", c.watts, c.wattsPerLSB, got, limited, c.want, c.limited)
		}
	}
}

func TestZPSE(t *testing.T) {
	for _, c := range []struct {
		value int32
		want  []byte
	}{
		{0, []byte{0, 0, 0, 0}},
		{1813, []byte{0x00, 0x00, 0x07, 0x15}},
		{-1, []byte{0x0F, 0xFF, 0xFF, 0xFF}},
		{powerOffsetMax, []byte{0x00, 0x7F, 0xFF, 0xFF}},
		{powerOffsetMin, []byte{0x0F, 0x80, 0x00, 0x00}},
	} {
		got := zpse(c.value)
		if string(got) != string(c.want) {
			t.Errorf("zpse(%d) = % x, want % x", c.value, got, c.want)
		}
		raw := int64(uint32(got[0])<<24 | uint32(got[1])<<16 | uint32(got[2])<<8 | uint32(got[3]))
		if back := unzpse(raw); back != c.value {
			t.Errorf("unzpse(zpse(%d)) = %d", c.value, back)
		}
	}
}

func TestActiveWattsPerLSB(t *testing.T) {
	var a models.SmartPiPhase = models.PhaseA
	c := calibrationConfig(true)
	c.MeasureCurrent = map[models.SmartPiPhase]bool{a: true}
	c.CTType = map[models.SmartPiPhase]string{a: "YHDC_SCT013"}
	c.CurrentDirection = map[models.SmartPiPhase]bool{}
	want := 0.99 * 1.005 * 1.02 * CTTypes["YHDC_SCT013"].PowerCorrectionFactor
	if got, ok := activeWattsPerLSB(c, a); !ok || math.Abs(got-want) > 1e-12 {
		t.Errorf("got %v (ok %v), want %v", got, ok, want)
	}
	// the offset in watts holds after the factors: the register value times
	// the watts of an xWATTOS LSB gives it back
	value, _ := PowerOffsetRegister(2.2, want)
	if back := float64(value) / powerOffsetLSBsPerWattLSB * want; math.Abs(back-2.2) > want/powerOffsetLSBsPerWattLSB {
		t.Errorf("2.2 W -> %d -> %v W", value, back)
	}
	c.CurrentDirection[a] = true
	if got, _ := activeWattsPerLSB(c, a); math.Abs(got+want) > 1e-12 {
		t.Errorf("inverted: got %v, want %v", got, -want)
	}
	c.MeasureCurrent[a] = false
	if _, ok := activeWattsPerLSB(c, a); ok {
		t.Errorf("no current measured: ok")
	}
	c.CalibrationoffsetP = map[models.SmartPiPhase]float64{a: 2.2}
	if watts, value, _ := powerOffset(c, a); watts != 0 || value != 0 {
		t.Errorf("no current measured: got %v W, %d", watts, value)
	}
}
