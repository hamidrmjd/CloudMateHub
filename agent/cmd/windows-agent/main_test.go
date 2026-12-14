package main

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"github.com/shellhub-io/shellhub/pkg/api/client"
	"github.com/shellhub-io/shellhub/pkg/models"
	"golang.org/x/crypto/ssh"
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRelayTerminatesWhenEitherPeerDisconnects(t *testing.T) {
	for _, closeClient := range []bool{true, false} {
		incoming, client := net.Pipe()
		outgoing, target := net.Pipe()
		done := make(chan error, 1)
		go func() { done <- copyConnection(incoming, outgoing) }()
		transferred := make(chan struct{})
		go func() { defer close(transferred); _, _ = client.Write([]byte("output")) }()
		body := make([]byte, 6)
		_, err := io.ReadFull(target, body)
		require.NoError(t, err)
		require.Equal(t, "output", string(body))
		<-transferred
		if closeClient {
			client.Close()
		} else {
			target.Close()
		}
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("relay leaked after peer disconnect")
		}
		client.Close()
		target.Close()
	}
}

func TestInvalidEnrollmentConfigurationIsRejected(t *testing.T) {
	for _, address := range []string{"ftp://hub.example", "https://user:password@hub.example", "https://hub.example/?token=secret", "https://hub.example/#fragment"} {
		_, err := newAgent(configuration{Server: address})
		require.ErrorContains(t, err, "HTTP or HTTPS")
	}
	_, err := newAgent(configuration{Server: "https://hub.example"})
	require.ErrorContains(t, err, "identity")
}

func TestHubProofBindsKeyUserAndDevice(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	public, err := ssh.NewPublicKey(&key.PublicKey)
	require.NoError(t, err)
	data := []byte(`{"Username":"alice","Namespace":"windows-pc"}`)
	hash := sha256.Sum256(data)
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash[:])
	require.NoError(t, err)
	encoded := base64.StdEncoding.EncodeToString(signature)
	require.NoError(t, verifyHubProof(public, data, encoded))
	require.Error(t, verifyHubProof(public, []byte(`{"Username":"administrator","Namespace":"other-pc"}`), encoded))
	require.Error(t, verifyHubProof(public, data, "invalid-proof"))
}

func TestWindowsSSHRelayPreservesOutputAndExitStatus(t *testing.T) {
	for _, publicKey := range []bool{false, true} {
		t.Run(map[bool]string{false: "Windows password", true: "Hub ephemeral key"}[publicKey], func(t *testing.T) {
			testWindowsSSHRelay(t, publicKey)
		})
	}
}

type proofClient struct {
	client.Client
	key *rsa.PrivateKey
}

func (p proofClient) AuthPublicKey(req *models.PublicKeyAuthRequest, token string) (*models.PublicKeyAuthResponse, error) {
	signer, _ := ssh.NewSignerFromKey(p.key)
	if token != "owned-device-token" || req.Fingerprint != ssh.FingerprintLegacyMD5(signer.PublicKey()) || req.Data != `{"Username":"fixture-user","Namespace":"fixture-windows"}` {
		return nil, errors.New("incorrect device, identity or account")
	}
	digest := sha256.Sum256([]byte(req.Data))
	signed, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, digest[:])
	return &models.PublicKeyAuthResponse{Signature: base64.StdEncoding.EncodeToString(signed)}, err
}
func testWindowsSSHRelay(t *testing.T, publicKey bool) {
	key, err := rsa.GenerateKey(rand.Reader, 3072)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(key)
	require.NoError(t, err)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	backendDone := make(chan struct{})
	go func() {
		defer close(backendDone)
		raw, err := listener.Accept()
		if err != nil {
			return
		}
		config := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if string(p) != "fixture-password" {
				return nil, errors.New("denied")
			}
			return nil, nil
		}}
		config.PublicKeyCallback = func(meta ssh.ConnMetadata, offered ssh.PublicKey) (*ssh.Permissions, error) {
			if meta.User() != "fixture-user" || string(offered.Marshal()) != string(signer.PublicKey().Marshal()) {
				return nil, errors.New("wrong local device key")
			}
			return nil, nil
		}
		config.AddHostKey(signer)
		connection, channels, requests, err := ssh.NewServerConn(raw, config)
		if err != nil {
			return
		}
		defer connection.Close()
		go ssh.DiscardRequests(requests)
		for incoming := range channels {
			channel, requests, err := incoming.Accept()
			if err != nil {
				return
			}
			for request := range requests {
				if request.Type != "exec" {
					_ = request.Reply(true, nil)
					continue
				}
				_ = request.Reply(true, nil)
				_, _ = channel.Write([]byte("Windows output\r\n"))
				_, _ = channel.Stderr().Write([]byte("Windows error\r\n"))
				_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{7}))
				_ = channel.Close()
				break
			}
		}
	}()
	ephemeral, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	a := &agent{key: key, api: proofClient{key: ephemeral}, config: configuration{SSHPort: uint16(listener.Addr().(*net.TCPAddr).Port)}}
	frontend, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer frontend.Close()
	done := make(chan error, 1)
	go func() {
		incoming, err := frontend.Accept()
		if err != nil {
			done <- err
			return
		}
		done <- a.handleSSH(incoming, "owned-session", &models.DeviceAuthResponse{Name: "fixture-windows", Token: "owned-device-token"})
	}()
	client, err := net.DialTimeout("tcp", frontend.Addr().String(), time.Second)
	require.NoError(t, err)
	config := &ssh.ClientConfig{User: "fixture-user", Auth: []ssh.AuthMethod{ssh.Password("fixture-password")},
		HostKeyCallback: func(_ string, _ net.Addr, p ssh.PublicKey) error {
			if string(p.Marshal()) != string(signer.PublicKey().Marshal()) {
				return errors.New("wrong host key")
			}
			return nil
		}, Timeout: time.Second}
	if publicKey {
		ephemeralSigner, err := ssh.NewSignerFromKey(ephemeral)
		require.NoError(t, err)
		config.Auth = []ssh.AuthMethod{ssh.PublicKeys(ephemeralSigner)}
	}
	connection, channels, requests, err := ssh.NewClientConn(client, "fixture", config)
	require.NoError(t, err)
	sshClient := ssh.NewClient(connection, channels, requests)
	seat, err := sshClient.NewSession()
	require.NoError(t, err)
	var output, stderr bytes.Buffer
	seat.Stdout = &output
	seat.Stderr = &stderr
	err = seat.Run("fixture-command")
	var exit *ssh.ExitError
	require.ErrorAs(t, err, &exit)
	require.Equal(t, 7, exit.ExitStatus())
	require.Equal(t, "Windows output\r\n", output.String())
	require.Equal(t, "Windows error\r\n", stderr.String())
	seat.Close()
	sshClient.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("SSH relay leaked")
	}
	select {
	case <-backendDone:
	case <-time.After(time.Second):
		t.Fatal("Windows backend leaked")
	}
}
