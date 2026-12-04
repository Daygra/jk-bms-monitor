package main

// Bluetooth: connect to the BMS only on request.
//  - one attempt at startup (if "Connect on startup" is enabled) or when "Connect" is clicked;
//  - after the link drops: retry in 10 s, then every minute for 5 minutes,
//    then every 15 minutes for half an hour, then every 30 minutes until it works;
//  - after the PC wakes from sleep: try right away;
//  - no endless background scanning in between.

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"jkbms/third/bluetooth"
)

var (
	serviceUUID = bluetooth.New16BitUUID(0xFFE0)
	charUUID    = bluetooth.New16BitUUID(0xFFE1)
	debugLog    *os.File
	debugMu     sync.Mutex

	bleCmd = make(chan string, 8) // "connect", "disconnect", "scan", "resume"
)

// retryDelay is the pause before reconnect attempt n (n = 0, 1, 2, ...) after the link dropped.
func retryDelay(n int) time.Duration {
	switch {
	case n == 0:
		return 10 * time.Second
	case n <= 5:
		return time.Minute
	case n <= 7:
		return 15 * time.Minute
	}
	return 30 * time.Minute
}

const lostNotifyAfter = 6 // attempts (10 s + 5 × 1 min) before the "connection lost" notification

func requestBLE(cmd string) {
	select {
	case bleCmd <- cmd:
	default:
	}
}

func onFrame(frame []byte) {
	kind := frame[4]
	if debugLog != nil {
		debugMu.Lock()
		fmt.Fprintf(debugLog, "%s type=%02X %x\n", time.Now().Format("15:04:05"), kind, frame)
		debugMu.Unlock()
	}
	switch kind {
	case 0x02:
		pushData(parseCellInfo(frame))
	case 0x03:
		info := parseDeviceInfo(frame)
		state.mu.Lock()
		state.Device = &info
		state.mu.Unlock()
	}
}

// findBMS: saved address, else a name starting with "JK", else any device with service FFE0.
func findBMS(adapter *bluetooth.Adapter, saved string, timeout time.Duration) (bluetooth.Address, string, bool) {
	var (
		found    bluetooth.Address
		name     string
		ok       bool
		fallback *bluetooth.ScanResult
		mu       sync.Mutex
	)
	timer := time.AfterFunc(timeout, func() { adapter.StopScan() })
	defer timer.Stop()
	err := adapter.Scan(func(a *bluetooth.Adapter, r bluetooth.ScanResult) {
		mu.Lock()
		defer mu.Unlock()
		if ok {
			return
		}
		addr := r.Address.String()
		ln := r.LocalName()
		if (saved != "" && strings.EqualFold(addr, saved)) ||
			(saved == "" && strings.HasPrefix(strings.ToUpper(ln), "JK")) {
			found, name, ok = r.Address, ln, true
			a.StopScan()
			return
		}
		if saved == "" && fallback == nil && r.HasServiceUUID(serviceUUID) {
			c := r
			fallback = &c
		}
	})
	if err != nil {
		setError("err.bt", err.Error())
	}
	mu.Lock()
	defer mu.Unlock()
	if !ok && fallback != nil {
		return fallback.Address, fallback.LocalName(), true
	}
	return found, name, ok
}

// scanList lists nearby devices for the picker in settings.
func scanList(adapter *bluetooth.Adapter) {
	state.mu.Lock()
	state.Scanning = true
	state.ScanResults = nil
	state.mu.Unlock()
	seen := map[string]FoundDevice{}
	var mu sync.Mutex
	timer := time.AfterFunc(8*time.Second, func() { adapter.StopScan() })
	adapter.Scan(func(a *bluetooth.Adapter, r bluetooth.ScanResult) {
		mu.Lock()
		defer mu.Unlock()
		addr := r.Address.String()
		d := seen[addr]
		d.Address, d.RSSI = addr, int(r.RSSI)
		if n := r.LocalName(); n != "" {
			d.Name = n
		}
		seen[addr] = d
	})
	timer.Stop()
	var list []FoundDevice
	for _, d := range seen {
		if d.Name == "" {
			continue // unnamed ones are phones, watches, etc.
		}
		list = append(list, d)
	}
	sort.Slice(list, func(i, j int) bool {
		ji, jj := strings.HasPrefix(strings.ToUpper(list[i].Name), "JK"), strings.HasPrefix(strings.ToUpper(list[j].Name), "JK")
		if ji != jj {
			return ji
		}
		return list[i].RSSI > list[j].RSSI
	})
	state.mu.Lock()
	state.Scanning = false
	state.ScanResults = list
	state.mu.Unlock()
}

func bleLoop(forced string, autoconnect bool) {
	runtime.LockOSThread()
	adapter := bluetooth.DefaultAdapter
	if err := adapter.Enable(); err != nil {
		setPhase(PhaseIdle, "st.nobt")
		setError("%s", err.Error())
		return
	}
	if autoconnect {
		bleCmd <- "connect"
	}
	wantLink := false // true while the user expects us to be connected (cleared by "disconnect")
	for cmd := range bleCmd {
		switch cmd {
		case "scan":
			scanList(adapter)
		case "connect":
			wantLink = connectFlow(adapter, forced)
		case "resume":
			if wantLink {
				wantLink = connectFlow(adapter, forced)
			}
		case "disconnect":
			wantLink = false
		}
	}
}

// attempt finds the BMS and runs a session: "user", "dropped", "failed" or "notfound".
func attempt(adapter *bluetooth.Adapter, forced string, first bool) string {
	saved := forced
	if saved == "" {
		saved = cfg.Address
	}
	addr, name, ok := findBMS(adapter, saved, 15*time.Second)
	if !ok && saved != "" && forced == "" && first {
		addr, name, ok = findBMS(adapter, "", 10*time.Second) // maybe it's a different BMS
	}
	if !ok {
		setError("err.notfound")
		return "notfound"
	}
	if cfg.Address != addr.String() {
		cfg.Address = addr.String()
		saveConfig()
	}
	if name == "" {
		name = addr.String()
	}
	setPhase(PhaseConnecting, "st.connecting", name)
	return runSession(adapter, addr)
}

// connectFlow connects and keeps reconnecting after drops on the schedule above.
// Returns true if the link should be restored after wake-up (the user didn't disconnect).
func connectFlow(adapter *bluetooth.Adapter, forced string) bool {
	setPhase(PhaseScanning, "st.scanning")
	r := attempt(adapter, forced, true)
	if r == "user" {
		setPhase(PhaseIdle, "st.disconnected")
		return false
	}
	if r != "dropped" { // first attempt failed — wait for the button
		setPhase(PhaseIdle, "st.idle")
		return false
	}
	n := 0
	for {
		next := time.Now().Add(retryDelay(n))
		state.mu.Lock()
		state.NextTry = next
		state.mu.Unlock()
		if n == 0 {
			setPhase(PhaseRetrying, "st.retrying")
		} else {
			setPhase(PhaseRetrying, "st.retry", next.Format("15:04"))
		}
		timer := time.NewTimer(time.Until(next))
	wait:
		for {
			select {
			case <-timer.C:
				break wait
			case cmd := <-bleCmd:
				switch cmd {
				case "disconnect":
					timer.Stop()
					setPhase(PhaseIdle, "st.disconnected")
					return false
				case "connect", "resume":
					timer.Stop()
					break wait
				case "scan":
					scanList(adapter)
				}
			}
		}
		state.mu.Lock()
		state.NextTry = time.Time{}
		state.mu.Unlock()
		setPhase(PhaseRetrying, "st.retrying")
		switch attempt(adapter, forced, false) {
		case "user":
			setPhase(PhaseIdle, "st.disconnected")
			return false
		case "dropped":
			n = 0 // was connected again, start the schedule over
			continue
		}
		n++
		if n == lostNotifyAfter {
			pPostMessageW.Call(hwndHidden, wmNotifyLost, 0, 0)
		}
	}
}

// runSession returns "user" (user disconnected), "dropped" (link lost) or "failed" (could not connect).
func runSession(adapter *bluetooth.Adapter, addr bluetooth.Address) string {
	dev, err := adapter.Connect(addr, bluetooth.ConnectionParams{ConnectionTimeout: bluetooth.NewDuration(20 * time.Second)})
	if err != nil {
		setError("err.connect", err.Error())
		return "failed"
	}
	defer dev.Disconnect()

	svcs, err := dev.DiscoverServices([]bluetooth.UUID{serviceUUID})
	if err != nil || len(svcs) == 0 {
		setError("err.nosvc")
		return "failed"
	}
	chars, err := svcs[0].DiscoverCharacteristics([]bluetooth.UUID{charUUID})
	if err != nil || len(chars) == 0 {
		setError("err.nochar")
		return "failed"
	}
	ch := chars[0]
	asm := &assembler{onFrame: onFrame}
	var feedMu sync.Mutex
	if err := ch.EnableNotifications(func(buf []byte) {
		feedMu.Lock()
		asm.feed(append([]byte{}, buf...))
		feedMu.Unlock()
	}); err != nil {
		setError("err.notify", err.Error())
		return "failed"
	}
	write := func(c byte) {
		if _, err := ch.WriteWithoutResponse(buildCommand(c)); err != nil {
			ch.Write(buildCommand(c))
		}
	}
	setPhase(PhaseConnected, "st.connected")
	write(cmdDeviceInfo)
	time.Sleep(600 * time.Millisecond)
	write(cmdCellInfo)
	lastReq := time.Now()
	start := time.Now()

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case cmd := <-bleCmd:
			switch cmd {
			case "disconnect":
				return "user"
			case "resume": // after sleep the link is often stale: ask for data right away
				write(cmdCellInfo)
				lastReq = time.Now()
				start = time.Now().Add(-25 * time.Second) // treat as dropped if nothing comes within ~15 s
			}
			// ignore "connect" while connected; skip "scan" so the link isn't disturbed
		case <-tick.C:
			if c, err := dev.Connected(); err == nil && !c {
				return "dropped"
			}
			state.mu.Lock()
			last := state.Updated
			state.mu.Unlock()
			if last.Before(start) {
				last = start
			}
			if time.Since(last) > 10*time.Second && time.Since(lastReq) > 10*time.Second {
				write(cmdCellInfo)
				lastReq = time.Now()
			}
			if time.Since(last) > 40*time.Second {
				return "dropped" // no data for too long
			}
		}
	}
}

func demoLoop() {
	setPhase(PhaseConnected, "st.demo")
	state.mu.Lock()
	state.Device = &DeviceInfo{Vendor: "JK_BD6A20S8P", HW: "V11.XA", SW: "V11.48", Serial: "40329391166000"}
	state.mu.Unlock()
	soc := 78.0
	t0 := time.Now()
	for {
		phase := time.Since(t0).Seconds() / 40
		cur := 4*math.Sin(phase) - 4.5 + (rand.Float64()-0.5)*0.6
		soc = math.Min(100, math.Max(1, soc+cur/58/36))
		cells := make([]float64, 14)
		sum, hi, lo, hiI, loI := 0.0, 0.0, 9.0, 0, 0
		for i := range cells {
			cells[i] = 3.55 + soc/160 + (rand.Float64()-0.5)*0.006 + float64(i%3)*0.002
			sum += cells[i]
			if cells[i] > hi {
				hi, hiI = cells[i], i
			}
			if cells[i] < lo {
				lo, loI = cells[i], i
			}
		}
		d := CellData{Cells: cells, Avg: sum / 14, Delta: hi - lo, MaxIdx: hiI + 1, MinIdx: loI + 1,
			MosTemp: 27.5 + rand.Float64(), Voltage: sum, Current: cur, Power: sum * cur, T1: 21.1, T2: 21.6,
			SOC: int(soc), RemainAh: 0.58 * soc, FullAh: 58, Cycles: 41, SOH: 100,
			ChargeOn: true, DischargeOn: true, BalanceOn: true}
		pushData(d)
		time.Sleep(time.Second)
	}
}
