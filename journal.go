package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type outage struct {
	Starts  int
	Seconds int64
}
type event struct {
	Start        bool `json:"Start,omitempty"`
	At           time.Time
	Kind, Detail string
	Seconds      int64
}
type journal struct {
	previous    link
	days        map[string]outage
	down        bool
	mu          sync.Mutex
	path        string
	list        []event
	last        string
	since, seen time.Time
	Failed      bool
}

var book journal

func (j *journal) load() {
	if configFile == "" {
		j.Failed = true
		return
	}
	j.path = filepath.Join(filepath.Dir(configFile), "events.jsonl")
	if e := os.MkdirAll(filepath.Dir(j.path), 0700); e != nil {
		j.Failed = true
		return
	}
	f, e := os.Open(j.path)
	if e != nil {
		j.Failed = !os.IsNotExist(e)
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var v event
		if json.Unmarshal(sc.Bytes(), &v) == nil {
			j.push(v)
		}
	}
	j.Failed = sc.Err() != nil
}
func (j *journal) push(v event) {
	j.list = append(j.list, v)
	if len(j.list) > 500 {
		j.list = j.list[1:]
	}
	if j.days == nil {
		j.days = make(map[string]outage)
	}
	key := v.At.Local().Format(time.DateOnly)
	d := j.days[key]
	switch v.Kind {
	case "待认证", "异常":
		if !j.down || v.Start {
			d.Starts++
		}
		j.down = true
	case "恢复", "在线", "部分可达":
		j.down = false
		if v.Kind == "恢复" && v.Seconds > 0 && v.Seconds < 366*86400 {
			end := v.At.Local()
			for a := end.Add(-time.Duration(v.Seconds) * time.Second); a.Before(end); {
				next := time.Date(a.Year(), a.Month(), a.Day()+1, 0, 0, 0, 0, a.Location())
				if next.After(end) {
					next = end
				}
				k := a.Format(time.DateOnly)
				item := j.days[k]
				item.Seconds += next.Unix() - a.Unix()
				j.days[k] = item
				a = next
			}
			d = j.days[key]
		}
	default:
		return
	}
	j.days[key] = d
}
func (j *journal) add(v event) {
	j.push(v)
	if j.path == "" {
		return
	}
	f, e := os.OpenFile(j.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if e != nil {
		j.Failed = true
		return
	}
	defer f.Close()
	if json.NewEncoder(f).Encode(v) != nil {
		j.Failed = true
	}
}
func (j *journal) observe(t time.Time, s string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if t.Sub(j.seen) > interval+90*time.Second {
		j.last = ""
		j.since = time.Time{}
	}
	j.seen = t
	kind := "异常"
	if s == online {
		kind = "在线"
	} else if strings.HasPrefix(s, "部分可达") {
		kind = "部分可达"
	} else if s == jump {
		kind = "待认证"
	}
	if kind == j.last {
		return
	}
	v := event{At: t, Kind: kind, Detail: s}
	if kind == "在线" || kind == "部分可达" {
		if !j.since.IsZero() {
			v.Kind = "恢复"
			v.Seconds = int64(t.Sub(j.since).Seconds())
			j.since = time.Time{}
		}
	} else if j.since.IsZero() {
		j.since = t
		v.Start = true
	}
	j.last = kind
	j.add(v)
}
func (j *journal) snapshot() any {
	j.mu.Lock()
	defer j.mu.Unlock()
	return map[string]any{"events": append([]event{}, j.list...), "failed": j.Failed}
}
func (j *journal) address(t time.Time, l link) {
	if l.IP == "" {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.previous.IP != "" && j.previous.IP != l.IP {
		j.add(event{At: t, Kind: "IP 变化", Detail: j.previous.IP + " → " + l.IP + " · " + l.Name})
	}
	j.previous = l
}
