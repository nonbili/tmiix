package main

import (
	"log"
	"sync"
	"time"
)

// autoLocker locks the app once it has been in the background for a while.
type autoLocker struct {
	mu sync.Mutex
	// now is a clock that keeps running during device sleep. Platforms without
	// auto-lock leave it nil.
	now      func() time.Duration
	hidden   bool
	hiddenAt time.Duration
	limit    time.Duration
	timer    *time.Timer
	// generation counts locks, so the UI can catch up on one it missed while
	// its WebView was paused.
	generation int
}

// appHidden takes the time the app was hidden, by the autoLocker.now clock: the
// process may have been frozen before this call could run.
func (a *App) appHidden(at time.Duration) {
	settings, _ := effectiveSettings()
	l := &a.autoLock
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	l.limit = time.Duration(settings.AutoLockMinutes) * time.Minute
	l.hidden = l.now != nil && l.limit > 0
	if !l.hidden {
		return
	}
	l.hiddenAt = at
	// The timer pauses while the process is frozen or the device sleeps, so
	// the elapsed time is checked again when the app returns.
	l.timer = time.AfterFunc(l.limit-(l.now()-at), func() { a.CheckAutoLock() })
}

func (a *App) appShown() {
	l := &a.autoLock
	l.mu.Lock()
	defer l.mu.Unlock()
	a.lockIfExpired()
	l.hidden = false
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
}

// CheckAutoLock locks the app if its background time has run out, and returns
// the current lock generation.
func (a *App) CheckAutoLock() int {
	a.autoLock.mu.Lock()
	defer a.autoLock.mu.Unlock()
	a.lockIfExpired()
	return a.autoLock.generation
}

// LockNow forgets unlocked SSH keys and drops every connection, port forwards
// included. It returns the new lock generation.
func (a *App) LockNow() int {
	a.stopAllForwards()
	a.autoLock.mu.Lock()
	defer a.autoLock.mu.Unlock()
	a.lock()
	return a.autoLock.generation
}

// lockIfExpired must be called with autoLock.mu held.
func (a *App) lockIfExpired() {
	l := &a.autoLock
	if l.hidden && l.now()-l.hiddenAt >= l.limit {
		l.hidden = false
		a.lock()
	}
}

// lock must be called with autoLock.mu held. Port forwards keep their own
// connections: they are meant to run while the app is in the background.
func (a *App) lock() {
	tabs := a.detachTabs()
	a.cancelSSHOperations()
	// Before the keys are forgotten, so that no dial can cache one after.
	a.cancelForwardDials()
	a.nativeSSH.lock()
	a.passphrases.cancelAll()
	for id, s := range tabs {
		a.stopTab(id, s)
	}
	a.autoLock.generation++
	log.Printf("locked: closed %d tabs", len(tabs))
	emitEvent("app:locked", a.autoLock.generation)
}
