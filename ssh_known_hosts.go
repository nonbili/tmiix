package main

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type KnownSSHHost struct {
	sshHostTrust
	Token string `json:"token"`
}

// Policy lines (CA and revocation) and host patterns are not individual pins.
func knownHostFields(line string) (offset int, hosts string, key ssh.PublicKey) {
	trimmed := strings.TrimLeft(line, " \t")
	end := strings.IndexAny(trimmed, " \t")
	if end <= 0 || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "@") {
		return 0, "", nil
	}
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(trimmed[end:]))
	if err != nil {
		return 0, "", nil
	}
	return len(line) - len(trimmed), trimmed[:end], key
}

func knownHostToken(host string) string {
	if host == "" || strings.ContainsAny(host, "#@,!?* \t\r\n") {
		return ""
	}
	if strings.HasPrefix(host, "|") {
		return host
	}
	return knownhosts.Normalize(host)
}

func knownHostMatches(token, address string) bool {
	host := knownhosts.Normalize(address)
	if !strings.HasPrefix(token, "|") {
		return token == host
	}
	parts := strings.Split(token, "|")
	if len(parts) != 4 || parts[1] != "1" {
		return false
	}
	salt, saltErr := base64.StdEncoding.DecodeString(parts[2])
	sum, hashErr := base64.StdEncoding.DecodeString(parts[3])
	if saltErr != nil || hashErr != nil {
		return false
	}
	mac := hmac.New(sha1.New, salt) // OpenSSH known_hosts hash format v1
	_, _ = mac.Write([]byte(host))
	return hmac.Equal(mac.Sum(nil), sum)
}

func knownHostAddress(token string, servers []SSHServer) string {
	if strings.HasPrefix(token, "|") {
		for _, server := range servers {
			if address := server.sshAddress(); knownHostMatches(token, address) {
				return address
			}
		}
		return "Hashed host"
	}
	if host, port, err := net.SplitHostPort(token); err == nil {
		return net.JoinHostPort(host, port)
	}
	return net.JoinHostPort(strings.Trim(token, "[]"), "22")
}

func listKnownSSHHosts(contents string, servers []SSHServer) []KnownSSHHost {
	entries := []KnownSSHHost{}
	seen := make(map[KnownSSHHost]bool)
	for _, line := range strings.SplitAfter(contents, "\n") {
		_, hosts, key := knownHostFields(line)
		if key == nil {
			continue
		}
		for _, host := range strings.Split(hosts, ",") {
			token := knownHostToken(host)
			if token == "" {
				continue
			}
			entry := KnownSSHHost{Token: token, sshHostTrust: sshHostTrust{
				Address: knownHostAddress(token, servers), KeyType: key.Type(),
				Fingerprint: ssh.FingerprintSHA256(key),
			}}
			if !seen[entry] {
				seen[entry] = true
				entries = append(entries, entry)
			}
		}
	}
	return entries
}

func (a *App) ListKnownSSHHosts() ([]KnownSSHHost, error) {
	dir, err := a.nativeKeyDirectory()
	if err != nil {
		return nil, err
	}
	knownHostsMu.Lock()
	data, err := os.ReadFile(filepath.Join(dir, "known_hosts"))
	knownHostsMu.Unlock()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	servers, err := loadServers()
	if err != nil {
		return nil, err
	}
	configHosts, _ := a.ListSSHConfigHosts()
	return listKnownSSHHosts(string(data), append(servers, configHosts...)), nil
}

func removeKnownSSHHost(path, token string) error {
	knownHostsMu.Lock()
	defer knownHostsMu.Unlock()
	token = knownHostToken(token)
	if token == "" {
		return errors.New("invalid known host")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var next strings.Builder
	changed := false
	for _, line := range strings.SplitAfter(string(data), "\n") {
		offset, hosts, key := knownHostFields(line)
		if key == nil {
			next.WriteString(line)
			continue
		}
		names := strings.Split(hosts, ",")
		keep := make([]string, 0, len(names))
		for _, host := range names {
			if knownHostToken(host) != token {
				keep = append(keep, host)
			}
		}
		if len(keep) == len(names) {
			next.WriteString(line)
			continue
		}
		changed = true
		if len(keep) > 0 {
			// Preserve the other names and the original whitespace, comment,
			// and line ending on shared lines.
			next.WriteString(line[:offset] + strings.Join(keep, ",") + line[offset+len(hosts):])
		}
	}
	if !changed {
		return errors.New("known host entry no longer exists")
	}
	return writeSSHKeyFile(path, []byte(next.String()), true)
}

func (a *App) RemoveKnownSSHHost(token string) error {
	dir, err := a.nativeKeyDirectory()
	if err != nil {
		return err
	}
	if err := removeKnownSSHHost(filepath.Join(dir, "known_hosts"), token); err != nil {
		return err
	}
	a.nativeSSH.forgetHost(token)
	a.forgetForwardHost(token)
	return nil
}
