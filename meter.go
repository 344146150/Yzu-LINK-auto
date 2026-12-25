package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sync"
	"time"
)

func speedText(v uint64) string {
	if v >= 1048576 {
		return fmt.Sprintf("%.1f MB/s", float64(v)/1048576)
	}
	if v >= 1024 {
		return fmt.Sprintf("%.1f KB/s", float64(v)/1024)
	}
	return fmt.Sprintf("%d B/s", v)
}

type daily struct {
	Measured       bool
	Down, Up       uint64
	Checks, Online int
}
type reading struct {
	Name     string
	Down, Up uint64
	OK       bool
}
type overlayPrefs struct {
	Enabled, Placed bool
	Alpha           byte
	X, Y            int32
}
type meter struct {
	Overlay overlayPrefs
	sync.Mutex
	History         []bucket
	recent          []int
	lastPing        time.Time
	Days            map[string]daily
	path            string
	failed, damaged bool
	prev, route     link
	liveUntil       time.Time
	at              time.Time
	down, up        uint64
	speed           reading
}

var usage meter

func (m *meter) load(path string) {
	m.path = path
	b, err := os.ReadFile(path)
	m.damaged = err != nil && !os.IsNotExist(err) || err == nil && json.Unmarshal(b, m) != nil
	m.failed = m.damaged
}

func (m *meter) save() {
	m.Lock()
	defer m.Unlock()
	if m.path == "" || m.damaged {
		return
	}
	cutoff := time.Now().AddDate(-1, -1, 0).Format(time.DateOnly)
	for k := range m.Days {
		if k < cutoff {
			delete(m.Days, k)
		}
	}
	b, err := json.Marshal(m)
	tmp := m.path + ".tmp"
	if err == nil {
		err = os.WriteFile(tmp, b, 0600)
	}
	if err == nil {
		err = os.Rename(tmp, m.path)
	}
	m.failed = err != nil
}

func (m *meter) check(t time.Time, online bool) {
	m.Lock()
	defer m.Unlock()
	if m.Days == nil {
		m.Days = make(map[string]daily)
	}
	k := t.Format(time.DateOnly)
	d := m.Days[k]
	d.Checks++
	if online {
		d.Online++
	} else {
		m.recent = nil
	}
	m.Days[k] = d
}

func (m *meter) add(t time.Time, down, up uint64) {
	if m.Days == nil {
		m.Days = make(map[string]daily)
	}
	k := t.Format(time.DateOnly)
	d := m.Days[k]
	d.Measured = true
	d.Down += down
	d.Up += up
	m.Days[k] = d
}

func (m *meter) sample(t time.Time, p link, down, up uint64, ok bool) {
	m.Lock()
	defer m.Unlock()
	dt := t.UnixMilli() - m.at.UnixMilli()
	m.speed = reading{Name: p.Name}
	if !ok || p != m.prev || dt > 5000 {
		m.recent = nil
	}
	if ok && p.Index > 0 && p == m.prev && dt > 0 && dt <= 5000 && down >= m.down && up >= m.up {
		d, u := down-m.down, up-m.up
		m.speed = reading{p.Name, d * 1000 / uint64(dt), u * 1000 / uint64(dt), true}
		if t.YearDay() != m.at.YearDay() {
			midnight := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
			before := uint64(midnight.UnixMilli() - m.at.UnixMilli())
			x, y := d*before/uint64(dt), u*before/uint64(dt)
			m.add(m.at, x, y)
			d -= x
			u -= y
		}
		m.add(t, d, u)
	}
	if !ok {
		p = link{}
	}
	m.prev, m.at, m.down, m.up = p, t, down, up
}

func (m *meter) collect() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for n := 0; ; n++ {
		m.Lock()
		p, live := m.route, m.Overlay.Enabled || time.Now().Before(m.liveUntil)
		m.Unlock()
		if live || n%3 == 0 {
			d, u, ok := octets(p.Index)
			m.sample(time.Now(), p, d, u, ok)
		}
		if n%30 == 29 {
			m.save()
		}
		<-tick.C
	}
}

// Negative RTT means no echo was returned. Missing samples are never interpolated.
type bucket struct {
	At              int64
	Sent, Lost, Sum int
}
type quality struct {
	Score, Sent, Lost, Pairs, Last int
	Average, Jitter                float64
}

func (m *meter) quality() quality {
	q := quality{Last: -1, Score: -1}
	for _, v := range m.recent {
		q.Sent++
		if v < 0 {
			q.Lost++
		} else {
			q.Average += float64(v)
			if q.Last >= 0 {
				q.Jitter += math.Abs(float64(v - q.Last))
				q.Pairs++
			}
		}
		q.Last = v
	}
	if q.Sent > q.Lost {
		q.Average /= float64(q.Sent - q.Lost)
	}
	if q.Pairs > 0 {
		q.Jitter /= float64(q.Pairs)
	}
	if q.Sent >= 5 && q.Sent > q.Lost {
		loss := float64(q.Lost) / float64(q.Sent)
		penalty := math.Min(40, math.Max(0, q.Average-30)/4) + math.Min(20, q.Jitter/2) + math.Min(60, loss*200)
		q.Score = max(0, 100-int(math.Round(penalty)))
	}
	return q
}
func (m *meter) ping(t time.Time, ms int) {
	m.Lock()
	defer m.Unlock()
	if t.Sub(m.lastPing) > 45*time.Second {
		m.recent = nil
	}
	m.lastPing = t
	m.recent = append(m.recent, ms)
	if len(m.recent) > 20 {
		m.recent = m.recent[1:]
	}
	at := t.Truncate(15 * time.Minute).UnixMilli()
	if len(m.History) == 0 || m.History[len(m.History)-1].At != at {
		m.History = append(m.History, bucket{At: at})
		if len(m.History) > 96 {
			m.History = m.History[len(m.History)-96:]
		}
	}
	b := &m.History[len(m.History)-1]
	b.Sent++
	if ms < 0 {
		b.Lost++
	} else {
		b.Sum += ms
	}
}

var firstPing = make(chan struct{}, 1)

func (m *meter) probe() {
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
		case <-firstPing:
			tick.Reset(15 * time.Second)
		}
		mu.Lock()
		ready := !state.Paused && state.Status == online
		generation := routeChanged
		mu.Unlock()
		if ready {
			ms := echo()
			mu.Lock()
			ready = generation == routeChanged && !state.Paused && state.Status == online
			if ready && ms >= -1 {
				m.ping(time.Now(), ms)
			}
			mu.Unlock()
		}
	}
}
func (m *meter) summary() []byte {
	mu.Lock()
	status, fault, paused := state.Status, state.Fault, state.Paused
	mu.Unlock()
	m.Lock()
	defer m.Unlock()
	book.mu.Lock()
	defer book.mu.Unlock()
	today := time.Now().Format(time.DateOnly)
	q := m.quality()
	hint := advice(status, fault, q, book.days[today].Starts)
	if paused {
		hint = "已暂停监测，网络状态可能已变化。"
	}
	data, _ := json.Marshal(map[string]any{"Advice": hint, "Today": today, "Days": m.Days, "History": m.History, "Failure": m.failed || book.Failed, "Calendar": book.days, "Quality": q})
	return data
}
