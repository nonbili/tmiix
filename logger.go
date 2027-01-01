package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
)

const maxLogSize = 1024 * 1024

var appLogPath string

func initAppLogger() (string, error) {
	logDir, err := appLogDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(logDir, "tmiix.log")
	rotateLogFile(path)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	// Logs of older versions were readable by other accounts.
	_ = f.Chmod(0o600)
	_ = os.Chmod(path+".1", 0o600)
	log.SetOutput(f)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	appLogPath = path
	log.Printf("tmiix starting version=%s commit=%s date=%s", appVersion, buildCommit, buildDate)
	return path, nil
}

func rotateLogFile(path string) {
	info, err := os.Stat(path)
	if err != nil || info.Size() <= maxLogSize {
		return
	}
	_ = os.Rename(path, fmt.Sprintf("%s.1", path))
}
