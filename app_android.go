//go:build android

package main

import (
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/unix"
)

func (a *App) startPlatform() {
	a.autoLock.now = bootTime
	a.vault = newKeyVault()
	// WailsBridge sends these as custom events, which a listener receives in
	// order. Wails handles each activity lifecycle event in its own goroutine,
	// so a quick hide and show could arrive reversed.
	application.Get().Event.On("android:visibility", func(event *application.CustomEvent) {
		data, _ := event.Data.(map[string]any)
		if visible, _ := data["visible"].(bool); visible {
			a.appShown()
			a.nativeSSH.checkClients(resumeCheckTimeout)
			a.reconnectForwards(resumeCheckTimeout)
		} else {
			// elapsedRealtime in milliseconds, the same clock as bootTime.
			at, ok := data["at"].(float64)
			if !ok {
				at = float64(bootTime().Milliseconds())
			}
			a.appHidden(time.Duration(at) * time.Millisecond)
		}
	})
}

// bootTime includes time spent asleep and, unlike the wall clock, cannot be
// changed from the device settings.
func bootTime() time.Duration {
	var ts unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &ts); err != nil {
		return 0
	}
	return time.Duration(ts.Nano())
}
