//go:build !android && !ios

package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/term"
)

// ssh can put its questions to a program instead of the terminal. That program
// is tmiix itself, which passes them to the running app through a socket. So
// nothing that a server prints can pass for a question of ssh.
const (
	askpassSocketEnv = "TMIIX_ASKPASS_SOCKET"
	askpassTokenEnv  = "TMIIX_ASKPASS_TOKEN"
)

var (
	openSSHVersion      = regexp.MustCompile(`^OpenSSH_(\d+)\.(\d+)`)
	hostTrustQuestion   = regexp.MustCompile(`^The authenticity of host '([^'\n]+)' can't be established`)
	hostTrustParens     = regexp.MustCompile(` \([^()]*\)$`)
	hostKeyFingerprint  = regexp.MustCompile(`(?m)^(\S+) key fingerprint is:? (SHA256:[A-Za-z0-9+/]+)`)
	errAskpassQuestion  = errors.New("ssh asks something that can only be answered in a terminal. Open a shell to the server first")
	errAskpassCancelled = errors.New("cancelled")
)

type askpassQuestion struct {
	Token  string `json:"token"`
	Prompt string `json:"prompt"`
	// Notice means that ssh only informs the user, for example to touch a
	// hardware key.
	Notice bool `json:"notice"`
}

type askpassReply struct {
	Answer string `json:"answer"`
	OK     bool   `json:"ok"`
	// Terminal tells the helper to ask in the terminal that ssh runs in.
	Terminal bool `json:"terminal"`
}

type askpassServer struct {
	checkOnce sync.Once
	supported bool

	mu       sync.Mutex
	dir      string
	listener net.Listener
	sessions map[string]*askpassSession
	trusting map[sshHostTrust]*hostTrustWait
}

type hostTrustWait struct {
	done chan struct{}
	err  error
}

// askpassSession answers the questions of one ssh command.
type askpassSession struct {
	app    *App
	ctx    context.Context
	cancel context.CancelFunc
	owner  string
	token  string
	// prompt allows dialogs. Without it every question is refused.
	prompt bool
	// terminal is set if the user sees the terminal of ssh and can answer there
	// what has no dialog.
	terminal bool
	// waiting counts the open dialogs.
	waiting atomic.Int32

	mu  sync.Mutex
	err error // why a question was refused
}

// usesAskpass reports whether ssh passes its questions to a program even if it
// has a terminal. That needs OpenSSH 8.4, and since 8.5 questions of the server
// start with "(user@host)", so they cannot pass for others.
func (a *App) usesAskpass() bool {
	a.askpass.checkOnce.Do(func() {
		out, _ := exec.Command("ssh", "-V").CombinedOutput()
		if match := openSSHVersion.FindSubmatch(out); match != nil {
			major, _ := strconv.Atoi(string(match[1]))
			minor, _ := strconv.Atoi(string(match[2]))
			a.askpass.supported = major > 8 || major == 8 && minor >= 5
		}
	})
	return a.askpass.supported
}

// startAskpass must be followed by end, or ctx must end.
func (a *App) startAskpass(ctx context.Context, owner string, prompt, terminal bool) *askpassSession {
	s := &askpassSession{app: a, owner: owner, prompt: prompt, terminal: terminal}
	s.ctx, s.cancel = context.WithCancel(ctx)
	if !a.usesAskpass() {
		return s
	}
	srv := &a.askpass
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.listener == nil {
		dir, err := controlDir()
		if err == nil {
			srv.listener, err = net.Listen("unix", filepath.Join(dir, "a"))
		}
		if err != nil {
			log.Printf("askpass socket failed: %v", err)
			return s
		}
		srv.dir = dir
		srv.sessions = map[string]*askpassSession{}
		go a.serveAskpass(srv.listener)
	}
	s.token = rand.Text()
	srv.sessions[s.token] = s
	context.AfterFunc(s.ctx, func() {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		delete(srv.sessions, s.token)
	})
	return s
}

func (s *askpassSession) end() { s.cancel() }

func (s *askpassSession) env() []string {
	env := termEnv()
	exe, err := os.Executable()
	if s.token == "" || err != nil {
		return env
	}
	return append(env,
		"SSH_ASKPASS="+exe,
		"SSH_ASKPASS_REQUIRE=force",
		askpassSocketEnv+"="+filepath.Join(s.app.askpass.dir, "a"),
		askpassTokenEnv+"="+s.token,
	)
}

// scrapes reports whether passphrase prompts have to be found in the output,
// because ssh is too old or there is no socket for askpass.
func (s *askpassSession) scrapes() bool { return s.prompt && s.token == "" }

func (s *askpassSession) refuse(err error) askpassReply {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		s.err = err
	}
	if !s.terminal {
		// ssh would go on with the next key.
		s.cancel()
	}
	return askpassReply{}
}

func (s *askpassSession) refusal() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (srv *askpassServer) close() {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.listener != nil {
		_ = srv.listener.Close()
		_ = os.RemoveAll(srv.dir)
	}
}

func (a *App) serveAskpass(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			reader := bufio.NewReader(conn)
			line, err := reader.ReadBytes('\n')
			var question askpassQuestion
			if err != nil || json.Unmarshal(line, &question) != nil {
				return
			}
			a.askpass.mu.Lock()
			session := a.askpass.sessions[question.Token]
			a.askpass.mu.Unlock()
			if session == nil {
				return
			}
			// The helper ends with its ssh, which must close the dialog.
			ctx, cancel := context.WithCancel(session.ctx)
			defer cancel()
			go func() {
				_, _ = reader.ReadByte()
				cancel()
			}()
			_ = json.NewEncoder(conn).Encode(session.answer(ctx, question))
		}()
	}
}

func (s *askpassSession) answer(ctx context.Context, question askpassQuestion) askpassReply {
	if question.Notice {
		return askpassReply{OK: true, Terminal: s.terminal}
	}
	if !s.prompt {
		return askpassReply{}
	}
	if strings.HasPrefix(question.Prompt, string(passphraseTrigger)) {
		s.waiting.Add(1)
		defer s.waiting.Add(-1)
		req := s.app.passphrases.register(s.owner, strings.TrimSpace(question.Prompt), true)
		defer s.app.passphrases.cancel(req.id)
		select {
		case <-ctx.Done():
			return askpassReply{}
		case value, ok := <-req.reply:
			if !ok {
				return s.refuse(errAskpassCancelled)
			}
			return askpassReply{Answer: value, OK: true}
		}
	}
	if host, ok := parseHostTrustQuestion(question.Prompt); ok {
		s.waiting.Add(1)
		defer s.waiting.Add(-1)
		if err := s.app.askHostTrust(ctx, s.owner, host); err != nil {
			return s.refuse(err)
		}
		return askpassReply{Answer: "yes", OK: true}
	}
	if s.terminal {
		return askpassReply{OK: true, Terminal: true}
	}
	return s.refuse(errAskpassQuestion)
}

func parseHostTrustQuestion(prompt string) (sshHostTrust, bool) {
	host := hostTrustQuestion.FindStringSubmatch(prompt)
	key := hostKeyFingerprint.FindStringSubmatch(prompt)
	if host == nil || key == nil {
		return sshHostTrust{}, false
	}
	// ssh adds the IP address in parentheses.
	address := hostTrustParens.ReplaceAllString(host[1], "")
	return sshHostTrust{Address: address, KeyType: key[1], Fingerprint: key[2]}, true
}

// askHostTrust asks once for commands that connect to a new server together.
func (a *App) askHostTrust(ctx context.Context, owner string, host sshHostTrust) error {
	srv := &a.askpass
	for {
		srv.mu.Lock()
		wait := srv.trusting[host]
		if wait == nil {
			wait = &hostTrustWait{done: make(chan struct{})}
			if srv.trusting == nil {
				srv.trusting = map[sshHostTrust]*hostTrustWait{}
			}
			srv.trusting[host] = wait
			srv.mu.Unlock()
			wait.err = a.passphrases.requestHostTrust(ctx, owner, host)
			srv.mu.Lock()
			delete(srv.trusting, host)
			srv.mu.Unlock()
			close(wait.done)
			return wait.err
		}
		srv.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wait.done:
			// Only the command that asked may have ended.
			if !errors.Is(wait.err, context.Canceled) {
				return wait.err
			}
		}
	}
}

// runAskpass is the program that ssh starts. It reports whether this process is
// one, in which case it is done.
func runAskpass() bool {
	socket := os.Getenv(askpassSocketEnv)
	if socket == "" || len(os.Args) != 2 {
		return false
	}
	answer, err := askApp(socket, askpassQuestion{
		Token:  os.Getenv(askpassTokenEnv),
		Prompt: os.Args[1],
		Notice: os.Getenv("SSH_ASKPASS_PROMPT") == "none",
	})
	if err != nil {
		os.Exit(1)
	}
	fmt.Println(answer)
	return true
}

func askApp(socket string, question askpassQuestion) (string, error) {
	conn, err := net.Dial("unix", socket)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if err := json.NewEncoder(conn).Encode(question); err != nil {
		return "", err
	}
	var reply askpassReply
	if err := json.NewDecoder(conn).Decode(&reply); err != nil {
		return "", err
	}
	if !reply.OK {
		return "", errAskpassCancelled
	}
	if !reply.Terminal {
		return reply.Answer, nil
	}

	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return "", err
	}
	defer tty.Close()
	if question.Notice {
		_, err := fmt.Fprintf(tty, "%s\r\n", question.Prompt)
		return "", err
	}
	if _, err := fmt.Fprint(tty, question.Prompt); err != nil {
		return "", err
	}
	if strings.Contains(question.Prompt, "(yes/no") {
		line, err := bufio.NewReader(tty).ReadString('\n')
		return strings.TrimSpace(line), err
	}
	secret, err := term.ReadPassword(int(tty.Fd()))
	_, _ = fmt.Fprint(tty, "\r\n")
	return string(secret), err
}
