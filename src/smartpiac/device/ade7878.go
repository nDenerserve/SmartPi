/*
    Copyright (C) Jens Ramhorst
	  This file is part of SmartPi.
    SmartPi is free software: you can redistribute it and/or modify
    it under the terms of the GNU General Public License as published by
    the Free Software Foundation, either version 3 of the License, or
    (at your option) any later version.
    SmartPi is distributed in the hope that it will be useful,
    but WITHOUT ANY WARRANTY; without even the implied warranty of
    MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
    GNU General Public License for more details.
    You should have received a copy of the GNU General Public License
    along with SmartPi.  If not, see <http://www.gnu.org/licenses/>.
    Diese Datei ist Teil von SmartPi.
    SmartPi ist Freie Software: Sie können es unter den Bedingungen
    der GNU General Public License, wie von der Free Software Foundation,
    Version 3 der Lizenz oder (nach Ihrer Wahl) jeder späteren
    veröffentlichten Version, weiterverbreiten und/oder modifizieren.
    SmartPi wird in der Hoffnung, dass es nützlich sein wird, aber
    OHNE JEDE GEWÄHRLEISTUNG, bereitgestellt; sogar ohne die implizite
    Gewährleistung der MARKTFÄHIGKEIT oder EIGNUNG FÜR EINEN BESTIMMTEN ZWECK.
    Siehe die GNU General Public License für weitere Details.
    Sie sollten eine Kopie der GNU General Public License zusammen mit diesem
    Programm erhalten haben. Wenn nicht, siehe <http://www.gnu.org/licenses/>.
*/

package smartpiacDevice

import (
	"encoding/binary"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/nDenerserve/SmartPi/models"

	"github.com/nDenerserve/SmartPi/smartpi/config"

	"periph.io/x/conn/v3/gpio"
	"periph.io/x/host/v3"
	"periph.io/x/host/v3/rpi"

	"golang.org/x/exp/io/i2c"

	log "github.com/sirupsen/logrus"
)

const (
	ADE7878_ADDR int     = 0x38
	SAMPLES      int     = 100
	ade7878Clock float64 = 256000
	halfCircle   float64 = math.Pi / 180.0
)

var (
	calibrationCurveFactorCurrent = 1.0
	calibrationCurveFactorPower   = 1.0
	rms_factor_current            float64
)

var MainPhases = []models.SmartPiPhase{models.PhaseA, models.PhaseB, models.PhaseC}

type CTFactors struct {
	CurrentResistor, CurrentClampFactor, CurrentRmsOffset, VoltageRmsOffset, PowerCorrectionFactor float64
}

var (
	CTTypes = map[string]CTFactors{
		"YHDC_SCT013": CTFactors{
			CurrentResistor:       7.5,
			CurrentClampFactor:    0.05,
			CurrentRmsOffset:      1.032,
			VoltageRmsOffset:      1.0,
			PowerCorrectionFactor: 0.019413,
		},
		"YHDC_SCT4333QL": CTFactors{
			CurrentResistor:       7.5,
			CurrentClampFactor:    (1.0 / 60.0),
			CurrentRmsOffset:      1.032,
			VoltageRmsOffset:      1.0,
			PowerCorrectionFactor: 0.019413,
		},
		"400A/033V": CTFactors{
			CurrentResistor:       1.0,
			CurrentClampFactor:    0.08325,
			CurrentRmsOffset:      1.010725941,
			VoltageRmsOffset:      1.0,
			PowerCorrectionFactor: 0.042929856,
		},
		"X/1A": CTFactors{
			CurrentResistor:       0.33,
			CurrentClampFactor:    1.0,
			CurrentRmsOffset:      1.010725941,
			VoltageRmsOffset:      1.0,
			PowerCorrectionFactor: 0.043861,
		},
		"X/5A": CTFactors{
			CurrentResistor:       0.068,
			CurrentClampFactor:    5.0,
			CurrentRmsOffset:      1.010725941,
			VoltageRmsOffset:      1.0,
			PowerCorrectionFactor: 0.043861,
		},
		// Special type for a customer order: that SmartPi had a modified
		// burden resistor of 3.75 Ohm instead of the standard 7.5 Ohm. It
		// is wrong on every standard SmartPi (current reads twice too high)
		// and therefore deliberately not offered in the web UI - kept only so
		// that this customer's config keeps working. A 600A/100mA CT on a
		// standard SmartPi is set up as "X/mA" (600 A / 100 mA) instead.
		"600A/100mA": CTFactors{
			CurrentResistor:       3.75,
			CurrentClampFactor:    (0.1 / 6),
			CurrentRmsOffset:      1.032,
			VoltageRmsOffset:      1.0,
			PowerCorrectionFactor: 0.019413,
		},
		// Current-output CT with any ratio, e.g. 100A/50mA, 200A/100mA: the
		// secondary current flows through the same burden as that of
		// "YHDC_SCT013" (100A/50mA), so it shares its correction factors;
		// the clamp factor follows from CTTypePrimaryCurrent and
		// CTTypeSecondaryCurrent, see currentClampFactor.
		"X/mA": CTFactors{
			CurrentResistor:       7.5,
			CurrentClampFactor:    0,
			CurrentRmsOffset:      1.032,
			VoltageRmsOffset:      1.0,
			PowerCorrectionFactor: 0.019413,
		},
		"ROGOWSKI": CTFactors{
			CurrentResistor:       1.0,
			CurrentClampFactor:    1.0,
			CurrentRmsOffset:      1.010725941,
			VoltageRmsOffset:      1.0,
			PowerCorrectionFactor: 0.043861,
		},
	}
)

// Fetch a number of bytes from the device and convert it to an int.
func DeviceFetchInt(d *i2c.Device, l int, cmd []byte) int64 {
	startTime := time.Now()
	err := d.Write(cmd)
	if err != nil {
		panic(err)
	}
	data := make([]byte, l)
	err = d.Read(data)
	if err != nil {
		panic(err)
	}
	var result int64
	switch l {
	case 8:
		result = int64(binary.BigEndian.Uint64(data))
	case 4:
		result = int64(int32(binary.BigEndian.Uint32(data)))
	case 2:
		result = int64(int16(binary.BigEndian.Uint16(data)))
	default:
		panic(fmt.Errorf("Invalid byte length for int conversion %d", l))
	}
	log.Debugf("DeviceFetchInt: %s cmd: %x data: %x result: %d", time.Since(startTime), cmd, data, result)
	return result
}

func resetADE7878() {

	// Load all the drivers:
	if _, err := host.Init(); err != nil {
		log.Fatal(err)
	}

	println("RESET")
	rpi.P1_7.Out(gpio.High)
	time.Sleep(3 * time.Second)
	rpi.P1_7.Out(gpio.Low)
	time.Sleep(time.Second)
	// p, err := rpi.OpenPin(4, rpi.OUT)
	// if err != nil {
	// 	panic(err)
	// }
	// defer p.Close()
	// p.Write(rpi.HIGH)
	// time.Sleep(3 * time.Second)
	// p.Write(rpi.LOW)
	// time.Sleep(time.Second)
}

func initPiForADE7878() {
	/*
	   p, err := rpi.OpenPin(4, rpi.OUT)
	   if err != nil {
	       panic(err)
	   }
	   defer p.Close()
	   p.Write(rpi.HIGH)*/

}

func WriteRegister(d *i2c.Device, register string, data ...byte) (err error) {
	return d.Write(append(ADE7878REG[register], data...))
}

// Limits of the xPHCAL registers (ADE7878 data sheet, Phase Compensation):
// up to 383 LSBs delay of the current (current leads the voltage) or up to 63
// LSBs delay of the voltage (current lags), one LSB is 1/1.024 MHz.
const (
	phaseCalibrationMaxLead = 383
	phaseCalibrationMaxLag  = 63
)

var phaseCalibrationRegisters = map[models.SmartPiPhase]string{
	models.PhaseA: "APHCAL",
	models.PhaseB: "BPHCAL",
	models.PhaseC: "CPHCAL",
}

// PhaseCalibrationRegister converts the phase error of a current transformer
// (degrees, voltage as reference, negative if the current leads) into the
// value of the xPHCAL register (data sheet, equation 8): the number of LSBs
// for a lead, 512 plus the number of LSBs for a lag. An error beyond the
// range of the register (-6.732 to +1.107 degrees at 50 Hz) is limited to it,
// limited reports that.
func PhaseCalibrationRegister(degrees, frequency float64) (value uint16, limited bool) {
	resolution := 360.0 * frequency / ade7878PhaseCalibrationClock
	lsb := math.Round(math.Abs(degrees) / resolution)
	if degrees <= 0 {
		if lsb > phaseCalibrationMaxLead {
			return phaseCalibrationMaxLead, true
		}
		return uint16(lsb), false
	}
	if lsb > phaseCalibrationMaxLag {
		return 512 + phaseCalibrationMaxLag, true
	}
	return 512 + uint16(lsb), false
}

// ade7878PhaseCalibrationClock is the clock of the phase compensation.
const ade7878PhaseCalibrationClock = 1.024e6

// appliedPhaseCalibration holds the xPHCAL values last written per phase.
var appliedPhaseCalibration = map[models.SmartPiPhase]uint16{}

// ApplyPhaseCalibration writes CalibrationoffsetPhi into the xPHCAL registers if
// it changed since the last call, so that a reload of /etc/smartpiAC takes
// effect while measuring. xPHCAL is not part of the write protected DSP RAM
// and can be written while the DSP runs. Call it from the goroutine that reads
// the device.
func ApplyPhaseCalibration(d *i2c.Device, c *config.SmartPiACConfig) {
	calibrationoffsetPhi := c.CalibrationoffsetPhi
	for _, phase := range MainPhases {
		degrees := calibrationoffsetPhi[phase]
		value, limited := PhaseCalibrationRegister(degrees, c.PowerFrequency)
		if applied, ok := appliedPhaseCalibration[phase]; ok && applied == value {
			continue
		}
		if limited {
			log.Warnf("calibrationoffsetPhi_%s = %g is beyond the range of the ADE7878, using %#x", phase.PhaseNumber(), degrees, value)
		}
		if err := WriteRegister(d, phaseCalibrationRegisters[phase], byte(value>>8), byte(value)); err != nil {
			log.Errorf("writing %s: %v", phaseCalibrationRegisters[phase], err)
			continue
		}
		appliedPhaseCalibration[phase] = value
		log.Infof("phase calibration %s: %g degrees, %s = %#x", phase, degrees, phaseCalibrationRegisters[phase], value)
	}
}

var powerOffsetRegisters = map[models.SmartPiPhase]string{
	models.PhaseA: "AWATTOS",
	models.PhaseB: "BWATTOS",
	models.PhaseC: "CWATTOS",
}

// The xWATTOS registers are added to the output of LPF2, whose full scale is
// PMAX; the xWATT registers hold that output divided by 2^4 (data sheet,
// Active Power Offset Calibration and equation 20). So one LSB of xWATT is 16
// LSBs of xWATTOS. xWATTOS is a 24-bit signed register.
const (
	powerOffsetLSBsPerWattLSB = 16
	powerOffsetMax            = 1<<23 - 1
	powerOffsetMin            = -1 << 23
)

// activeWattsPerLSB returns the active power in watts that one LSB of the
// xWATT register of the phase stands for, as ReadActiveWatts scales it
// (negative if CurrentDirection inverts the phase). ok is false if the phase
// does not measure power.
func activeWattsPerLSB(c *config.SmartPiACConfig, phase models.SmartPiPhase) (watts float64, ok bool) {
	pcf, ctOK := powerScaleFactor(c, phase)
	if !c.MeasureCurrent[phase] || !ctOK {
		return 0, false
	}
	watts = calibrationCurveFactorCurrent * calibrationCurveFactorPower * activePowerCalibrationFactor(c, phase) * CTTypes[c.CTType[phase]].PowerCorrectionFactor / pcf
	if c.CurrentDirection[phase] {
		watts *= -1
	}
	return watts, watts != 0
}

// PowerOffsetRegister converts an offset of the active power in watts into
// the value of the xWATTOS register, given the watts of one LSB of xWATT
// (activeWattsPerLSB). An offset beyond the range of the register is limited
// to it, limited reports that.
func PowerOffsetRegister(watts, wattsPerLSB float64) (value int32, limited bool) {
	if watts == 0 || wattsPerLSB == 0 {
		return 0, false
	}
	lsb := math.Round(watts / wattsPerLSB * powerOffsetLSBsPerWattLSB)
	if lsb > powerOffsetMax {
		return powerOffsetMax, true
	}
	if lsb < powerOffsetMin {
		return powerOffsetMin, true
	}
	return int32(lsb), false
}

// zpse encodes a 24-bit signed register value for the serial port: 32 bits,
// the four MSBs 0, sign extended to 28 bits (data sheet, 32 ZPSE).
func zpse(value int32) []byte {
	u := uint32(value) & 0x0FFFFFFF
	return []byte{byte(u >> 24), byte(u >> 16), byte(u >> 8), byte(u)}
}

// unzpse decodes a 32 ZPSE register value read from the serial port.
func unzpse(raw int64) int32 {
	return int32(uint32(raw)<<4) >> 4
}

// powerOffset returns CalibrationoffsetP of the phase (0 if the phase does not
// measure power) and the xWATTOS value for it.
func powerOffset(c *config.SmartPiACConfig, phase models.SmartPiPhase) (watts float64, value int32, limited bool) {
	wattsPerLSB, ok := activeWattsPerLSB(c, phase)
	if ok {
		watts = c.CalibrationoffsetP[phase]
	}
	value, limited = PowerOffsetRegister(watts, wattsPerLSB)
	return watts, value, limited
}

// appliedPowerOffset holds the xWATTOS values last written per phase.
var appliedPowerOffset = map[models.SmartPiPhase]int32{}

// writePowerOffset writes the xWATTOS registers whose value (from
// CalibrationoffsetP and the scale of the phase) changed since the last call.
// The last register written is written twice more, so that it reaches the
// RAM (data sheet: write the last register in the queue three times). The
// write protection of the DSP data memory must be off. changed reports
// whether a register was written.
func writePowerOffset(d *i2c.Device, c *config.SmartPiACConfig) (changed bool) {
	var last string
	var lastValue int32
	for _, phase := range MainPhases {
		watts, value, limited := powerOffset(c, phase)
		if applied, ok := appliedPowerOffset[phase]; ok && applied == value {
			continue
		}
		if limited {
			log.Warnf("calibrationoffsetP_%s = %g is beyond the range of the ADE7878, using %d", phase.PhaseNumber(), watts, value)
		}
		if err := WriteRegister(d, powerOffsetRegisters[phase], zpse(value)...); err != nil {
			log.Errorf("writing %s: %v", powerOffsetRegisters[phase], err)
			continue
		}
		appliedPowerOffset[phase] = value
		last, lastValue, changed = powerOffsetRegisters[phase], value, true
		log.Infof("power offset %s: %g W, %s = %d", phase, watts, powerOffsetRegisters[phase], value)
	}
	if changed {
		for i := 0; i < 2; i++ {
			if err := WriteRegister(d, last, zpse(lastValue)...); err != nil {
				log.Errorf("writing %s: %v", last, err)
			}
		}
	}
	return changed
}

// ApplyPowerOffset writes CalibrationoffsetP into the xWATTOS registers if it
// (or a calibration factor that scales it) changed since the last call, so
// that a reload of /etc/smartpiAC takes effect while measuring. xWATTOS lies
// in the write protected DSP data memory: the protection is lifted for the
// write and set again afterwards; the DSP need not be stopped. The values are
// read back and a mismatch is logged. Call it from the goroutine that reads
// the device.
func ApplyPowerOffset(d *i2c.Device, c *config.SmartPiACConfig) {
	pending := false
	for _, phase := range MainPhases {
		_, value, _ := powerOffset(c, phase)
		if applied, ok := appliedPowerOffset[phase]; !ok || applied != value {
			pending = true
		}
	}
	if !pending {
		return
	}
	if err := setDataMemoryProtection(d, false); err != nil {
		log.Errorf("lifting the write protection: %v", err)
		return
	}
	writePowerOffset(d, c)
	if err := setDataMemoryProtection(d, true); err != nil {
		log.Errorf("setting the write protection: %v", err)
	}
	for _, phase := range MainPhases {
		if got := unzpse(DeviceFetchInt(d, 4, ADE7878REG[powerOffsetRegisters[phase]])); got != appliedPowerOffset[phase] {
			log.Errorf("%s reads %d, written %d", powerOffsetRegisters[phase], got, appliedPowerOffset[phase])
		}
	}
}

// setDataMemoryProtection sets or lifts the write protection of the DSP data
// memory (0xAD to 0xE7FE, then 0x80 or 0x00 to 0xE7E3).
func setDataMemoryProtection(d *i2c.Device, on bool) error {
	if err := d.Write([]byte{0xE7, 0xFE, 0xAD}); err != nil {
		return err
	}
	var value byte
	if on {
		value = 0x80
	}
	return d.Write([]byte{0xE7, 0xE3, value})
}

func InitADE7878(c *config.SmartPiACConfig) (*i2c.Device, error) {

	// **** Opening and closing the i2c fixes an error that incorrect values are displayed on pahse 2 and 3 when the program is restarted.

	d, erre := i2c.Open(&i2c.Devfs{Dev: c.I2CDevice}, ADE7878_ADDR)
	if erre != nil {
		panic(erre)
	}

	time.Sleep(time.Second)

	erre = d.Close()
	if erre != nil {
		panic(erre)
	}

	// **** END of fix

	d, err := i2c.Open(&i2c.Devfs{Dev: c.I2CDevice}, ADE7878_ADDR)
	if err != nil {
		panic(err)
	}

	// 0xEC01 (CONFIG2-REGISTER)
	// 00000010 --> I2C-Lock
	//err = d.Write(append(ADE7878REG["CONFIG2"], 0x02))
	err = WriteRegister(d, "CONFIG2", 0x02)
	if err != nil {
		panic(err)
	}

	// 0xE1
	err = d.Write([]byte{0xEC})
	if err != nil {
		panic(err)
	}

	// Read i2cLock
	i2cLock := make([]byte, 1)
	err = d.Read(i2cLock)
	if err != nil {
		panic(err)
	}

	// 0xE7FE writeprotection
	err = d.Write([]byte{0xE7, 0xFE, 0xAD})
	if err != nil {
		panic(err)
	}

	// 0xE7E3 writeprotection OFF
	err = d.Write([]byte{0xE7, 0xE3, 0x00})
	if err != nil {
		panic(err)
	}

	// // 0x43B6 (HPFDIS-REGISTER)
	// err = d.Write(append(ADE7878REG["HPFDIS"], 0x00, 0x00, 0x00, 0x00})
	// if err != nil {
	//     panic(err)
	// }

	// 0x43B5 (DICOEFF-REGISTER)
	err = WriteRegister(d, "DICOEFF", 0x0F, 0xFF, 0x80, 0x00)
	if err != nil {
		panic(err)
	}

	if c.Integrator == true {

		// 0xE618 (CONFIG-REGISTER)
		err = WriteRegister(d, "CONFIG", 0x00, 0x01)
		if err != nil {
			panic(err)
		}

	}

	// Set the right power frequency to the COMPMODE-REGISTER.
	// 0xE60E (COMPMODE-REGISTER)
	if c.PowerFrequency == 60 {
		// 0x41FF 60Hz
		err = WriteRegister(d, "COMPMODE", 0x41, 0xFF)
	} else {
		// 0x01FF 50Hz
		err = WriteRegister(d, "COMPMODE", 0x01, 0xFF)
	}
	if err != nil {
		panic(err)
	}

	// 0xE614-0xE616 (xPHCAL-REGISTERS), phase error of the CTs
	appliedPhaseCalibration = map[models.SmartPiPhase]uint16{}
	ApplyPhaseCalibration(d, c)

	//0x43AB (WTHR1-REGISTER)
	err = WriteRegister(d, "WTHR1", 0x00, 0x00, 0x00, 0x17)
	if err != nil {
		panic(err)
	}

	//0x43AC (WTHR0-REGISTER)
	err = WriteRegister(d, "WTHR0", 0x00, 0x85, 0x60, 0x16)
	if err != nil {
		panic(err)
	}

	// // 0x43AD (VARTHR1-REGISTER)
	// err = d.Write(append(ADE7878REG["VARTHR1"], 0x17, 0x85, 0x60, 0x16))
	// if err != nil {
	//     panic(err)
	// }
	//
	// // 0x43AE (VARTHR0-REGISTER)
	// err = d.Write(append(ADE7878REG["VARTHR0"], 0x17, 0x85, 0x60, 0x16))
	// if err != nil {
	//     panic(err)
	// }
	//
	// // 0x43A9 (VATHR1-REGISTER)
	// err = d.Write(append(ADE7878REG["VATHR1"], 0x17, 0x85, 0x60, 0x16))
	// if err != nil {
	//     panic(err)
	// }
	//
	// // 0x43AA (VATHR0-REGISTER)
	// err = d.Write(append(ADE7878REG["VATHR0"], 0x17, 0x85, 0x60, 0x16))
	// if err != nil {
	//     panic(err)
	// }

	// 0x43B3 (VLEVEL-REGISTER)
	err = WriteRegister(d, "VLEVEL", 0x00, 0x0C, 0xEC, 0x85)
	if err != nil {
		panic(err)
	}

	time.Sleep(875 * time.Millisecond)

	// // 0x4381 (AVGAIN-REGISTER)
	// outcome := DeviceFetchInt(d, 4, ADE7878REG["AVGAIN"])
	// fmt.Printf("AVGAIN-REGISTER VORHER%g   %x %x %x %x \n", outcome, data[0], data[1], data[2], data[3])

	// 0x4381 (AVGAIN-REGISTER)
	err = WriteRegister(d, "AVGAIN", 0xFF, 0xFC, 0x1C, 0xC2)
	if err != nil {
		panic(err)
	}

	// 0x4383 (BVGAIN-REGISTER)
	err = WriteRegister(d, "BVGAIN", 0xFF, 0xFB, 0xCA, 0x60)
	// err = WriteRegister(d, "BVGAIN", 0xFF, 0xFC, 0x1C, 0xC2)
	if err != nil {
		panic(err)
	}

	// 0x4385 (CVGAIN-REGISTER)
	err = WriteRegister(d, "CVGAIN", 0xFF, 0xFC, 0x12, 0xDE)
	// err = WriteRegister(d, "CVGAIN", 0xFF, 0xFC, 0x1C, 0xC2)
	if err != nil {
		panic(err)
	}

	// err = WriteRegister(d, "AIRMSOS", 0x11, 0x47, 0xE9)
	// if err != nil {
	// 	panic(err)
	// }

	err = WriteRegister(d, "AIRMSOS", 0x0F, 0xFD, 0x40, 0xE0)
	if err != nil {
		panic(err)
	}

	err = WriteRegister(d, "BIRMSOS", 0x0F, 0xFD, 0x40, 0xE0)
	if err != nil {
		panic(err)
	}

	err = WriteRegister(d, "CIRMSOS", 0x0F, 0xFD, 0x40, 0xE0)
	if err != nil {
		panic(err)
	}

	err = WriteRegister(d, "NIRMSOS", 0x0F, 0xFD, 0x40, 0xE0)
	if err != nil {
		panic(err)
	}

	// Line cycle mode
	// 0xE702 LCYCMODE
	err = WriteRegister(d, "LCYCMODE", 0x0F)
	if err != nil {
		panic(err)
	}

	// Line cycle mode count
	// 0xE60C LINECYC
	err = WriteRegister(d, "LINECYC", 0xC8)
	if err != nil {
		panic(err)
	}

	// 0x4392, 0x4394, 0x4396 (xWATTOS-REGISTERS), offset of the active power,
	// written last of the DSP data memory registers
	appliedPowerOffset = map[models.SmartPiPhase]int32{}
	writePowerOffset(d, c)

	// 0xE7FE writeprotection
	err = d.Write([]byte{0xE7, 0xFE, 0xAD})
	if err != nil {
		panic(err)
	}

	// 0xE7E3 writeprotection
	err = d.Write([]byte{0xE7, 0xE3, 0x80})
	if err != nil {
		panic(err)
	}

	// 0xE228 (RUN-Register)
	err = WriteRegister(d, "RUN", 0x00, 0x01)
	if err != nil {
		panic(err)
	}

	return d, nil
}

// Plausibility limit of the secondary current of an "X/mA" CT.
const ctMaxSecondaryCurrent = 100.0 // mA

// ValidCustomCT reports whether the "X/mA" settings of phase can be used:
// a positive primary current and a secondary current in (0, 100] mA.
func ValidCustomCT(c *config.SmartPiACConfig, phase models.SmartPiPhase) bool {
	is := c.CTTypeSecondaryCurrent[phase]
	return c.CTTypePrimaryCurrent[phase] > 0 && is > 0 && is <= ctMaxSecondaryCurrent
}

// warnedCustomCT keeps the invalid-config warning to once per phase
// instead of once per reading.
var (
	warnedCustomCT     = make(map[models.SmartPiPhase]bool)
	warnedCustomCTLock sync.Mutex
)

// currentClampFactor is the CT's secondary output per 100A primary (A, or
// V for voltage-output CTs) that ReadCurrent divides by. ok is false for an
// unusable "X/mA" configuration; that phase then reads 0.
func currentClampFactor(c *config.SmartPiACConfig, phase models.SmartPiPhase) (ccf float64, ok bool) {
	ct := c.CTType[phase]
	switch ct {
	case "YHDC_SCT013", "YHDC_SCT4333QL", "400A/033V", "600A/100mA":
		return CTTypes[ct].CurrentClampFactor, true
	case "ROGOWSKI":
		return CTTypes[ct].CurrentClampFactor / (100.0 / (float64(c.CTTypeRogowskiVoltage[phase])) * 100.0), true
	case "X/mA":
		warnedCustomCTLock.Lock()
		defer warnedCustomCTLock.Unlock()
		if !ValidCustomCT(c, phase) {
			if !warnedCustomCT[phase] {
				log.Warnf("phase %v: CT type X/mA needs a primary current > 0 A and a secondary current of 0-%.0f mA, got %d A / %v mA - current and power read as 0", phase, ctMaxSecondaryCurrent, c.CTTypePrimaryCurrent[phase], c.CTTypeSecondaryCurrent[phase])
				warnedCustomCT[phase] = true
			}
			return 0, false
		}
		warnedCustomCT[phase] = false
		// secondary A per 100A primary, e.g. 100A/50mA -> 0.05, same as "YHDC_SCT013"
		return c.CTTypeSecondaryCurrent[phase] / 1000.0 / float64(c.CTTypePrimaryCurrent[phase]) * 100.0, true
	default:
		return CTTypes[ct].CurrentClampFactor / (float64(c.CTTypePrimaryCurrent[phase]) / 100.0), true
	}
}

// powerScaleFactor is the divisor ("pcf") that scales the ADE7878's power
// and energy registers to the CT. ok as for currentClampFactor.
func powerScaleFactor(c *config.SmartPiACConfig, phase models.SmartPiPhase) (pcf float64, ok bool) {
	switch c.CTType[phase] {
	case "YHDC_SCT013":
		return 1.0, true
	case "400A/033V":
		return 0.5, true
	case "YHDC_SCT4333QL", "600A/100mA":
		return 1.0 / 3.0, true
	case "ROGOWSKI":
		return (float64(c.CTTypeRogowskiVoltage[phase])) / 1635.43, true
	case "X/mA":
		// Power per register count is proportional to the CT's primary
		// per secondary current; scaled from "YHDC_SCT013" (pcf 1 at
		// 100A/50mA - "YHDC_SCT4333QL", 1/60 per 100A, has 1/3 the same way).
		if !ValidCustomCT(c, phase) {
			return 0, false
		}
		return (c.CTTypeSecondaryCurrent[phase] / float64(c.CTTypePrimaryCurrent[phase])) / (50.0 / 100.0), true
	default:
		return 200 / (float64(c.CTTypePrimaryCurrent[phase])), true
	}
}

func ReadCurrent(d *i2c.Device, c *config.SmartPiACConfig, phase models.SmartPiPhase) (current float64) {
	command := make([]byte, 2)
	switch phase {
	case models.PhaseA:
		command = ADE7878REG["AIRMS"] // 0x43C0 (AIRMS; Current rms an A)
	case models.PhaseB:
		command = ADE7878REG["BIRMS"] // 0x43C2 (AIRMS; Current rms an B)
	case models.PhaseC:
		command = ADE7878REG["CIRMS"] // 0x43C4 (AIRMS; Current rms an C)
	case models.PhaseN:
		command = ADE7878REG["NIRMS"] // 0x43C6 (AIRMS; Current rms an N)
	default:
		panic(fmt.Errorf("Invalid phase %q", phase))
	}

	var rmsFactor float64
	switch c.PowerFrequency {
	case 60:
		rmsFactor = 3493258.0 // 60Hz
	case 50:
		rmsFactor = 4191910.0 // 50Hz
	default:
		panic(fmt.Errorf("Invalid frequency %g", c.PowerFrequency))
	}

	ccf, ctOK := currentClampFactor(c, phase)
	if c.MeasureCurrent[phase] && ctOK {
		outcome := float64(DeviceFetchInt(d, 4, command))
		cr := CTTypes[c.CTType[phase]].CurrentResistor
		oc := CTTypes[c.CTType[phase]].CurrentRmsOffset
		// outcome = outcome - 7300
		current = (((((outcome * 0.3535) / rmsFactor) / cr) / ccf) * 100.0 * oc * c.CalibrationfactorI[phase])

		//calibration curves
		// if c.CTType[phase] == "YHDC_SCT013" {
		// 	if math.Abs(current) < 70.0 {
		// 		calibrationCurveFactorCurrent = 0.004591484821337*math.Log1p(current-1) + 0.982318924023796
		// 	} else {
		// 		calibrationCurveFactorCurrent = 1.00246306639231
		// 	}
		// } else if c.CTType[phase] == "400A/033V" {
		// 	if math.Abs(current) < 100.0 {
		// 		calibrationCurveFactorCurrent = -0.002946348708069*math.Log1p(current-1) + 1.04752234441994
		// 	} else {
		// 		calibrationCurveFactorCurrent = 1.035
		// 	}
		// } else {
		// 	calibrationCurveFactorCurrent = 1.0
		// }
		current = current * calibrationCurveFactorCurrent
		current = CurrentOffsetCorrection(current, c.CalibrationoffsetI[phase])
	} else {
		current = 0.0
	}
	return current
}

// CurrentOffsetCorrection removes the RMS offset (CalibrationoffsetI) from a
// current: noise adds to the current in quadrature, so the current is
// sqrt(current^2 - offset^2), and 0 if it is not above the offset.
func CurrentOffsetCorrection(current, offset float64) float64 {
	if !(offset > 0) {
		return current
	}
	if current <= offset {
		return 0
	}
	return math.Sqrt(current*current - offset*offset)
}

func ReadVoltage(d *i2c.Device, c *config.SmartPiACConfig, phase models.SmartPiPhase) (voltage float64, measureVoltage bool) {
	command := make([]byte, 2)
	switch phase {
	case models.PhaseA:
		command = []byte{0x43, 0xC1} // 0x43C1 (AVRMS; Voltage RMS phase A)
	case models.PhaseB:
		command = []byte{0x43, 0xC3} // 0x43C3 (BVRMS; Voltage RMS phase B)
	case models.PhaseC:
		command = []byte{0x43, 0xC5} // 0x43C5 (BVRMS; Voltage RMS phase C)
	default:
		panic(fmt.Errorf("Invalid phase %q", phase))
	}
	// fmt.Println("CalibrationfactorU: ", phase, "  ", c.CalibrationfactorU[phase])
	voltage = (float64(DeviceFetchInt(d, 4, command)) / 1e+4) * c.CalibrationfactorU[phase]

	measureVoltage = true
	if !c.MeasureVoltage[phase] {
		voltage = c.Voltage[phase]
		measureVoltage = false
	}

	return voltage, measureVoltage
}

// powerCalibrationFactor returns the factor by which the power and energy
// registers must be scaled so that they match the calibrated current and
// voltage (S = U * I). The voltage factor only applies if the voltage is
// actually measured. Active power and energy get CalibrationfactorP (and
// CalibrationfactorE) on top, see activePowerCalibrationFactor.
func powerCalibrationFactor(c *config.SmartPiACConfig, phase models.SmartPiPhase) float64 {
	factor := c.CalibrationfactorI[phase]
	if c.MeasureVoltage[phase] {
		factor *= c.CalibrationfactorU[phase]
	}
	return factor
}

// activePowerCalibrationFactor returns the factor for the active power: that
// of the RMS values times CalibrationfactorP. Apparent and reactive power are
// not scaled by CalibrationfactorP, so it shows in the power factor as well.
func activePowerCalibrationFactor(c *config.SmartPiACConfig, phase models.SmartPiPhase) float64 {
	return powerCalibrationFactor(c, phase) * config.CalibrationFactor(c.CalibrationfactorP, phase)
}

// EnergyCalibrationFactor returns the factor by which the energy derived from
// the (already calibrated) active power is scaled, i.e. CalibrationfactorE.
func EnergyCalibrationFactor(c *config.SmartPiACConfig, phase models.SmartPiPhase) float64 {
	return config.CalibrationFactor(c.CalibrationfactorE, phase)
}

func ReadActiveWatts(d *i2c.Device, c *config.SmartPiACConfig, phase models.SmartPiPhase) (watts float64) {
	command := make([]byte, 2)
	switch phase {
	case models.PhaseA:
		command = []byte{0xE5, 0x13} // 0xE513 (AWATT total active power phase A)
	case models.PhaseB:
		command = []byte{0xE5, 0x14} // 0xE514 (BWATT total active power phase B)
	case models.PhaseC:
		command = []byte{0xE5, 0x15} // 0xE515 (CWATT total active power phase C)
	default:
		panic(fmt.Errorf("Invalid phase %q", phase))
	}

	pcf, ctOK := powerScaleFactor(c, phase)

	outcome := float64(DeviceFetchInt(d, 4, command))
	if c.MeasureCurrent[phase] && ctOK {
		watts = outcome * calibrationCurveFactorCurrent * activePowerCalibrationFactor(c, phase) * CTTypes[c.CTType[phase]].PowerCorrectionFactor / pcf
	} else {
		watts = 0.0
	}
	if c.CurrentDirection[phase] {
		watts *= -1
	}

	//calibration curves
	// if c.CTType[phase] == "YHDC_SCT013" {

	// 	if math.Abs(watts) < 18000.0 {
	// 		calibrationCurveFactorPower = 0.001855740652181*math.Log1p(watts-1) + 1.01456039967075
	// 		fmt.Print("CalibrationCurve: ")
	// 		fmt.Println(calibrationCurveFactorPower)
	// 	} else {
	// 		calibrationCurveFactorPower = 0.994460375354525
	// 		fmt.Print("CalibrationCurve2: ")
	// 		fmt.Println(calibrationCurveFactorPower)
	// 	}

	// } else if c.CTType[phase] == "400A/033V" {
	// 	if math.Abs(watts) < 530000.0 {
	// 		calibrationCurveFactorPower = -0.004876896009306*math.Log1p(watts-1) + 1.07274818852909
	// 	} else {
	// 		calibrationCurveFactorPower = 1.01983381
	// 	}
	// } else {
	// 	calibrationCurveFactorPower = 1.0
	// }

	watts = watts * calibrationCurveFactorPower

	return watts
}

func ReadActiveEnergy(d *i2c.Device, c *config.SmartPiACConfig, phase models.SmartPiPhase) (energy float64) {
	command := make([]byte, 2)
	switch phase {
	case models.PhaseA:
		command = ADE7878REG["AWATTHR"] // 0xE400 (AWATTHR total active energy phase A)
	case models.PhaseB:
		command = ADE7878REG["BWATTHR"] // 0xE401 (BWATTHR total active energy phase B)
	case models.PhaseC:
		command = ADE7878REG["CWATTHR"] // 0xE402 (CWATTHR total active energy phase C)
	default:
		panic(fmt.Errorf("Invalid phase %q", phase))
	}

	pcf, ctOK := powerScaleFactor(c, phase)

	outcome := float64(DeviceFetchInt(d, 4, command))
	if !ctOK {
		return 0
	}

	energy = outcome * calibrationCurveFactorCurrent * calibrationCurveFactorPower * activePowerCalibrationFactor(c, phase) * EnergyCalibrationFactor(c, phase) / pcf

	// if c.CurrentDirection[phase] {
	// 	watts *= -1
	// }

	return energy
}

func ReadAngle(d *i2c.Device, c *config.SmartPiACConfig, phase models.SmartPiPhase) (angle float64) {
	command := make([]byte, 2)
	switch phase {
	case models.PhaseA:
		command = []byte{0xE6, 0x01} // 0xE601 (ANGLE0 cosphi an A)
	case models.PhaseB:
		command = []byte{0xE6, 0x02} // 0xE602 (ANGLE1 cosphi an B)
	case models.PhaseC:
		command = []byte{0xE6, 0x03} // 0xE603 (ANGLE2 cosphi an C)
	default:
		panic(fmt.Errorf("Invalid phase %q", phase))
	}

	if c.MeasureVoltage[phase] {
		outcome := float64(DeviceFetchInt(d, 2, command))
		angle = math.Cos(outcome * 360 * c.PowerFrequency / ade7878Clock * halfCircle)
		if c.CurrentDirection[phase] {
			angle *= -1
		}
	} else {
		angle = 1.0
	}

	return angle
}

func ReadFrequency(d *i2c.Device, c *config.SmartPiACConfig, phase models.SmartPiPhase) (frequency float64) {
	command := make([]byte, 2)
	switch phase {
	case models.PhaseA:
		command = []byte{0xE7, 0x00, 0x1C} // 0xE7001C MMODE-Register measure frequency at VA
	case models.PhaseB:
		command = []byte{0xE7, 0x00, 0x1D} // 0xE7001D MMODE-Register measure frequency at VB
	case models.PhaseC:
		command = []byte{0xE7, 0x00, 0x1E} // 0xE7001E MMODE-Register measure frequency at VC
	default:
		panic(fmt.Errorf("Invalid phase %q", phase))
	}

	err := d.Write(command) // MMODE-Register measure frequency
	if err != nil {
		panic(err)
	}
	// Make sure we capture 3 full cycles at ~50Hz, 4 cycles at ~60Hz.
	time.Sleep(70 * time.Millisecond)
	// 0xE607 (PERIOD)
	outcome := float64(DeviceFetchInt(d, 2, []byte{0xE6, 0x07}))
	frequency = ade7878Clock / (outcome + 1)

	return frequency
}

func ReadApparentPower(d *i2c.Device, c *config.SmartPiACConfig, phase models.SmartPiPhase) float64 {
	command := make([]byte, 2)
	switch phase {
	case models.PhaseA:
		command = []byte{0xE5, 0x19} // 0xE519 (AVA total apparent power phase A)
	case models.PhaseB:
		command = []byte{0xE5, 0x1A} // 0xE51A (BVA total apparent power phase B)
	case models.PhaseC:
		command = []byte{0xE5, 0x1B} // 0xE51B (CVA total apparent power phase C)
	default:
		panic(fmt.Errorf("Invalid phase %q", phase))
	}

	pcf, ctOK := powerScaleFactor(c, phase)

	if c.MeasureCurrent[phase] && ctOK {
		outcome := float64(DeviceFetchInt(d, 4, command))
		return outcome * calibrationCurveFactorCurrent * calibrationCurveFactorPower * powerCalibrationFactor(c, phase) * CTTypes[c.CTType[phase]].PowerCorrectionFactor / pcf * 1.14989234
	} else {
		return 0.0
	}
}

func ReadReactivePower(d *i2c.Device, c *config.SmartPiACConfig, phase models.SmartPiPhase) (rewatts float64) {
	command := make([]byte, 2)
	switch phase {
	case models.PhaseA:
		command = []byte{0xE5, 0x16} // 0xE516 (AVAR total reactive power phase A)
	case models.PhaseB:
		command = []byte{0xE5, 0x17} // 0xE517 (AVAR total reactive power phase B)
	case models.PhaseC:
		command = []byte{0xE5, 0x18} // 0xE518 (AVAR total reactive power phase C)
	default:
		panic(fmt.Errorf("Invalid phase %q", phase))
	}

	pcf, ctOK := powerScaleFactor(c, phase)

	outcome := float64(DeviceFetchInt(d, 4, command))
	if c.MeasureCurrent[phase] && ctOK {
		rewatts = outcome * calibrationCurveFactorCurrent * calibrationCurveFactorPower * powerCalibrationFactor(c, phase) * CTTypes[c.CTType[phase]].PowerCorrectionFactor / pcf * 2.560177029
	} else {
		rewatts = 0.0
	}
	if c.CurrentDirection[phase] {
		rewatts *= -1
	}

	return rewatts
}

func CalculatePowerFactor(c *config.SmartPiACConfig, phase models.SmartPiPhase, watts float64, voltAmps float64, voltAmpsReactive float64) float64 {

	// watts and voltAmps both carry the CT's PowerCorrectionFactor, so it
	// cancels out in the ratio. Without apparent power there is no power factor.
	if !c.MeasureCurrent[phase] || voltAmps == 0 {
		return 0.0
	}

	powerFactor := watts / voltAmps

	if math.Signbit(voltAmpsReactive) {
		return powerFactor
	}
	return powerFactor * -1
}

func ReadPhase(d *i2c.Device, c *config.SmartPiACConfig, p models.SmartPiPhase, measureFrequency bool, v *models.ADE7878Readout) {
	startTime := time.Now()

	// Measure current.
	v.Current[p] = ReadCurrent(d, c, p)

	// Neutral phase has no other updates.
	if p == models.PhaseN {
		logLine := fmt.Sprintf("ReadValues: %s phase: %s", time.Since(startTime), p)
		logLine += fmt.Sprintf("I: %g", v.Current[p])
		log.Debug(logLine)
		return
	}

	// Measure voltage.
	var measureVoltage bool
	v.Voltage[p], measureVoltage = ReadVoltage(d, c, p)

	// Measure active watts.
	if measureVoltage {
		v.ActiveWatts[p] = ReadActiveWatts(d, c, p)
	} else {
		v.ActiveWatts[p] = v.Current[p] * v.Voltage[p]
	}

	// Measure cosphi.
	v.CosPhi[p] = ReadAngle(d, c, p)

	// Measure apparent power (volt-amps).
	v.ApparentPower[p] = ReadApparentPower(d, c, p)

	// Measure reactive power (volt-ampere reactive).
	v.ReactivePower[p] = ReadReactivePower(d, c, p)

	// Measure active energy.
	v.ActiveEnergy[p] = ReadActiveEnergy(d, c, p)

	// Measure frequency.
	if measureFrequency {
		v.Frequency[p] = ReadFrequency(d, c, p)
	}

	// Calculate power factor.
	v.PowerFactor[p] = CalculatePowerFactor(c, p, v.ActiveWatts[p], v.ApparentPower[p], v.ReactivePower[p])

	logLine := fmt.Sprintf("ReadValues: %s phase: %s", time.Since(startTime), p)
	logLine += fmt.Sprintf("I: %g  V: %g  P: %g ", v.Current[p], v.Voltage[p], v.ActiveWatts[p])
	logLine += fmt.Sprintf("COS: %g  F: %g  VA: %g  ", v.CosPhi[p], v.Frequency[p], v.ApparentPower[p])
	logLine += fmt.Sprintf("VAR: %g  PF: %g  WATTHR: %g  ", v.ReactivePower[p], v.PowerFactor[p], v.ActiveEnergy[p])
	logLine += fmt.Sprintf("calibrationCurveFactorCurrent: %g", calibrationCurveFactorCurrent)
	log.Debug(logLine)
}
