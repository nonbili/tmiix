package main

import "io"

type terminalStream interface {
	io.ReadWriteCloser
	Resize(cols, rows uint16) error
	Wait() error
}
