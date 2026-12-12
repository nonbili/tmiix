package main

import (
	"crypto/x509"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/crypto/ssh"
)

// sshUserError replaces the text of a technical error with one that tells the
// user what to do.
type sshUserError struct {
	message string
	cause   error
}

func (e *sshUserError) Error() string { return e.message }
func (e *sshUserError) Unwrap() error { return e.cause }

func sshDialError(address string, err error) error {
	host, port, splitErr := net.SplitHostPort(address)
	if splitErr != nil {
		return err
	}
	message := ""
	var dnsErr *net.DNSError
	var netErr net.Error
	switch {
	case errors.As(err, &dnsErr) && dnsErr.IsNotFound:
		message = fmt.Sprintf("Can't find %s. Check the host name, and your VPN if the server needs one.", host)
	case errors.Is(err, syscall.ECONNREFUSED):
		message = fmt.Sprintf("%s refused the connection on port %s. Check the port, and that its SSH server is running.", host, port)
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		message = fmt.Sprintf("Can't reach %s. Check your network, and your VPN if the server needs one.", host)
	case errors.As(err, &netErr) && netErr.Timeout():
		message = fmt.Sprintf("%s did not respond. Check that it is online, and your VPN if it needs one.", host)
	default:
		return err
	}
	return &sshUserError{message, err}
}

func sshIdentityError(path string, err error) error {
	name := filepath.Base(path)
	var locked *ssh.PassphraseMissingError
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return &sshUserError{fmt.Sprintf("SSH key %q no longer exists. Edit the server and choose another key.", name), err}
	case errors.Is(err, x509.IncorrectPasswordError):
		return &sshUserError{fmt.Sprintf("Wrong passphrase for SSH key %q.", name), err}
	case errors.As(err, &locked):
		return &sshUserError{fmt.Sprintf("SSH key %q needs its passphrase.", name), err}
	}
	return fmt.Errorf("load SSH identity %s: %w", path, err)
}

// sshOfferedKey is a key that the server was offered and did not accept.
type sshOfferedKey struct{ name, keyType string }

func sshAuthError(server, username, dir string, auth *ssh.ClientAuthContext, offered []sshOfferedKey) error {
	var message string
	switch {
	case len(auth.PartialSuccessMethods) > 0:
		// Servers can ask for a second factor once the key is accepted.
		message = fmt.Sprintf("%s accepted your SSH key but also requires another login step (%s), which Tmiix does not support.", server, strings.Join(auth.AllowedMethods, " or "))
	case !slices.Contains(auth.AllowedMethods, "publickey"):
		message = fmt.Sprintf("%s does not allow logging in with an SSH key. It offers: %s.", server, strings.Join(auth.AllowedMethods, ", "))
	case len(offered) == 0 && len(sshKeyNames(dir)) == 0:
		message = fmt.Sprintf("%s needs an SSH key. Add one in SSH keys.", server)
	case len(offered) == 0:
		message = fmt.Sprintf("No SSH key selected for %s. Edit the server and choose one.", server)
	default:
		var names []string
		newType := false
		for _, key := range offered {
			names = append(names, key.name)
			newType = newType || key.keyType == ssh.KeyAlgoMLDSA44Ed25519
		}
		message = fmt.Sprintf("%s did not accept %s for user %s. Check the username, and that the public key is in ~/.ssh/authorized_keys on the server.", server, strings.Join(names, " or "), username)
		if newType {
			message += " The server may also not allow " + ssh.KeyAlgoMLDSA44Ed25519 + " keys yet."
		}
	}
	return &sshUserError{message: message}
}
