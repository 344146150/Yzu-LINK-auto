package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTrafficDayBoundaryAndCounterReset(t *testing.T) {
	var m meter
	p := link{Index: 6, Name: "nic", IP: "10.0.0.1"}
	a := time.Date(2026, 12, 31, 23, 59, 59, 0, time.Local)
	m.sample(a, p, 1<<35, 10, true)
	m.sample(a.Add(2*time.Second), p, 1<<35+5000, 100, true)
	if d := m.Days["2026-12-31"]; d.Down != 2500 || d.Up != 45 || m.speed.Down != 2500 {
		t.Fatal("midnight attribution", d, m.speed)
	}
	for i, x := range []uint64{1, 99, 299, 8888} {
		if i == 1 {
			p.Index++
		}
		m.sample(a.Add(time.Duration(i+3)*time.Second), p, x, x, i != 3)
	}
	m.sample(a.Add(time.Hour), p, 1<<33, 1<<33, true)
	if d := m.Days["2027-01-01"]; d.Down != 2700 || d.Up != 245 || m.speed.OK {
		t.Fatal("counter reset, adapter change or sleep inflated totals", d)
	}
}
func TestDailyStore(t *testing.T) {
	var m, n meter
	path := filepath.Join(t.TempDir(), "usage.json")
	now := time.Now()
	m.load(path)
	m.check(now, true)
	m.check(now, false)
	m.save()
	n.load(path)
	d := n.Days[now.Format(time.DateOnly)]
	if d.Online != 1 || d.Checks != 2 {
		t.Fatal(d)
	}
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	var bad meter
	bad.load(path)
	bad.save()
	if buf, _ := os.ReadFile(path); string(buf) != "broken" || !bad.failed {
		t.Fatal("overwrote damaged history")
	}
}

func TestQualitySamples(t *testing.T) {
	var m meter
	a := time.Now()
	for i, v := range []int{12, 18, -1, 14, 10} {
		m.ping(a.Add(time.Duration(i)*time.Second), v)
	}
	q := m.quality()
	if q.Sent != 5 || q.Lost != 1 || q.Average != 13.5 || q.Jitter != 5 || q.Pairs != 2 || q.Last != 10 {
		t.Fatal(q)
	}
	if len(m.History) == 0 || len(m.History) > 2 {
		t.Fatal("missing history")
	}
	m.check(a.Add(6*time.Second), false)
	if m.quality().Sent != 0 || len(m.History) == 0 {
		t.Fatal("offline must clear live readings only")
	}
	m.ping(a.Add(7*time.Second), 19)
	m.ping(a.Add(2*time.Minute), -1)
	if q = m.quality(); q.Sent != 1 || q.Last != -1 || q.Lost != 1 {
		t.Fatal(q)
	}
}
