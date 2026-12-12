package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var allowedImageExt = map[string]string{
	"png":  "png",
	"jpg":  "jpg",
	"jpeg": "jpg",
	"gif":  "gif",
	"webp": "webp",
	"bmp":  "bmp",
}

func sanitizeImageExt(ext string) string {
	ext = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
	if normalized, ok := allowedImageExt[ext]; ok {
		return normalized
	}
	return "png"
}

func pasteImageFilename(ext string) string {
	var buf [6]byte
	_, _ = rand.Read(buf[:])
	return fmt.Sprintf("tmiix-paste-%d-%s.%s", time.Now().Unix(), hex.EncodeToString(buf[:]), ext)
}

// PasteClipboardImage checks the system clipboard for an image. If one is
// present, it stages the bytes in a temp file (locally, or on the remote host
// for SSH-attached tabs) and returns the path to paste into the terminal.
// Returns "" with no error when the clipboard does not contain an image, so
// the frontend can fall back to a normal text paste.
func (a *App) PasteClipboardImage(tabId string) (string, error) {
	log.Printf("[tmiix paste] PasteClipboardImage tab=%s", tabId)
	raw, ext, err := readClipboardImage()
	if err != nil {
		log.Printf("[tmiix paste] PasteClipboardImage read failed tab=%s err=%v", tabId, err)
		return "", err
	}
	if len(raw) == 0 {
		log.Printf("[tmiix paste] PasteClipboardImage no image tab=%s", tabId)
		return "", nil
	}
	log.Printf("[tmiix paste] PasteClipboardImage got bytes tab=%s ext=%s bytes=%d", tabId, ext, len(raw))
	return a.stagePastedImage(tabId, raw, ext)
}

// PasteImageData stages image bytes supplied by the frontend paste event and
// returns the path that should be pasted into the terminal.
func (a *App) PasteImageData(tabId, dataBase64, ext string) (string, error) {
	log.Printf("[tmiix paste] PasteImageData tab=%s ext=%s base64_chars=%d", tabId, ext, len(dataBase64))
	raw, err := base64.StdEncoding.DecodeString(dataBase64)
	if err != nil {
		log.Printf("[tmiix paste] PasteImageData decode failed tab=%s err=%v", tabId, err)
		return "", err
	}
	if len(raw) == 0 {
		log.Printf("[tmiix paste] PasteImageData empty payload tab=%s", tabId)
		return "", nil
	}
	log.Printf("[tmiix paste] PasteImageData decoded tab=%s bytes=%d", tabId, len(raw))
	return a.stagePastedImage(tabId, raw, ext)
}

func (a *App) stagePastedImage(tabId string, raw []byte, ext string) (string, error) {
	ctx := a.sshContext()
	log.Printf("[tmiix paste] stagePastedImage start tab=%s ext=%s bytes=%d", tabId, ext, len(raw))
	a.mu.Lock()
	s, ok := a.tabs[tabId]
	serverName := ""
	if ok {
		serverName = s.serverName
	}
	a.mu.Unlock()
	if !ok {
		log.Printf("[tmiix paste] stagePastedImage tab not open tab=%s", tabId)
		return "", fmt.Errorf("tab %q not open", tabId)
	}

	name := pasteImageFilename(sanitizeImageExt(ext))

	if serverName == "" {
		path := filepath.Join(os.TempDir(), name)
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			log.Printf("[tmiix paste] local write failed tab=%s path=%s err=%v", tabId, path, err)
			return "", err
		}
		log.Printf("[tmiix paste] local image staged tab=%s path=%s bytes=%d", tabId, path, len(raw))
		return path, nil
	}

	log.Printf("[tmiix paste] remote image staging tab=%s server=%s", tabId, serverName)
	srv, err := a.findServer(serverName)
	if err != nil {
		log.Printf("[tmiix paste] remote server lookup failed tab=%s server=%s err=%v", tabId, serverName, err)
		return "", err
	}
	remotePath := "/tmp/" + name
	if err := a.writeRemotePastedImage(ctx, serverName, srv, remotePath, raw); err != nil {
		log.Printf("[tmiix paste] remote image staging failed tab=%s server=%s path=%s err=%v", tabId, serverName, remotePath, err)
		return "", err
	}
	log.Printf("[tmiix paste] remote image staged tab=%s server=%s path=%s bytes=%d", tabId, serverName, remotePath, len(raw))
	return remotePath, nil
}

func (a *App) writeRemotePastedImage(ctx context.Context, serverName string, srv *SSHServer, remotePath string, raw []byte) error {
	return a.writeRemoteFile(ctx, serverName, srv, remotePath, raw, false)
}

// writeRemoteFile stages raw bytes at remotePath on the server by streaming
// base64 to the remote decoder. With noclobber set the write fails if remotePath
// already exists.
func (a *App) writeRemoteFile(ctx context.Context, serverName string, srv *SSHServer, remotePath string, raw []byte, noclobber bool) error {
	log.Printf("[tmiix paste] writeRemoteFile start server=%s path=%s bytes=%d noclobber=%t", serverName, remotePath, len(raw), noclobber)
	script := "umask 077; "
	if noclobber {
		script += "set -C; "
		script += "base64 -d > " + shellQuotePath(remotePath)
	} else {
		// Overwrites stream to a temp file and mv into place so an
		// interrupted transfer never leaves the destination truncated.
		tmp := shellQuotePath(remotePath + ".tmiix-partial")
		script += "base64 -d > " + tmp +
			" && mv -f " + tmp + " " + shellQuotePath(remotePath) +
			" || { rm -f " + tmp + "; exit 1; }"
	}
	input := strings.NewReader(base64.StdEncoding.EncodeToString(raw))
	out, err := a.remoteTransport().stream(ctx, *srv, script, input)
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			log.Printf("[tmiix paste] writeRemoteFile failed without output server=%s err=%v", serverName, err)
			return err
		}
		log.Printf("[tmiix paste] writeRemoteFile failed server=%s output=%q err=%v", serverName, msg, err)
		return fmt.Errorf("%s", msg)
	}
	log.Printf("[tmiix paste] writeRemoteFile complete server=%s path=%s output_bytes=%d", serverName, remotePath, len(out))
	return nil
}
