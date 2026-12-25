package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestEvents(t *testing.T) {
	j := journal{path: filepath.Join(t.TempDir(), "events.jsonl")}
	a := time.Now()
	for n, s := range []string{online, online, jump, jump, online} {
		j.observe(a.Add(time.Duration(n)*interval), s)
	}
	if j.Failed || len(j.list) != 3 || j.list[2].Seconds != 600 {
		t.Fatal(j.list)
	}
	j.observe(a.Add(5*interval), jump)
	j.observe(a.Add(10*interval), online)
	if j.list[4].Seconds != 0 {
		t.Fatal("sleep counted")
	}
}
func TestAddress(t *testing.T) {
	var j journal
	for _, ip := range []string{"10.1.1.1", "", "10.1.1.1", "10.1.1.2"} {
		j.address(time.Now(), link{IP: ip})
	}
	if len(j.list) != 1 || j.list[0].Kind != "IP 变化" {
		t.Fatal(j.list)
	}
}

func TestOutageCalendar(t *testing.T) {
	var j journal
	start := time.Date(2026, 12, 23, 23, 59, 30, 0, time.Local)
	j.observe(start, "网络异常")
	j.observe(start.Add(10*time.Second), jump)
	j.observe(start.Add(time.Minute), online)
	for n := 0; n < 520; n++ {
		j.push(event{At: start, Kind: "IP 变化"})
	}
	a, b := j.days["2026-12-23"], j.days["2026-12-24"]
	if a.Starts != 1 || a.Seconds != 30 || b.Starts != 0 || b.Seconds != 30 {
		t.Fatal(a, b)
	}
}
