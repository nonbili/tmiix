package main

import "io"

type terminalStream interface {
	io.ReadWriteCloser
	Resize(cols, rows uint16) error
	Wait() error
}

type terminalSize struct {
	cols, rows uint16
}

func (s terminalSize) valid() bool { return s.cols > 0 && s.rows > 0 }
