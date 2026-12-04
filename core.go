package main

// Shared app state and runtime forecast.
// Everything comes from the BMS: remaining Ah and present current. Time = remaining / current (same as the JK app).

import (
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

	statusArgs, errArgs []interface{}
	NextTry             time.Time // when the next reconnect attempt is due
}

var state = &State{Phase: PhaseIdle, Status: "st.idle"}

// setPhase stores the status as a string key (+ args); it's translated when read.
func setPhase(p Phase, key string, args ...interface{}) {
	state.mu.Lock()
	state.Phase = p
	state.Status = key
	state.statusArgs = args
	if p == PhaseConnected {
		state.LastError, state.errArgs = "", nil
	}
	state.mu.Unlock()
}

func setError(key string, args ...interface{}) {
	state.mu.Lock()
	state.LastError = key
	state.errArgs = args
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
	s := Snapshot{Phase: state.Phase, Status: tr(state.Status, state.statusArgs...),
		Updated: state.Updated, Device: state.Device, CRCErrors: state.CRCErrors}
	if state.LastError != "" {
		s.LastError = tr(state.LastError, state.errArgs...)
	}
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
	Hours float64 `json:"hours"` // hours left at the present current (0 = no forecast)
	Text  string  `json:"text"`  // "Осталось 5 ч 12 мин" / "Full in 2 h 03 min"

	// average-based forecast: remaining Ah / average discharge current over the chosen window
	AvgHours float64 `json:"avg_hours"`
	AvgText  string  `json:"avg_text"`
	AvgW     float64 `json:"avg_w"`   // average load, W
	AvgMin   int     `json:"avg_min"` // window, minutes
}

const idleCurrent = 0.3 // A — below this counts as idle

// avgLoad returns the average discharge current and power over the last `minutes`
// from the 10-second history (discharge rows only). ok=false if there are less than 3 minutes of data.
func avgLoad(minutes int) (amps, watts float64, ok bool) {
	rows := history.rowsSince(time.Now().Add(-time.Duration(minutes) * time.Minute))
	var si, sp float64
	n := 0
	for _, r := range rows {
		if r.I < -idleCurrent {
			si += -r.I
			sp += -r.P
			n++
		}
	}
	if n < 18 {
		return 0, 0, false
	}
	return si / float64(n), sp / float64(n), true
}

func forecast(s Snapshot) Forecast {
	if s.Data == nil {
		return Forecast{Mode: "idle", Text: tr("fc.nodata")}
	}
	d := s.Data
	i := d.Current
	f := Forecast{Mode: "idle", Text: tr("fc.idle"), AvgMin: cfg.AvgMinutes}
	switch {
	case i < -idleCurrent:
		f.Mode = "discharge"
		f.Hours = d.RemainAh / -i
		f.Text = tr("fc.left", fmtHours(f.Hours))
	case i > idleCurrent:
		f.Mode = "charge"
		f.Hours = math.Max(0, d.FullAh-d.RemainAh) / i
		f.Text = tr("fc.full", fmtHours(f.Hours))
	}
	if a, w, ok := avgLoad(cfg.AvgMinutes); ok {
		f.AvgW = math.Round(w)
		f.AvgHours = d.RemainAh / a
		f.AvgText = tr("fc.avg", fmtHours(f.AvgHours))
	}
	return f
}
