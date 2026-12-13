package main

import (
	"bufio"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

// startEchoServer answers each line with the same line.
func startEchoServer(t *testing.T) *net.TCPAddr {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}()
		}
	}()
	return listener.Addr().(*net.TCPAddr)
}

func freeLocalPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func echoThrough(t *testing.T, port int, line string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", itoa(port)), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(conn, line+"\n"); err != nil {
		t.Fatal(err)
	}
	got, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || strings.TrimSpace(got) != line {
		t.Fatalf("echo through forward = %q, error = %v", got, err)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func newForwardTestApp(t *testing.T, f nativeSSHFixture) *App {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	server := f.server
	server.FromConfig = false
	if err := saveServers([]SSHServer{server}); err != nil {
		t.Fatal(err)
	}
	app := NewApp()
	app.sshBackendOnce.Do(func() { app.sshBackend = &app.nativeSSH })
	t.Cleanup(func() {
		app.stopAllForwards()
		app.nativeSSH.close()
	})
	return app
}

func TestPortForwardCarriesTrafficAndReconnects(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newForwardTestApp(t, f)
	echo := startEchoServer(t)
	port := freeLocalPort(t)

	saved, err := app.SavePortForward(PortForward{Server: f.server.Name, LocalPort: port, RemotePort: echo.Port})
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID == "" || saved.RemoteHost != "127.0.0.1" {
		t.Fatalf("saved forward = %+v", saved)
	}
	if err := app.StartPortForward(saved.ID); err != nil {
		t.Fatal(err)
	}
	connection := <-f.connections
	echoThrough(t, port, "hello")
	echoThrough(t, port, "again")

	statuses, err := app.ListPortForwards(f.server.Name)
	if err != nil || len(statuses) != 1 || !statuses[0].Running || !statuses[0].Connected {
		t.Fatalf("statuses = %+v, error = %v", statuses, err)
	}

	// The server goes away, as after the device slept. The next client connects again.
	_ = connection.Close()
	deadline := time.Now().Add(5 * time.Second)
	for app.forwards.status(saved).Connected {
		if time.Now().After(deadline) {
			t.Fatal("forward still reports a connection after it was closed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	echoThrough(t, port, "reconnected")
	<-f.connections

	// An automatic lock leaves the forward working.
	app.autoLock.mu.Lock()
	app.lock()
	app.autoLock.mu.Unlock()
	echoThrough(t, port, "after lock")

	// Locking by hand stops it.
	app.LockNow()
	if _, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", itoa(port)), time.Second); err == nil {
		t.Fatal("local port still accepts connections after LockNow")
	}
	if status := app.forwards.status(saved); status.Running {
		t.Fatalf("status after LockNow = %+v", status)
	}
}

func TestPortForwardRejectsUsedPortsAndReportsStartErrors(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newForwardTestApp(t, f)
	port := freeLocalPort(t)

	first, err := app.SavePortForward(PortForward{Server: f.server.Name, LocalPort: port, RemotePort: 3389})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.SavePortForward(PortForward{Server: f.server.Name, LocalPort: port, RemotePort: 22}); err == nil {
		t.Fatal("saved two forwards on the same local port")
	}
	if _, err := app.SavePortForward(PortForward{Server: f.server.Name, LocalPort: 80, RemotePort: 22}); err == nil {
		t.Fatal("saved a privileged local port")
	}

	// Someone else holds the port.
	busy, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	if err := app.StartPortForward(first.ID); err == nil {
		t.Fatal("started a forward on a port in use")
	}
	_ = busy.Close()

	// The server refuses the login: the forward stops and says why.
	f.server.User = "someone-else"
	if err := saveServers([]SSHServer{f.server}); err != nil {
		t.Fatal(err)
	}
	if err := app.StartPortForward(first.ID); err == nil {
		t.Fatal("started a forward whose login fails")
	}
	status := app.forwards.status(first)
	if status.Running || status.Error == "" {
		t.Fatalf("status after a failed login = %+v", status)
	}

	if err := app.RemovePortForward(first.ID); err != nil {
		t.Fatal(err)
	}
	if statuses, _ := app.ListPortForwards(""); len(statuses) != 0 {
		t.Fatalf("forwards after remove = %+v", statuses)
	}
}

func TestRemovingServerRemovesItsForwards(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newForwardTestApp(t, f)
	echo := startEchoServer(t)
	port := freeLocalPort(t)

	saved, err := app.SavePortForward(PortForward{Server: f.server.Name, LocalPort: port, RemotePort: echo.Port})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.StartPortForward(saved.ID); err != nil {
		t.Fatal(err)
	}
	<-f.connections
	if err := app.RemoveSSHServer(f.server.Name); err != nil {
		t.Fatal(err)
	}
	if status := app.forwards.status(saved); status.Running {
		t.Fatalf("forward still runs after its server was removed: %+v", status)
	}
	if statuses, _ := app.ListPortForwards(""); len(statuses) != 0 {
		t.Fatalf("forwards after removing the server = %+v", statuses)
	}
	// The port is free for another server's forward.
	if _, err := app.SavePortForward(PortForward{Server: "other", LocalPort: port, RemotePort: 22}); err != nil {
		t.Fatal(err)
	}
}
