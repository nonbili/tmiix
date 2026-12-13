//go:build !android && !ios

package main

import (
	"os"
	"os/exec"
	"sync"
	"syscall"

	"github.com/creack/pty"
)

type processTerminal struct {
	*os.File
	cmd      *exec.Cmd
	waitOnce sync.Once
	waitErr  error
}

func openProcessTerminal(cmd *exec.Cmd, size terminalSize) (*processTerminal, string, error) {
	// Keep the slave path for matching tmux's #{client_tty}.
	ptmx, tty, err := pty.Open()
	if err != nil {
		return nil, "", err
	}
	defer tty.Close()
	if size.valid() {
		if err := pty.Setsize(ptmx, &pty.Winsize{Cols: size.cols, Rows: size.rows}); err != nil {
			_ = ptmx.Close()
			return nil, "", err
		}
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
	cmd.SysProcAttr.Setctty = true
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	if err := cmd.Start(); err != nil {
		_ = ptmx.Close()
		return nil, "", err
	}
	return &processTerminal{File: ptmx, cmd: cmd}, tty.Name(), nil
}

func (t *processTerminal) Resize(cols, rows uint16) error {
	return pty.Setsize(t.File, &pty.Winsize{Cols: cols, Rows: rows})
}

func (t *processTerminal) Wait() error {
	t.waitOnce.Do(func() { t.waitErr = t.cmd.Wait() })
	return t.waitErr
}

func (t *processTerminal) Close() error {
	err := t.File.Close()
	_ = t.cmd.Process.Kill()
	_ = t.Wait()
	return err
}
