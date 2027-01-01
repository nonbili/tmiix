package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// TmuxWindow is a window of a remote tmux session, for the Android window bar.
type TmuxWindow struct {
	ID      string `json:"id"`
	Index   int    `json:"index"`
	Name    string `json:"name"`
	Active  bool   `json:"active"`
	Last    bool   `json:"last"` // active before this one
	Panes   int    `json:"panes"`
	Pane    int    `json:"pane"` // position of the active pane, from 0
	Zoomed  bool   `json:"zoomed"`
	Alert   bool   `json:"alert"`
	Command string `json:"command"` // running in the active pane
}

type TmuxState struct {
	Windows []TmuxWindow `json:"windows"`
	Prefix  string       `json:"prefix"` // in tmux notation, such as "C-b"
	// Whether the window or pane switch that was asked for happened.
	Switched bool `json:"switched"`
}

// A zoomed pane is zoomed on every client of the session. So tmiix marks the
// windows it zooms with the tty it is attached on, and unzooms those when that
// terminal ends. This runs on the server, where it also works for a connection
// that dropped. A window the user zoomed has no mark and is left alone. Grouped
// sessions list the same window more than once.
//
// The mark goes away as soon as anyone unzooms the window, through a tmux hook,
// so that a later zoom is theirs. The hook is global, as one on the window would
// turn off the user's global hooks there, and goes away with the last mark.
//
// These scripts pass through the user's login shell, which may be csh: they
// must not contain a newline or an exclamation mark.
const tmuxZoomMark = "@tmiix_zoom"
const tmuxZoomHook = "window-layout-changed[7717]"

const tmuxUnzoomScript = `t=$(tty); trap : HUP; "$@"; c=$?; ` +
	`tmux list-windows -a -F "#{window_id} #{window_zoomed_flag} #{` + tmuxZoomMark + `}" 2>/dev/null | sort -u | ` +
	`while read -r w z m; do if [ "$m" = "$t" ]; then ` +
	`if [ "$z" = 1 ]; then tmux resize-pane -Z -t "$w"; fi; ` +
	`tmux set-option -w -u -t "$w" ` + tmuxZoomMark + `; fi; done 2>/dev/null; ` +
	`tmux list-windows -a -F "#{` + tmuxZoomMark + `}" 2>/dev/null | grep -q . || ` +
	`tmux set-hook -gw -u "` + tmuxZoomHook + `" 2>/dev/null; exit $c`

const tmuxWindowFormat = `#{window_id} #{window_index} #{window_active} #{window_panes} #{window_zoomed_flag} ` +
	`#{||:#{window_bell_flag},#{window_activity_flag}} #{pane_index} b=#{pane-base-index} p=#{prefix} q=#{prefix2} #{window_last_flag} c=#{s/ /_/:pane_current_command} #{window_name}`

// These need our tty in t, and the session in s.
const tmuxZoomFunctions = `flag() { tmux display-message -p -t "$s" "$1"; }; ` +
	`mark() { tmux set-option -w -t "$s" ` + tmuxZoomMark + ` "$t"; ` +
	`tmux set-hook -gw "` + tmuxZoomHook + `" "if-shell -F '#{&&:#{` + tmuxZoomMark + `},#{==:#{window_zoomed_flag},0}}' ` +
	`'set-option -w -u ` + tmuxZoomMark + `'" 2>/dev/null; }; `

// Zooms the active pane of session $1 before attaching, if $2 is 1. Zooming it
// afterwards would first show all panes, and resize the programs in them. It
// also takes over the mark of a lost connection, which then leaves the zoom.
const tmuxAttachZoomScript = `if [ "$2" = 1 ]; then t=$(tty); s="=$1:"; ` + tmuxZoomFunctions +
	`if [ "$(flag "#{window_zoomed_flag}")" = 1 ]; then if [ -n "$(flag "#{` + tmuxZoomMark + `}")" ]; then mark; fi; ` +
	`elif [ "$(flag "#{window_panes}")" -gt 1 ]; then tmux resize-pane -Z -t "$s" && mark; fi; fi >/dev/null 2>&1; `

// Arguments: our tty, action, its window ID, and 1 to zoom the pane that is
// active afterwards. Prints 1, or 0 if the action did not switch as asked, and
// then the windows.
//
// The user can switch our client to another session inside tmux, or leave tmux
// for the shell below it. So these act on the session our client shows now, and
// do nothing without a client. All but the polling wait for one to attach.
//
// tmux sizes a window for the client that used it last, and these commands do
// not count as use. Without more, a window last used on a desktop would stay
// that wide and be cut off here. So every action also switches our client to
// the session it is already on, which makes tmux use its size.
const tmuxActionScript = `t=$1; ` +
	`client() { tmux list-clients -F "#{client_tty} #{session_id}" 2>/dev/null | sed -n "s|^$t ||p"; }; ` +
	`n=20; if [ "$2$4" = 0 ]; then n=0; fi; while ` +
	`i=$(client); [ -z "$i" ] && [ $n -gt 0 ]; do n=$((n-1)); sleep 0.1 || break; done; ` +
	`if [ -z "$i" ]; then exit 0; fi; s="$i:"; r=1; ` +
	// For a tmux without that hook.
	`tmux list-windows -t "$s" -F "#{window_id} #{window_zoomed_flag} #{` + tmuxZoomMark + `}" | ` +
	`while read -r w z m; do if [ "$z" = 0 ] && [ -n "$m" ]; then tmux set-option -w -u -t "$w" ` + tmuxZoomMark + `; fi; done; ` +
	tmuxZoomFunctions +
	`zoom() { if [ "$(flag "#{window_zoomed_flag}")" = 1 ]; then if [ -n "$(flag "#{` + tmuxZoomMark + `}")" ]; then mark; fi; ` +
	`elif [ "$(flag "#{window_panes}")" -gt 1 ]; then tmux resize-pane -Z -t "$s" && mark; fi; ` +
	// The terminal ended meanwhile, and may have cleaned up before the mark.
	`if [ -z "$(client)" ] && [ "$(flag "#{` + tmuxZoomMark + `}")" = "$t" ]; then ` +
	`tmux resize-pane -Z -t "$s"; tmux set-option -w -u -t "$s" ` + tmuxZoomMark + `; fi; }; ` +
	`case $2 in ` +
	`window) tmux select-window -t "$s$3" 2>/dev/null || r=0;; ` +
	`next|prev) d=+; if [ $2 = prev ]; then d=-; fi; p=$(flag "#{pane_id}"); ` +
	// Keeping the zoom while changing panes needs tmux 3.1.
	`if [ "$(flag "#{window_id}")" = "$3" ]; then tmux select-pane -Z -t "$s.$d" 2>/dev/null || tmux select-pane -t "$s.$d"; else r=0; fi; ` +
	`if [ "$(flag "#{pane_id}")" = "$p" ]; then r=0; fi;; ` +
	`unzoom) if [ "$(flag "#{window_id} #{window_zoomed_flag}")" = "$3 1" ]; then ` +
	`tmux resize-pane -Z -t "$s" && tmux set-option -w -u -t "$s" ` + tmuxZoomMark + `; fi;; ` +
	`zoom) if [ "$(flag "#{window_id} #{window_zoomed_flag}")" = "$3 0" ]; then zoom; fi;; ` +
	`esac; ` +
	`if [ -n "$2" ]; then tmux switch-client -E -c "$t" -t "$s" 2>/dev/null; fi; ` +
	`if [ "$4$r" = 11 ]; then zoom; fi; ` +
	// Someone else may have switched in between.
	`case "$2 $(flag "#{window_id}")" in "window $3"|"next $3"|"prev $3") ;; window*|next*|prev*) r=0;; esac; ` +
	`echo $r; tmux list-windows -t "$s" -F "$5"`

var tmuxWindowID = regexp.MustCompile(`^@[0-9]+$`)

// GetTmuxState lists the windows of the session that the tab shows. With zoom it
// first zooms the active pane, unless the window has only one. With fit it makes
// tmux size the window for this terminal.
func (a *App) GetTmuxState(tabId string, fit, zoom bool) (*TmuxState, error) {
	action := ""
	if fit {
		action = "fit"
	}
	return a.tmuxAction(tabId, action, "", zoom)
}

func (a *App) SelectTmuxWindow(tabId, windowID string, zoom bool) (*TmuxState, error) {
	if !tmuxWindowID.MatchString(windowID) {
		return nil, errors.New("invalid tmux window")
	}
	return a.tmuxAction(tabId, "window", windowID, zoom)
}

// CycleTmuxPane changes panes only while windowID is still the active window.
func (a *App) CycleTmuxPane(tabId, windowID string, next, zoom bool) (*TmuxState, error) {
	action := "prev"
	if next {
		action = "next"
	}
	return a.tmuxAction(tabId, action, windowID, zoom)
}

// SetTmuxZoom does nothing when windowID is no longer the active window.
func (a *App) SetTmuxZoom(tabId, windowID string, zoomed bool) (*TmuxState, error) {
	action := "unzoom"
	if zoomed {
		action = "zoom"
	}
	return a.tmuxAction(tabId, action, windowID, false)
}

func tmuxActionCommand(tty, action, windowID string, zoom bool) string {
	return remoteCommand("/bin/sh", "-c", tmuxActionScript, "sh", tty, action, windowID, zoomArg(zoom), tmuxWindowFormat)
}

func zoomArg(zoom bool) string {
	if zoom {
		return "1"
	}
	return "0"
}

func (a *App) tmuxAction(tabId, action, windowID string, zoom bool) (*TmuxState, error) {
	a.mu.Lock()
	var server *SSHServer
	var tabCtx context.Context
	tty := ""
	if s := a.tabs[tabId]; s != nil {
		server, tabCtx, tty = s.server, s.serverCtx, s.remoteTTY
	}
	a.mu.Unlock()
	if server == nil || tty == "" {
		return nil, nil // closed, or not ready
	}
	ctx, cancel := context.WithTimeout(tabCtx, 10*time.Second)
	defer cancel()
	// Never prompt: this also runs in the background.
	out, err := a.remoteTransport().run(ctx, *server, tmuxActionCommand(tty, action, windowID, zoom), false)
	if err != nil {
		return nil, err
	}
	return parseTmuxState(string(out))
}

func parseTmuxState(out string) (*TmuxState, error) {
	state := &TmuxState{Windows: []TmuxWindow{}}
	if out == "" { // the terminal is not in tmux
		return state, nil
	}
	switched, windows, _ := strings.Cut(out, "\n")
	state.Switched = switched == "1"
	for _, line := range strings.Split(strings.TrimRight(windows, "\n"), "\n") {
		fields := strings.SplitN(line, " ", 13)
		if len(fields) != 13 || !tmuxWindowID.MatchString(fields[0]) {
			return nil, fmt.Errorf("unexpected tmux output: %q", line)
		}
		number := func(i int) int { n, _ := strconv.Atoi(fields[i]); return n }
		base, _ := strconv.Atoi(strings.TrimPrefix(fields[7], "b="))
		state.Windows = append(state.Windows, TmuxWindow{
			ID: fields[0], Index: number(1), Active: fields[2] == "1", Panes: number(3), Zoomed: fields[4] == "1",
			Alert: fields[5] == "1", Pane: max(0, number(6)-base), Last: fields[10] == "1", Command: strings.TrimPrefix(fields[11], "c="), Name: fields[12],
		})
		state.Prefix = strings.TrimPrefix(fields[8], "p=")
		if state.Prefix == "" || state.Prefix == "None" {
			state.Prefix = strings.TrimPrefix(fields[9], "q=")
		}
	}
	return state, nil
}
