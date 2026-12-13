//go:build ignore

// A throwaway SSH server for store screenshots: one authorized key, exec and
// pty sessions, and port forwards to loopback ports, listening on 127.0.0.1
// only. Run by demo-server.sh.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"

	"github.com/creack/pty"
	"golang.org/x/crypto/ssh"
)

func main() {
	addr, hostKeyPath, authPath := os.Args[1], os.Args[2], os.Args[3]
	if host, _, err := net.SplitHostPort(addr); err != nil || !net.ParseIP(host).IsLoopback() {
		log.Fatalf("listen on a loopback address, not %s", addr)
	}
	hostPEM, err := os.ReadFile(hostKeyPath)
	must(err)
	signer, err := ssh.ParsePrivateKey(hostPEM)
	must(err)
	authBytes, err := os.ReadFile(authPath)
	must(err)
	allowed, _, _, _, err := ssh.ParseAuthorizedKey(authBytes)
	must(err)
	config := &ssh.ServerConfig{
		PublicKeyCallback: func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if bytes.Equal(key.Marshal(), allowed.Marshal()) {
				log.Printf("auth ok user=%s from=%s", c.User(), c.RemoteAddr())
				return nil, nil
			}
			log.Printf("auth rejected from=%s", c.RemoteAddr())
			return nil, io.EOF
		},
	}
	config.AddHostKey(signer)
	ln, err := net.Listen("tcp", addr)
	must(err)
	log.Printf("listening on %s", addr)
	for {
		conn, err := ln.Accept()
		if err != nil {
			continue
		}
		go serve(conn, config)
	}
}

func serve(conn net.Conn, config *ssh.ServerConfig) {
	sc, chans, reqs, err := ssh.NewServerConn(conn, config)
	if err != nil {
		log.Printf("handshake from %s: %v", conn.RemoteAddr(), err)
		return
	}
	log.Printf("connected %s client=%s", sc.RemoteAddr(), sc.ClientVersion())
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() == "direct-tcpip" {
			go forward(nc)
			continue
		}
		if nc.ChannelType() != "session" {
			nc.Reject(ssh.UnknownChannelType, "only sessions and port forwards")
			continue
		}
		ch, creqs, err := nc.Accept()
		if err != nil {
			continue
		}
		go session(ch, creqs)
	}
}

// forward serves a local port forward (ssh -L), to loopback addresses only.
func forward(nc ssh.NewChannel) {
	var target struct {
		Host       string
		Port       uint32
		OriginHost string
		OriginPort uint32
	}
	if err := ssh.Unmarshal(nc.ExtraData(), &target); err != nil {
		nc.Reject(ssh.ConnectionFailed, "bad request")
		return
	}
	host := target.Host
	if host == "localhost" {
		host = "127.0.0.1"
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		nc.Reject(ssh.Prohibited, "only loopback targets")
		return
	}
	conn, err := net.Dial("tcp", net.JoinHostPort(host, fmt.Sprint(target.Port)))
	if err != nil {
		nc.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	ch, reqs, err := nc.Accept()
	if err != nil {
		conn.Close()
		return
	}
	log.Printf("forward to %s:%d", host, target.Port)
	go ssh.DiscardRequests(reqs)
	go func() {
		io.Copy(conn, ch)
		conn.(*net.TCPConn).CloseWrite()
	}()
	io.Copy(ch, conn)
	ch.Close()
	conn.Close()
}

func session(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	var ptyReq bool
	var cols, rows uint32 = 80, 24
	var ptmx *os.File
	done := make(chan int, 1)
	started := false
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "USER=deploy", "LOGNAME=deploy",
		"SHELL=" + os.Getenv("SHELL"), "BASH_SILENCE_DEPRECATION_WARNING=1", "LANG=en_US.UTF-8"}
	for {
		select {
		case code := <-done:
			status := make([]byte, 4)
			binary.BigEndian.PutUint32(status, uint32(code))
			ch.SendRequest("exit-status", false, status)
			return
		case req, ok := <-reqs:
			if !ok {
				return
			}
			switch req.Type {
			case "env":
				var kv struct{ K, V string }
				ssh.Unmarshal(req.Payload, &kv)
				env = append(env, kv.K+"="+kv.V)
				req.Reply(true, nil)
			case "pty-req":
				ptyReq = true
				var p struct {
					Term          string
					Cols, Rows    uint32
					Width, Height uint32
					Modes         string
				}
				ssh.Unmarshal(req.Payload, &p)
				cols, rows = p.Cols, p.Rows
				env = append(env, "TERM="+p.Term)
				req.Reply(true, nil)
			case "window-change":
				var w struct{ Cols, Rows, Width, Height uint32 }
				ssh.Unmarshal(req.Payload, &w)
				if ptmx != nil {
					pty.Setsize(ptmx, &pty.Winsize{Cols: uint16(w.Cols), Rows: uint16(w.Rows)})
				}
				log.Printf("window-change %dx%d", w.Cols, w.Rows)
				req.Reply(true, nil)
			case "exec", "shell":
				if started {
					req.Reply(false, nil)
					continue
				}
				started = true
				var command string
				if req.Type == "exec" {
					var p struct{ Command string }
					ssh.Unmarshal(req.Payload, &p)
					command = p.Command
				}
				log.Printf("%s pty=%v %dx%d", req.Type, ptyReq, cols, rows)
				req.Reply(true, nil)
				cmd := exec.Command(os.Getenv("SHELL"), "-l")
				if command != "" {
					cmd = exec.Command("/bin/sh", "-c", command)
				}
				cmd.Env = env
				cmd.Dir = os.Getenv("HOME")
				if ptyReq {
					f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
					if err != nil {
						done <- 1
						continue
					}
					ptmx = f
					go io.Copy(f, ch)
					go func() {
						io.Copy(ch, f)
						cmd.Wait()
						done <- cmd.ProcessState.ExitCode()
					}()
				} else {
					cmd.Stdin = ch
					cmd.Stdout = ch
					cmd.Stderr = ch.Stderr()
					go func() {
						cmd.Run()
						code := 1
						if cmd.ProcessState != nil {
							code = cmd.ProcessState.ExitCode()
						}
						done <- code
					}()
				}
			default:
				req.Reply(false, nil)
			}
		}
	}
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
