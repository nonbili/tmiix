//go:build !android && !ios

package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// readClipboardImage tries to read an image off the system clipboard. It
// returns (bytes, ext) on success, ("", "") if no image is available, or an
// error if the lookup itself failed in an unexpected way.
//
// On macOS it uses osascript; on Wayland it uses wl-paste; on X11 it falls
// back to xclip. We prefer png > jpeg > gif > webp > bmp where the platform
// surfaces multiple types.
func readClipboardImage() ([]byte, string, error) {
	log.Printf("[tmiix paste] readClipboardImage os=%s", runtime.GOOS)
	if runtime.GOOS == "darwin" {
		return readClipboardImageDarwin()
	}
	var preferred = []struct {
		mime string
		ext  string
	}{
		{"image/png", "png"},
		{"image/jpeg", "jpg"},
		{"image/jpg", "jpg"},
		{"image/gif", "gif"},
		{"image/webp", "webp"},
		{"image/bmp", "bmp"},
	}

	if _, err := exec.LookPath("wl-paste"); err == nil {
		log.Printf("[tmiix paste] using wl-paste")
		out, err := exec.Command("wl-paste", "--list-types").Output()
		if err == nil {
			types := strings.Split(strings.TrimSpace(string(out)), "\n")
			log.Printf("[tmiix paste] wl-paste types=%q", types)
			for _, p := range preferred {
				if hasType(types, p.mime) {
					data, err := exec.Command("wl-paste", "--type", p.mime).Output()
					if err != nil {
						return nil, "", fmt.Errorf("wl-paste %s: %w", p.mime, err)
					}
					if len(data) == 0 {
						continue
					}
					log.Printf("[tmiix paste] wl-paste image mime=%s bytes=%d", p.mime, len(data))
					return data, p.ext, nil
				}
			}
			log.Printf("[tmiix paste] wl-paste no supported image type")
			return nil, "", nil
		}
		log.Printf("[tmiix paste] wl-paste list-types failed: %v", err)
	}

	if _, err := exec.LookPath("xclip"); err == nil {
		log.Printf("[tmiix paste] using xclip")
		out, err := exec.Command("xclip", "-selection", "clipboard", "-t", "TARGETS", "-o").Output()
		if err == nil {
			types := strings.Split(strings.TrimSpace(string(out)), "\n")
			log.Printf("[tmiix paste] xclip targets=%q", types)
			for _, p := range preferred {
				if hasType(types, p.mime) {
					data, err := exec.Command("xclip", "-selection", "clipboard", "-t", p.mime, "-o").Output()
					if err != nil {
						return nil, "", fmt.Errorf("xclip %s: %w", p.mime, err)
					}
					if len(data) == 0 {
						continue
					}
					log.Printf("[tmiix paste] xclip image mime=%s bytes=%d", p.mime, len(data))
					return data, p.ext, nil
				}
			}
			log.Printf("[tmiix paste] xclip no supported image type")
			return nil, "", nil
		}
		log.Printf("[tmiix paste] xclip TARGETS failed: %v", err)
	}

	log.Printf("[tmiix paste] no clipboard image helper found or no image available")
	return nil, "", nil
}

// readClipboardImageDarwin extracts a PNG from NSPasteboard via osascript.
// AppleScript writes raw bytes to a temp file, which Go then reads back.
// Returns ("", "") when the clipboard does not contain an image.
func readClipboardImageDarwin() ([]byte, string, error) {
	log.Printf("[tmiix paste] darwin osascript clipboard image read")
	f, err := os.CreateTemp("", "tmiix-pbpaste-*.png")
	if err != nil {
		return nil, "", err
	}
	path := f.Name()
	_ = f.Close()
	defer os.Remove(path)

	script := `try
  set imgData to the clipboard as «class PNGf»
  set fp to open for access POSIX file "` + path + `" with write permission
  set eof fp to 0
  write imgData to fp
  close access fp
  return "ok"
on error
  return "none"
end try`

	cmd := exec.Command("osascript", "-")
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.Output()
	if err != nil {
		log.Printf("[tmiix paste] osascript failed: %v", err)
		return nil, "", nil
	}
	if strings.TrimSpace(string(out)) != "ok" {
		log.Printf("[tmiix paste] osascript found no PNG image, output=%q", strings.TrimSpace(string(out)))
		return nil, "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	if len(data) == 0 {
		log.Printf("[tmiix paste] osascript wrote empty image")
		return nil, "", nil
	}
	log.Printf("[tmiix paste] osascript image bytes=%d", len(data))
	return data, "png", nil
}

func hasType(types []string, want string) bool {
	for _, t := range types {
		if strings.EqualFold(strings.TrimSpace(t), want) {
			return true
		}
	}
	return false
}
