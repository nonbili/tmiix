package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestWriteFileAtomicKeepsSymlinkAndMode(t *testing.T) {
	dir := t.TempDir()
	target, link := filepath.Join(dir, "target"), filepath.Join(dir, "link")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(link, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(target)
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 || string(got) != "new" {
		t.Fatalf("link %v, err %v, target %q", info.Mode(), err, got)
	}
	if info, _ := os.Stat(target); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode())
	}
}

func TestAddSSHServerConcurrently(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if err := (&App{}).AddSSHServer(SSHServer{Name: fmt.Sprint(i), Host: "host"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if servers, err := loadServers(); err != nil || len(servers) != 20 {
		t.Fatalf("got %d servers, err %v", len(servers), err)
	}
}
