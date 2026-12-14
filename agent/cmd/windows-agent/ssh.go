package main

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/shellhub-io/shellhub/pkg/models"
	"golang.org/x/crypto/ssh"
)

// handleSSH verifies the Hub's ephemeral key using the existing agent proof
// protocol. Windows OpenSSH then checks the target Windows account and creates
// its session. No local Windows login happens before the incoming key proof.
func (a *agent) handleSSH(stream io.ReadWriteCloser, id string, auth *models.DeviceAuthResponse) error {
	defer stream.Close()
	incoming, ok := stream.(net.Conn)
	if !ok {
		return errors.New("SSH tunnel does not expose a connection")
	}
	if id == "" {
		return errors.New("session ID is required")
	}
	if _, loaded := a.sessions.LoadOrStore(id, incoming); loaded {
		return errors.New("duplicate session ID")
	}
	defer a.sessions.Delete(id)
	signer, err := ssh.NewSignerFromKey(a.key)
	if err != nil {
		return err
	}
	var local *ssh.Client
	defer func() {
		if local != nil {
			_ = local.Close()
		}
	}()
	server := &ssh.ServerConfig{
		MaxAuthTries: 3,
		PublicKeyCallback: func(metadata ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			data, err := json.Marshal(struct {
				Username  string
				Namespace string
			}{metadata.User(), auth.Name})
			if err != nil {
				return nil, err
			}
			response, err := a.api.AuthPublicKey(&models.PublicKeyAuthRequest{Fingerprint: ssh.FingerprintLegacyMD5(key), Data: string(data)}, auth.Token)
			if err != nil {
				return nil, errors.New("Hub did not authorize this SSH identity")
			}
			if err := verifyHubProof(key, data, response.Signature); err != nil {
				return nil, err
			}
			return &ssh.Permissions{Extensions: map[string]string{"hub-identity": "verified"}}, nil
		},
		PasswordCallback: func(metadata ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			connection, err := a.dialWindows(metadata.User(), ssh.Password(string(password)), signer)
			if err != nil {
				return nil, errors.New("Windows account authentication failed")
			}
			if local != nil {
				_ = local.Close()
			}
			local = connection
			return &ssh.Permissions{}, nil
		},
	}
	server.AddHostKey(signer)
	_ = incoming.SetDeadline(time.Now().Add(45 * time.Second))
	connection, channels, requests, err := ssh.NewServerConn(incoming, server)
	if err != nil {
		return errors.New("incoming SSH authentication failed")
	}
	defer connection.Close()
	_ = incoming.SetDeadline(time.Time{})
	if local == nil {
		local, err = a.dialWindows(connection.User(), ssh.PublicKeys(signer), signer)
		if err != nil {
			return errors.New("Windows account does not permit the requested SSH login")
		}
	}
	go ssh.DiscardRequests(requests)
	go func() { _ = connection.Wait(); _ = local.Close() }()
	var seats sync.WaitGroup
	for channel := range channels {
		if channel.ChannelType() != "session" {
			_ = channel.Reject(ssh.Prohibited, "only session channels are supported")
			continue
		}
		target, targetRequests, err := local.OpenChannel("session", channel.ExtraData())
		if err != nil {
			_ = channel.Reject(ssh.ConnectionFailed, "Windows session could not be opened")
			continue
		}
		source, sourceRequests, err := channel.Accept()
		if err != nil {
			_ = target.Close()
			continue
		}
		seats.Add(1)
		go func() {
			defer seats.Done()
			defer source.Close()
			defer target.Close()
			go forwardSSHRequests(sourceRequests, target)
			go forwardSSHRequests(targetRequests, source)
			copied := make(chan struct{}, 2)
			stderrDone := make(chan struct{})
			go func() { defer close(stderrDone); _, _ = io.Copy(source.Stderr(), target.Stderr()) }()
			go func() { _, _ = io.Copy(target, source); _ = target.CloseWrite(); copied <- struct{}{} }()
			go func() {
				_, _ = io.Copy(source, target)
				// SSH EOF covers both ordinary and extended data. Flush stderr
				// before forwarding EOF so the Hub recorder cannot lose it.
				<-stderrDone
				_ = source.CloseWrite()
				copied <- struct{}{}
			}()
			<-copied
			<-copied
		}()
	}
	seats.Wait()
	return nil
}

func (a *agent) dialWindows(username string, method ssh.AuthMethod, signer ssh.Signer) (*ssh.Client, error) {
	return ssh.Dial("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(a.config.SSHPort)), &ssh.ClientConfig{
		User: username, Auth: []ssh.AuthMethod{method}, Timeout: 15 * time.Second,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if string(key.Marshal()) != string(signer.PublicKey().Marshal()) {
				return errors.New("local Windows SSH host key changed")
			}
			return nil
		},
	})
}

func verifyHubProof(key ssh.PublicKey, data []byte, encoded string) error {
	cryptoKey, ok := key.(ssh.CryptoPublicKey)
	if !ok {
		return errors.New("unsupported Hub key")
	}
	public, ok := cryptoKey.CryptoPublicKey().(*rsa.PublicKey)
	if !ok {
		return errors.New("Hub session key must be RSA")
	}
	signature, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return errors.New("invalid Hub proof")
	}
	digest := sha256.Sum256(data)
	return rsa.VerifyPKCS1v15(public, crypto.SHA256, digest[:], signature)
}

func forwardSSHRequests(requests <-chan *ssh.Request, target ssh.Channel) {
	for request := range requests {
		ok, err := target.SendRequest(request.Type, request.WantReply, request.Payload)
		if request.WantReply {
			_ = request.Reply(ok && err == nil, nil)
		}
	}
}
