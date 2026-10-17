package main

// Chart history: %APPDATA%\JKBMSTray\history\YYYY-MM-DD.csv
// One row every 10 seconds (averaged), ";" separator, comma as the decimal mark —
// so the file opens correctly in Excel with RU/UA locale.

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	histStep   = 10 * time.Second
	histHeader = "time;soc;voltage;current;power;remain_ah;t1;t2;mos;cell_min;cell_max"
	dayLayout  = "2006-01-02"
	timeLayout = "2006-01-02 15:04:05"
)

type Row struct {
	T                     time.Time
	SOC, V, I, P, Remain  float64
	T1, T2, Mos, CMin, CM float64
}

type History struct {
	mu      sync.Mutex
	today   string
	rows    []Row            // today's rows
	cache   map[string][]Row // past days (immutable)
	bucketT time.Time
	acc     []CellData
	size    float64
	sizeAt  time.Time
}

var history = &History{cache: map[string][]Row{}}

func historyDir() string { return filepath.Join(filepath.Dir(configPath()), "history") }

func (h *History) init() {
	os.MkdirAll(historyDir(), 0o755)
	h.mu.Lock()
	h.today = time.Now().Format(dayLayout)
	h.rows = readDay(h.today)
	h.mu.Unlock()
	h.prune()
}

func (h *History) add(now time.Time, d CellData) {
	h.mu.Lock()
	defer h.mu.Unlock()
	b := now.Truncate(histStep)
	if !h.bucketT.IsZero() && !b.Equal(h.bucketT) && len(h.acc) > 0 {
		h.flushLocked()
	}
	h.bucketT = b
	h.acc = append(h.acc, d)
}

func (h *History) flushLocked() {
	n := float64(len(h.acc))
	var r Row
	r.T = h.bucketT
	last := h.acc[len(h.acc)-1]
	r.SOC, r.Remain = float64(last.SOC), last.RemainAh
	r.CMin, r.CM = 99, 0
	for _, d := range h.acc {
		r.V += d.Voltage / n
		r.I += d.Current / n
		r.P += d.Power / n
		r.T1 += d.T1 / n
		r.T2 += d.T2 / n
		r.Mos += d.MosTemp / n
		for _, c := range d.Cells {
			r.CMin = math.Min(r.CMin, c)
			r.CM = math.Max(r.CM, c)
		}
	}
	if r.CMin == 99 {
		r.CMin = 0
	}
	h.acc = h.acc[:0]

	day := r.T.Format(dayLayout)
	if day != h.today { // new day
		h.cache[h.today] = h.rows
		h.today, h.rows = day, nil
		go h.prune()
	}
	h.rows = append(h.rows, r)
	appendRow(day, r)
}

func f2s(v float64, prec int) string {
	return strings.Replace(strconv.FormatFloat(v, 'f', prec, 64), ".", ",", 1)
}

func appendRow(day string, r Row) {
	p := filepath.Join(historyDir(), day+".csv")
	_, err := os.Stat(p)
	f, err2 := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err2 != nil {
		return
	}
	defer f.Close()
	if os.IsNotExist(err) {
		f.WriteString(histHeader + "\r\n")
	}
	fmt.Fprintf(f, "%s;%.0f;%s;%s;%s;%s;%s;%s;%s;%s;%s\r\n", r.T.Format(timeLayout), r.SOC,
		f2s(r.V, 2), f2s(r.I, 2), f2s(r.P, 0), f2s(r.Remain, 1),
		f2s(r.T1, 1), f2s(r.T2, 1), f2s(r.Mos, 1), f2s(r.CMin, 3), f2s(r.CM, 3))
}

func readDay(day string) []Row {
	f, err := os.Open(filepath.Join(historyDir(), day+".csv"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Row
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		parts := strings.Split(strings.TrimSpace(sc.Text()), ";")
		if len(parts) < 11 {
			continue
		}
		t, err := time.ParseInLocation(timeLayout, parts[0], time.Local)
		if err != nil {
			continue
		}
		v := make([]float64, 10)
		for i := range v {
			v[i], _ = strconv.ParseFloat(strings.Replace(parts[i+1], ",", ".", 1), 64)
		}
		out = append(out, Row{t, v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7], v[8], v[9]})
	}
	return out
}

// rowsSince returns rows starting at from (past days are read from disk once).
func (h *History) rowsSince(from time.Time) []Row {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []Row
	for d := from; ; d = d.AddDate(0, 0, 1) {
		day := d.Format(dayLayout)
		var rows []Row
		if day == h.today {
			rows = h.rows
		} else if day < h.today {
			if c, ok := h.cache[day]; ok {
				rows = c
			} else {
				rows = readDay(day)
				h.cache[day] = rows
			}
		} else {
			break
		}
		for _, r := range rows {
			if !r.T.Before(from) {
				out = append(out, r)
			}
		}
		if day == h.today {
			break
		}
	}
	return out
}

func (h *History) prune() {
	keep := cfg.KeepDays
	if keep <= 0 {
		return
	}
	limit := time.Now().AddDate(0, 0, -keep).Format(dayLayout)
	files, _ := filepath.Glob(filepath.Join(historyDir(), "*.csv"))
	for _, f := range files {
		day := strings.TrimSuffix(filepath.Base(f), ".csv")
		if len(day) == 10 && day < limit {
			os.Remove(f)
			h.mu.Lock()
			delete(h.cache, day)
			h.mu.Unlock()
		}
	}
}

// ------------------------------------------------------------ chart data and statistics

type Series struct {
	T    []int64   `json:"t"` // unix ms
	SOC  []float64 `json:"soc"`
	V    []float64 `json:"v"`
	I    []float64 `json:"i"`
	P    []float64 `json:"p"`
	T1   []float64 `json:"t1"`
	T2   []float64 `json:"t2"`
	Mos  []float64 `json:"mos"`
	CMin []float64 `json:"cmin"`
	CMax []float64 `json:"cmax"`
	Gap  []bool    `json:"gap"` // gap before this point (no connection)
}

func r1(v float64) float64 { return math.Round(v*10) / 10 }
func r3(v float64) float64 { return math.Round(v*1000) / 1000 }

func (h *History) series(period time.Duration, maxPts int) Series {
	from := time.Now().Add(-period)
	rows := h.rowsSince(from)
	var s Series
	if len(rows) == 0 {
		return s
	}
	bucket := period / time.Duration(maxPts)
	if bucket < histStep {
		bucket = histStep
	}
	gapLimit := 3 * bucket
	if gapLimit < time.Minute {
		gapLimit = time.Minute
	}
	var acc []Row
	var prevT time.Time
	flush := func() {
		if len(acc) == 0 {
			return
		}
		n := float64(len(acc))
		var a Row
		a.CMin = 99
		for _, r := range acc {
			a.V += r.V / n
			a.I += r.I / n
			a.P += r.P / n
			a.T1 += r.T1 / n
			a.T2 += r.T2 / n
			a.Mos += r.Mos / n
			if r.CMin > 0 {
				a.CMin = math.Min(a.CMin, r.CMin)
			}
			a.CM = math.Max(a.CM, r.CM)
		}
		if a.CMin == 99 {
			a.CMin = 0
		}
		last := acc[len(acc)-1]
		t := acc[0].T
		s.Gap = append(s.Gap, !prevT.IsZero() && t.Sub(prevT) > gapLimit)
		prevT = last.T
		s.T = append(s.T, t.UnixMilli())
		s.SOC = append(s.SOC, last.SOC)
		s.V = append(s.V, math.Round(a.V*100)/100)
		s.I = append(s.I, math.Round(a.I*100)/100)
		s.P = append(s.P, math.Round(a.P))
		s.T1 = append(s.T1, r1(a.T1))
		s.T2 = append(s.T2, r1(a.T2))
		s.Mos = append(s.Mos, r1(a.Mos))
		s.CMin = append(s.CMin, r3(a.CMin))
		s.CMax = append(s.CMax, r3(a.CM))
		acc = acc[:0]
	}
	cur := rows[0].T.Truncate(bucket)
	for _, r := range rows {
		b := r.T.Truncate(bucket)
		if !b.Equal(cur) {
			flush()
			cur = b
		}
		acc = append(acc, r)
	}
	flush()
	return s
}

type Stats struct {
	OutKWh  float64 `json:"out_kwh"`   // energy delivered by the battery
	InKWh   float64 `json:"in_kwh"`    // energy charged
	AvgOutW float64 `json:"avg_out_w"` // average discharge power
	PeakW   float64 `json:"peak_w"`    // peak discharge power
	Hours   float64 `json:"hours"`     // hours of data
}

func (h *History) stats(from time.Time) Stats {
	rows := h.rowsSince(from)
	var st Stats
	var outSec float64
	for i := 1; i < len(rows); i++ {
		dt := rows[i].T.Sub(rows[i-1].T).Seconds()
		if dt <= 0 || dt > 60 {
			continue
		}
		p := rows[i].P
		st.Hours += dt / 3600
		if p < 0 {
			st.OutKWh += -p * dt / 3600 / 1000
			outSec += dt
			st.PeakW = math.Max(st.PeakW, -p)
		} else {
			st.InKWh += p * dt / 3600 / 1000
		}
	}
	if outSec > 0 {
		st.AvgOutW = st.OutKWh * 1000 * 3600 / outSec
	}
	st.OutKWh = math.Round(st.OutKWh*100) / 100
	st.InKWh = math.Round(st.InKWh*100) / 100
	st.AvgOutW = math.Round(st.AvgOutW)
	st.PeakW = math.Round(st.PeakW)
	st.Hours = math.Round(st.Hours*10) / 10
	return st
}

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func (h *History) clear() {
	h.mu.Lock()
	defer h.mu.Unlock()
	files, _ := filepath.Glob(filepath.Join(historyDir(), "*.csv"))
	for _, f := range files {
		os.Remove(f)
	}
	h.rows, h.acc = nil, nil
	h.cache = map[string][]Row{}
	h.sizeAt = time.Time{}
}

// sizeMB is the disk size of the history (recomputed at most every 30 s).
func (h *History) sizeMB() float64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if time.Since(h.sizeAt) < 30*time.Second {
		return h.size
	}
	var total int64
	files, _ := filepath.Glob(filepath.Join(historyDir(), "*.csv"))
	for _, f := range files {
		if st, err := os.Stat(f); err == nil {
			total += st.Size()
		}
	}
	h.size = math.Round(float64(total)/1024/1024*10) / 10
	h.sizeAt = time.Now()
	return h.size
}
