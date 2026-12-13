//go:build ios

package main

import "C"

import (
	"time"

	"golang.org/x/sys/unix"
)

type sceneVisibility struct {
	visible bool
	at      time.Duration
}

// sceneChanges keeps the scene's hides and shows in order. The scene delegate
// must not wait for them: handling one can emit events to the WebView, which
// needs the main thread.
var sceneChanges = make(chan sceneVisibility, 64)

func (a *App) startPlatform() {
	a.autoLock.now = bootTime
	go func() {
		for change := range sceneChanges {
			if change.visible {
				a.appShown()
				a.nativeSSH.checkClients(resumeCheckTimeout)
				a.reconnectForwards(resumeCheckTimeout)
			} else {
				a.appHidden(change.at)
			}
		}
	}()
}

// tmiixSceneVisibility is called by the scene delegate in build/ios/main.m on
// the main thread. at is CLOCK_MONOTONIC in nanoseconds when the scene changed:
// the process may be suspended before a goroutine could read the clock.
//
//export tmiixSceneVisibility
func tmiixSceneVisibility(visible C.int, at C.longlong) {
	select {
	case sceneChanges <- sceneVisibility{visible: visible != 0, at: time.Duration(at)}:
	default:
	}
}

// bootTime includes time spent asleep (Darwin's CLOCK_MONOTONIC does) and,
// unlike the wall clock, cannot be changed from the device settings.
func bootTime() time.Duration {
	var ts unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_MONOTONIC, &ts); err != nil {
		return 0
	}
	return time.Duration(ts.Nano())
}
