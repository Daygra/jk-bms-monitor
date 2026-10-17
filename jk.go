package main

// JK BMS BLE protocol (JK02_32S — hardware V11 and newer, e.g. JK-BD6A20S8P V11.XA).

import (
	"encoding/binary"
	"math"
	"strings"
)

const (
	cmdCellInfo   = 0x96
	cmdDeviceInfo = 0x97
	frameLen      = 300
	maxCells      = 32
)

var frameHeader = []byte{0x55, 0xAA, 0xEB, 0x90}

func buildCommand(address byte) []byte {
	f := make([]byte, 20)
	copy(f, []byte{0xAA, 0x55, 0x90, 0xEB})
	f[4] = address
	var s byte
	for _, b := range f[:19] {
		s += b
	}
	f[19] = s
	return f
}

type CellData struct {
	Cells       []float64
	Avg, Delta  float64
	MaxIdx      int
	MinIdx      int
	MosTemp     float64
	Voltage     float64
	Current     float64 // + charge, − discharge
	Power       float64
	T1, T2      float64
	BalCurrent  float64
	Balancing   int
	SOC         int
	RemainAh    float64
	FullAh      float64
	Cycles      uint32
	SOH         int
	ChargeOn    bool
	DischargeOn bool
	BalanceOn   bool
	Warn        string
}

type DeviceInfo struct {
	Vendor, HW, SW, Name, Serial string
}

func u16(b []byte, o int) float64 { return float64(binary.LittleEndian.Uint16(b[o:])) }
func i16(b []byte, o int) float64 { return float64(int16(binary.LittleEndian.Uint16(b[o:]))) }
func u32(b []byte, o int) uint32  { return binary.LittleEndian.Uint32(b[o:]) }
func i32(b []byte, o int) float64 { return float64(int32(binary.LittleEndian.Uint32(b[o:]))) }

func asciiField(b []byte, start, n int) string {
	s := b[start : start+n]
	if i := strings.IndexByte(string(s), 0); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(string(s))
}

func parseCellInfo(f []byte) CellData {
	mask := u32(f, 70)
	var cells []float64
	for i := 0; i < maxCells; i++ {
		v := u16(f, 6+i*2) / 1000
		if mask != 0 {
			if (mask>>uint(i))&1 == 1 {
				cells = append(cells, v)
			}
		} else if v > 0.5 {
			cells = append(cells, v)
		}
	}
	d := CellData{
		Cells:       cells,
		Avg:         u16(f, 74) / 1000,
		Delta:       u16(f, 76) / 1000,
		MaxIdx:      int(f[78]) + 1,
		MinIdx:      int(f[79]) + 1,
		MosTemp:     i16(f, 144) / 10,
		Voltage:     float64(u32(f, 150)) / 1000,
		Current:     i32(f, 158) / 1000,
		T1:          i16(f, 162) / 10,
		T2:          i16(f, 164) / 10,
		BalCurrent:  i16(f, 170) / 1000,
		Balancing:   int(f[172]),
		SOC:         int(f[173]),
		RemainAh:    float64(u32(f, 174)) / 1000,
		FullAh:      float64(u32(f, 178)) / 1000,
		Cycles:      u32(f, 182),
		SOH:         int(f[190]),
		ChargeOn:    f[198] != 0,
		DischargeOn: f[199] != 0,
		BalanceOn:   f[200] != 0,
	}
	d.Power = d.Voltage * d.Current
	sum := 0.0
	for _, c := range cells {
		sum += c
	}
	if len(cells) > 0 && math.Abs(sum-d.Voltage) > 1.5 {
		d.Warn = "Данные не сходятся — запустите с --debug"
	}
	if d.SOC > 100 {
		d.Warn = "Странный SOC — запустите с --debug"
	}
	return d
}

func parseDeviceInfo(f []byte) DeviceInfo {
	return DeviceInfo{
		Vendor: asciiField(f, 6, 16),
		HW:     asciiField(f, 22, 8),
		SW:     asciiField(f, 30, 8),
		Name:   asciiField(f, 46, 16),
		Serial: asciiField(f, 86, 11),
	}
}

// Reassembles a frame from BLE notification chunks.
type assembler struct {
	buf     []byte
	onFrame func([]byte)
}

func (a *assembler) feed(data []byte) {
	if len(data) >= 4 && string(data[:4]) == string(frameHeader) {
		a.buf = append([]byte{}, data...)
	} else if len(a.buf) > 0 {
		a.buf = append(a.buf, data...)
	} else {
		return
	}
	if len(a.buf) >= frameLen {
		frame := a.buf[:frameLen]
		a.buf = nil
		var s byte
		for _, b := range frame[:frameLen-1] {
			s += b
		}
		if s == frame[frameLen-1] {
			a.onFrame(frame)
		} else {
			state.mu.Lock()
			state.CRCErrors++
			state.mu.Unlock()
		}
	}
}
