package main

import (
	"testing"
	"time"
)

func TestWindowLimiter(t *testing.T) {
	l := newWindowLimiter(time.Hour, 2)
	now := time.Now()
	if !l.allow("ip", now) || !l.allow("ip", now) {
		t.Fatal("first two attempts must pass")
	}
	if l.allow("ip", now) {
		t.Fatal("third attempt inside the window must be refused")
	}
	if !l.allow("other", now) {
		t.Fatal("limits are per key")
	}
	if !l.allow("ip", now.Add(61*time.Minute)) {
		t.Fatal("attempts outside the window must expire")
	}
}
