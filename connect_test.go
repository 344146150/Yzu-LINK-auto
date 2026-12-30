package main

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestConnectionGuard(t *testing.T) {
	prev := state
	defer func() {
		state = prev
		inspectNetwork = check
		delay = time.Sleep
		openURL = launch
		opened = false
		lastOpen = time.Time{}
	}()
	state.AwaitClick = true
	state.Config.Auto = true
	if shouldOpen(jump, true, time.Now()) {
		t.Fatal("auto login before first click")
	}
	var calls, checks atomic.Int32
	gate := make(chan struct{})
	delay = func(time.Duration) {}
	inspectNetwork = func(string) (string, bool, string) {
		<-gate
		if checks.Add(1) <= 2 {
			return jump, true, ""
		}
		return online, false, ""
	}
	openURL = func(string) error { calls.Add(1); return nil }
	mu.Lock()
	if !begin("connect") || state.AwaitClick || begin("connect") || begin("portal") {
		mu.Unlock()
		t.Fatal("duplicate accepted")
	}
	mu.Unlock()
	close(gate)
	for i := 0; i < 500; i++ {
		time.Sleep(time.Millisecond)
		mu.Lock()
		if !state.Busy {
			break
		}
		mu.Unlock()
		if i == 499 {
			t.Fatal("timeout")
		}
	}
	defer mu.Unlock()
	if state.Status != online || calls.Load() != 1 || begin("connect") || begin("portal") || begin("redirect") {
		t.Fatal("online guard")
	}
	lastOpen = time.Time{}
	if !shouldOpen(jump, true, time.Now()) {
		t.Fatal("reconnect blocked after click")
	}
}
