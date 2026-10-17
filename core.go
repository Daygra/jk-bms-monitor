package main

// Shared app state and runtime forecast.
// Everything comes from the BMS: remaining Ah and present current. Time = remaining / current (same as the JK app).

import (
	"fmt"
	"math"
	"sync"
	"time"
)

type Phase string

const (
	PhaseIdle       Phase = "idle"       // not connected, waiting for the button
	PhaseScanning   Phase = "scanning"   // scanning for the BMS
	PhaseConnecting Phase = "connecting" // connecting
	PhaseConnected  Phase = "connected"
	PhaseRetrying   Phase = "retrying" // link lost, retrying
)

type FoundDevice struct {
	Address string `json:"address"`
	Name    string `json:"name"`
	RSSI    int    `json:"rssi"`
}

type State struct {
	mu        sync.Mutex
	Phase     Phase
	Status    string
	LastError string
	Updated   time.Time
	Data      *CellData
	Device    *DeviceInfo
	CRCErrors int

	Scanning    bool
	ScanResults []FoundDevice
}

var state = &State{Phase: PhaseIdle, Status: "Не подключено"}

func setPhase(p Phase, status string) {
	state.mu.Lock()
	state.Phase = p
	state.Status = status
	if p == PhaseConnected {
		state.LastError = ""
	}
	state.mu.Unlock()
}

func setError(err string) {
	state.mu.Lock()
	state.LastError = err
	state.mu.Unlock()
}

// pushData is called for every fresh frame from the BMS.
func pushData(d CellData) {
	now := time.Now()
	state.mu.Lock()
	state.Data = &d
	state.Updated = now
	state.mu.Unlock()
	history.add(now, d)
}

// State snapshot for the UI (no mutex inside).
type Snapshot struct {
	Phase     Phase
	Status    string
	LastError string
	Updated   time.Time
	Data      *CellData
	Device    *DeviceInfo
	CRCErrors int
	Fresh     bool
}

func snapshot() Snapshot {
	state.mu.Lock()
	defer state.mu.Unlock()
	s := Snapshot{Phase: state.Phase, Status: state.Status, LastError: state.LastError,
		Updated: state.Updated, Device: state.Device, CRCErrors: state.CRCErrors}
	if state.Data != nil {
		c := *state.Data
		s.Data = &c
		s.Fresh = time.Since(state.Updated) < 20*time.Second
	}
	return s
}

// ------------------------------------------------------------ forecast

type Forecast struct {
	Mode  string  `json:"mode"`  // charge / discharge / idle
	Hours float64 `json:"hours"` // hours left (0 = no forecast)
	Text  string  `json:"text"`  // "осталось 5 ч 12 мин" / "до полного 2 ч 03 мин" (UI text)
	Short string  `json:"short"` // "5:12"
}

const idleCurrent = 0.3 // A — below this counts as idle

func forecast(s Snapshot) Forecast {
	if s.Data == nil {
		return Forecast{Mode: "idle", Text: "нет данных"}
	}
	d := s.Data
	i := d.Current
	switch {
	case i < -idleCurrent:
		h := d.RemainAh / -i
		return Forecast{Mode: "discharge", Hours: h, Text: "осталось " + fmtHours(h), Short: fmtShort(h)}
	case i > idleCurrent:
		need := math.Max(0, d.FullAh-d.RemainAh)
		h := need / i
		return Forecast{Mode: "charge", Hours: h, Text: "до полного " + fmtHours(h), Short: fmtShort(h)}
	}
	return Forecast{Mode: "idle", Text: "ожидание"}
}

func fmtHours(h float64) string {
	if h <= 0 || math.IsInf(h, 0) || math.IsNaN(h) {
		return "—"
	}
	if h > 99 {
		return "больше 99 ч"
	}
	m := int(math.Round(h * 60))
	if m >= 60 {
		return fmt.Sprintf("%d ч %02d мин", m/60, m%60)
	}
	return fmt.Sprintf("%d мин", m)
}

func fmtShort(h float64) string {
	if h <= 0 || math.IsInf(h, 0) || math.IsNaN(h) {
		return ""
	}
	if h > 99 {
		return ">99ч"
	}
	m := int(math.Round(h * 60))
	return fmt.Sprintf("%d:%02d", m/60, m%60)
}

func fmtPowerW(p, current float64) string {
	if math.Abs(current) <= idleCurrent {
		return "0 Вт"
	}
	if p > 0 {
		return fmt.Sprintf("+%.0f Вт", p)
	}
	return fmt.Sprintf("−%.0f Вт", -p)
}
