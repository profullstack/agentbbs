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

func TestOwnMailDomain(t *testing.T) {
	a := &app{host: "bbs.example.com", mailDomain: "bbs.example.com"}
	for e, want := range map[string]bool{
		"x@bbs.example.com":     true,
		"x@BBS.Example.com":     true,
		"x@bbs.example.com.":    true,
		"x@sub.bbs.example.com": true,
		"x@mail.example.com":    true,
		"x@example.com":         false,
		"x@notbbs.example.com":  false,
		"x@gmail.com":           false,
	} {
		if got := a.ownMailDomain(e); got != want {
			t.Errorf("ownMailDomain(%q) = %v, want %v", e, got, want)
		}
	}
}
