package main

import (
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runUploadScript(t *testing.T, script, input string) (string, error) {
	t.Helper()
	cmd := exec.Command("sh", "-c", script)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestUploadScript(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "it's a file")
	content := strings.Repeat("new content ", 1000)
	encoded := base64.StdEncoding.EncodeToString([]byte(content))
	cut := encoded[:len(encoded)/8*4]
	check := func(want string, mode os.FileMode) {
		t.Helper()
		got, err := os.ReadFile(dest)
		if err != nil || string(got) != want {
			t.Fatalf("got %d bytes, err %v, want %d bytes", len(got), err, len(want))
		}
		if info, _ := os.Stat(dest); info.Mode().Perm() != mode {
			t.Fatalf("mode %v, want %v", info.Mode().Perm(), mode)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 1 {
			t.Fatalf("temp file left behind: %v", entries)
		}
	}

	if _, err := runUploadScript(t, uploadScript(dest, len(content), true), cut); err == nil {
		t.Fatal("interrupted first upload succeeded")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("interrupted first upload left %v", entries)
	}
	if out, err := runUploadScript(t, uploadScript(dest, len(content), true), encoded); err != nil {
		t.Fatalf("first upload: %v %s", err, out)
	}
	check(content, 0o600)

	if err := os.WriteFile(dest, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := runUploadScript(t, uploadScript(dest, len(content), true), encoded); err == nil || !strings.Contains(out, uploadExistsMarker) {
		t.Fatalf("existing file: %v %s", err, out)
	}
	check("old", 0o755)
	if out, err := runUploadScript(t, uploadScript(dest, len(content), false), cut); err == nil || !strings.Contains(out, "interrupted") {
		t.Fatalf("interrupted overwrite: %v %s", err, out)
	}
	check("old", 0o755)
	if out, err := runUploadScript(t, uploadScript(dest, len(content), false), encoded); err != nil {
		t.Fatalf("overwrite: %v %s", err, out)
	}
	check(content, 0o755)

	missing := filepath.Join(dir, "missing", "file")
	if out, err := runUploadScript(t, uploadScript(missing, len(content), true), encoded); err == nil || strings.Contains(out, uploadExistsMarker) {
		t.Fatalf("missing folder: %v %s", err, out)
	}
}

func TestCopyLocalFileKeepsMode(t *testing.T) {
	src := filepath.Join(t.TempDir(), "file")
	dir := t.TempDir()
	dest := filepath.Join(dir, "file")
	for path, content := range map[string]string{src: "new", dest: "old"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := copyLocalFile(src, dir, false); !errors.Is(err, errDropExists) {
		t.Fatalf("got %v, want errDropExists", err)
	}
	if err := copyLocalFile(src, dir, true); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dest); string(got) != "new" || info.Mode().Perm() != 0o600 {
		t.Fatalf("got %q with mode %v", got, info.Mode().Perm())
	}
}
