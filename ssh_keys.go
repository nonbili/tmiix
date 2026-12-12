package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/crypto/ssh"
)

const maxSSHKeySize = 1 << 20

type SSHKeyInfo struct {
	Name         string `json:"name"`
	IdentityFile string `json:"identityFile"`
	KeyType      string `json:"keyType"`
	Fingerprint  string `json:"fingerprint"`
	Comment      string `json:"comment"`
	Encrypted    bool   `json:"encrypted"`
	// BiometricUnlock means the passphrase is in the key vault.
	BiometricUnlock bool     `json:"biometricUnlock"`
	ReferencedBy    []string `json:"referencedBy"`
}

var sshKeyNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
var sshKeysMu sync.Mutex

func validateSSHKeyName(name string) error {
	lower := strings.ToLower(name)
	if !sshKeyNamePattern.MatchString(name) || strings.HasSuffix(lower, ".pub") ||
		lower == "config" || strings.HasPrefix(lower, "known_hosts") || strings.HasPrefix(lower, "authorized_keys") ||
		lower == "none" || lower == "rc" || lower == "environment" {
		return errors.New("choose a key name of 1–64 letters, digits, dots, underscores or hyphens, starting with a letter or digit and excluding reserved SSH filenames")
	}
	return nil
}

func (a *App) nativeKeyDirectory() (string, error) {
	if !a.IsNativeSSH() {
		return "", errors.New("SSH key management requires the native backend")
	}
	return sshDirectory()
}

func readSSHKeyFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSSHKeySize {
		return nil, errors.New("SSH key file must be a regular file no larger than 1 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxSSHKeySize+1))
	if len(data) > maxSSHKeySize {
		return nil, errors.New("SSH key file is larger than 1 MiB")
	}
	return data, err
}

func createSSHKey(passphrase string) ([]byte, ssh.PublicKey, error) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	var block *pem.Block
	comment := "tmiix@" + runtime.GOOS
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(private, comment)
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(private, comment, []byte(passphrase))
	}
	if err != nil {
		return nil, nil, err
	}
	key, err := ssh.NewPublicKey(public)
	return pem.EncodeToMemory(block), key, err
}

func parseImportedSSHKey(data []byte, unlock func() (string, error)) (ssh.PublicKey, string, error) {
	if len(data) > maxSSHKeySize {
		return nil, "", errors.New("SSH key is larger than 1 MiB")
	}
	var passphrase string
	signer, err := ssh.ParsePrivateKey(data)
	var encrypted *ssh.PassphraseMissingError
	if errors.As(err, &encrypted) {
		var promptErr error
		passphrase, promptErr = unlock()
		if promptErr != nil {
			return nil, "", promptErr
		}
		signer, err = ssh.ParsePrivateKeyWithPassphrase(data, []byte(passphrase))
		if err != nil {
			return nil, "", fmt.Errorf("could not decrypt the SSH private key: %w", err)
		}
	}
	if err != nil {
		return nil, "", fmt.Errorf("expected an OpenSSH or PEM private key: %w", err)
	}
	return signer.PublicKey(), openSSHKeyComment(data), nil
}

func readSSHKeyInfo(dir, name string) (SSHKeyInfo, ssh.PublicKey, error) {
	info := SSHKeyInfo{Name: name, IdentityFile: filepath.Join(dir, name), ReferencedBy: []string{}}
	if err := validateSSHKeyName(name); err != nil {
		return info, nil, err
	}
	stat, err := os.Lstat(info.IdentityFile)
	if err != nil {
		return info, nil, err
	}
	if !stat.Mode().IsRegular() {
		return info, nil, errors.New("SSH private key must be a regular file")
	}
	data, err := readSSHKeyFile(info.IdentityFile)
	if err != nil {
		return info, nil, err
	}
	var key ssh.PublicKey
	signer, err := ssh.ParsePrivateKey(data)
	var encrypted *ssh.PassphraseMissingError
	if errors.As(err, &encrypted) {
		info.Encrypted, key = true, encrypted.PublicKey
	} else if err != nil {
		return info, nil, err
	} else {
		key = signer.PublicKey()
	}
	if pubData, err := readSSHKeyFile(info.IdentityFile + ".pub"); err == nil {
		pub, comment, _, _, err := ssh.ParseAuthorizedKey(pubData)
		if err == nil && (key == nil || ssh.FingerprintSHA256(key) == ssh.FingerprintSHA256(pub)) {
			key, info.Comment = pub, comment
		}
	}
	if key != nil {
		info.KeyType, info.Fingerprint = key.Type(), ssh.FingerprintSHA256(key)
	}
	return info, key, nil
}

// sshKeyNames lists the private keys in dir.
func sshKeyNames(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, entry := range entries {
		if !entry.Type().IsRegular() || validateSSHKeyName(entry.Name()) != nil {
			continue
		}
		if _, _, err := readSSHKeyInfo(dir, entry.Name()); err == nil {
			names = append(names, entry.Name())
		}
	}
	return names
}

func isSSHPrivateKey(data []byte) bool {
	_, err := ssh.ParsePrivateKey(data)
	var encrypted *ssh.PassphraseMissingError
	return err == nil || errors.As(err, &encrypted)
}

// defaultSSHKeyNames are tried in this order when a server has no key selected.
var defaultSSHKeyNames = []string{"id_ed25519", "id_ecdsa", "id_rsa", "id_mldsa44_ed25519"}

// onlyDefaultSSHKey returns the key that servers without a selected key depend
// on: the only one with a default name or, if there is none, the only key. It
// returns "" if there are several to choose from.
func onlyDefaultSSHKey(dir string) string {
	var found []string
	for _, name := range defaultSSHKeyNames {
		// Readable keys only, as in SSH keys. This follows links, which users
		// of the desktop app may have.
		if data, err := readSSHKeyFile(filepath.Join(dir, name)); err == nil && isSSHPrivateKey(data) {
			found = append(found, name)
		}
	}
	if len(found) == 0 {
		found = sshKeyNames(dir)
	}
	if len(found) != 1 {
		return ""
	}
	return filepath.Join(dir, found[0])
}

func (a *App) ListSSHKeys() ([]SSHKeyInfo, error) {
	dir, err := a.nativeKeyDirectory()
	if err != nil {
		return nil, err
	}
	sshKeysMu.Lock()
	defer sshKeysMu.Unlock()
	keys := []SSHKeyInfo{}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return keys, nil
	}
	if err != nil {
		return nil, err
	}
	servers, err := loadServers()
	if err != nil {
		return nil, err
	}
	configServers, _ := a.ListSSHConfigHosts()
	servers = append(servers, configServers...)
	defaultKey := onlyDefaultSSHKey(dir)
	for _, entry := range entries {
		if !entry.Type().IsRegular() || validateSSHKeyName(entry.Name()) != nil {
			continue
		}
		info, _, err := readSSHKeyInfo(dir, entry.Name())
		if err != nil {
			continue
		}
		for _, server := range servers {
			path := defaultKey
			if server.IdentityFile != "" {
				path = filepath.Clean(identityPath(server.IdentityFile, dir))
			}
			if path == info.IdentityFile {
				info.ReferencedBy = append(info.ReferencedBy, server.Name)
			}
		}
		sort.Strings(info.ReferencedBy)
		info.BiometricUnlock = a.vault != nil && a.vault.has(info.IdentityFile)
		keys = append(keys, info)
	}
	return keys, nil
}

func marshalSSHPublicKey(key ssh.PublicKey, comment string) string {
	out := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	if comment != "" {
		out += " " + comment
	}
	return out + "\n"
}

func storeSSHKey(dir, name string, data []byte, key ssh.PublicKey, comment string, replace bool) error {
	if err := validateSSHKeyName(name); err != nil {
		return err
	}
	sshKeysMu.Lock()
	defer sshKeysMu.Unlock()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	var oldPublic []byte
	for _, target := range []string{path, path + ".pub"} {
		stat, err := os.Lstat(target)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !replace {
			return fmt.Errorf("SSH key %q already exists", name)
		}
		if !stat.Mode().IsRegular() {
			return fmt.Errorf("cannot replace %q: it is not a regular file", target)
		}
		if target == path {
			if _, _, err := readSSHKeyInfo(dir, name); err != nil {
				return fmt.Errorf("cannot replace %q: it is not an SSH private key", name)
			}
		} else {
			oldPublic, err = readSSHKeyFile(target)
			if err != nil {
				return err
			}
			if _, _, _, _, err := ssh.ParseAuthorizedKey(oldPublic); err != nil {
				return fmt.Errorf("cannot replace %q: it is not an SSH public key", target)
			}
		}
	}
	if comment == "" {
		comment = "tmiix@" + runtime.GOOS
	}
	public := marshalSSHPublicKey(key, comment)
	if err := writeSSHKeyFile(path+".pub", []byte(public), replace); err != nil {
		return err
	}
	if err := writeSSHKeyFile(path, data, replace); err != nil {
		if oldPublic == nil {
			return errors.Join(err, os.Remove(path+".pub"))
		}
		return errors.Join(err, writeSSHKeyFile(path+".pub", oldPublic, true))
	}
	return nil
}

func writeSSHKeyFile(path string, data []byte, replace bool) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".tmiix-key-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if !replace {
		// Android disallows hard links in the app sandbox. Reserve the
		// destination exclusively before publishing the staged contents.
		reservation, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		if err := reservation.Close(); err != nil {
			return errors.Join(err, os.Remove(path))
		}
		if err := os.Rename(file.Name(), path); err != nil {
			return errors.Join(err, os.Remove(path))
		}
		return nil
	}
	return os.Rename(file.Name(), path)
}

func (a *App) CreateSSHKey(name, passphrase string, replace bool) error {
	dir, err := a.nativeKeyDirectory()
	if err != nil {
		return err
	}
	if err := validateSSHKeyName(name); err != nil {
		return err
	}
	data, key, err := createSSHKey(passphrase)
	if err != nil {
		return err
	}
	if err := storeSSHKey(dir, name, data, key, "", replace); err != nil {
		return err
	}
	a.forgetKeyPassphrase(filepath.Join(dir, name))
	return nil
}

func (a *App) importSSHKey(ctx context.Context, dir, name string, data []byte, replace bool) error {
	if err := validateSSHKeyName(name); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	key, comment, err := parseImportedSSHKey(data, func() (string, error) {
		return a.passphrases.requestNative(ctx, "import-key", name)
	})
	if err != nil {
		return err
	}
	// The app may have locked while a file picker or passphrase prompt was open.
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := storeSSHKey(dir, name, data, key, comment, replace); err != nil {
		return err
	}
	a.forgetKeyPassphrase(filepath.Join(dir, name))
	return nil
}

func (a *App) ImportSSHKeyText(name, text string, replace bool) error {
	ctx := a.sshContext()
	dir, err := a.nativeKeyDirectory()
	if err != nil {
		return err
	}
	return a.importSSHKey(ctx, dir, name, []byte(strings.TrimSpace(text)+"\n"), replace)
}

func (a *App) ImportSSHKeyFile(name string, replace bool) (bool, error) {
	ctx := a.sshContext()
	dir, err := a.nativeKeyDirectory()
	if err != nil {
		return false, err
	}
	if err := validateSSHKeyName(name); err != nil {
		return false, err
	}
	path, err := application.Get().Dialog.OpenFile().SetTitle("Import SSH private key").PromptForSingleSelection()
	if err != nil || path == "" {
		return false, err
	}
	data, readErr := readSSHKeyFile(path)
	if err := errors.Join(readErr, cleanupPickedSSHKey(path)); err != nil {
		return false, err
	}
	return true, a.importSSHKey(ctx, dir, name, data, replace)
}

func (a *App) DeleteSSHKey(name string) error {
	dir, err := a.nativeKeyDirectory()
	if err != nil {
		return err
	}
	sshKeysMu.Lock()
	defer sshKeysMu.Unlock()
	info, _, err := readSSHKeyInfo(dir, name)
	if err != nil {
		return err
	}
	if err := os.Remove(info.IdentityFile); err != nil {
		return err
	}
	a.forgetKeyPassphrase(info.IdentityFile)
	err = os.Remove(info.IdentityFile + ".pub")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (a *App) ExportSSHPublicKey(name string) (string, error) {
	dir, err := a.nativeKeyDirectory()
	if err != nil {
		return "", err
	}
	sshKeysMu.Lock()
	defer sshKeysMu.Unlock()
	info, key, err := readSSHKeyInfo(dir, name)
	if err != nil {
		return "", err
	}
	if key == nil {
		return "", errors.New("public key unavailable; import the private key to derive its public key")
	}
	return marshalSSHPublicKey(key, info.Comment), nil
}

func (a *App) ShareSSHPublicKey(name string) error {
	line, err := a.ExportSSHPublicKey(name)
	if err != nil {
		return err
	}
	return shareSSHKey(line)
}
