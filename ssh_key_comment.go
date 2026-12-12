package main

import (
	"bytes"
	"encoding/pem"
	"strings"

	"golang.org/x/crypto/ssh"
)

// x/crypto/ssh validates the private key but discards its comment. Read the
// comment from the same, already validated OpenSSH container during import.
// Encrypted keys would need the OpenSSH KDF reimplemented here, so they keep
// the default comment instead.
func openSSHKeyComment(data []byte) string {
	const magic = "openssh-key-v1\x00"
	pemBlock, _ := pem.Decode(data)
	if pemBlock == nil || pemBlock.Type != "OPENSSH PRIVATE KEY" {
		return ""
	}
	body, ok := bytes.CutPrefix(pemBlock.Bytes, []byte(magic))
	if !ok {
		return ""
	}
	var envelope struct {
		Cipher, KDF, Options string
		Count                uint32
		Public, Private      []byte
		Rest                 []byte `ssh:"rest"`
	}
	if err := ssh.Unmarshal(body, &envelope); err != nil || envelope.Count != 1 {
		return ""
	}
	if envelope.Cipher != "none" {
		return ""
	}
	private := envelope.Private
	var payload struct {
		Check, CheckAgain uint32
		Type              string
		Fields            []byte `ssh:"rest"`
	}
	if err := ssh.Unmarshal(private, &payload); err != nil || payload.Check != payload.CheckAgain {
		return ""
	}
	var fields int
	switch payload.Type {
	case ssh.KeyAlgoRSA:
		fields = 6
	case ssh.KeyAlgoED25519, ssh.KeyAlgoMLDSA44Ed25519:
		fields = 2
	case ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521:
		fields = 3
	default:
		return ""
	}
	// All supported key fields are SSH strings or mpints, both length-prefixed.
	for range fields {
		var field struct {
			Value []byte
			Rest  []byte `ssh:"rest"`
		}
		if err := ssh.Unmarshal(payload.Fields, &field); err != nil {
			return ""
		}
		payload.Fields = field.Rest
	}
	var comment struct {
		Value string
		Rest  []byte `ssh:"rest"`
	}
	if err := ssh.Unmarshal(payload.Fields, &comment); err != nil {
		return ""
	}
	// An authorized_keys comment must occupy a single line.
	return strings.NewReplacer("\r", " ", "\n", " ", "\x00", " ").Replace(comment.Value)
}
