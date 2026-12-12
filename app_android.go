//go:build android

package main

import (
	"errors"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/unix"
)

var errAndroidLocal = errors.New("local terminals are unavailable on Android")

// resumeCheckTimeout leaves time for a phone to wake its network, but finds a
// lost connection well before the regular keepalive does.
const resumeCheckTimeout = 4 * time.Second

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

func (a *App) IsTmuxAvailable() bool { return false }

func (a *App) ListSessions() ([]string, error) { return []string{}, nil }

func (a *App) OpenShell(string) error { return errAndroidLocal }

func (a *App) AttachSession(string, string) error { return errAndroidLocal }

func (a *App) KillSession(string) error { return errAndroidLocal }

func detectLocalTabSession(string) (string, error) { return "", nil }

func resolveLocalDropCwd(string, int) (string, error) { return "", errAndroidLocal }

func readClipboardImage() ([]byte, string, error) { return nil, "", nil }

func openWithDefaultApp(string) error {
	return errors.New("opening local files is unavailable on Android")
}

func sshAgentSocket() string { return "" }

func (a *App) addKeyToAgent(string, string) {}

func shutdownSSHAgent() {}
