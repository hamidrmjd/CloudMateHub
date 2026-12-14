// Windows agent uses the existing device enrollment and outbound V2 tunnel.
// Local Windows OpenSSH performs account authentication and shell handling.
package main

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/shellhub-io/shellhub/agent/pkg/tunnel"
	"github.com/shellhub-io/shellhub/pkg/api/client"
	"github.com/shellhub-io/shellhub/pkg/models"
	"golang.org/x/crypto/ssh"
)

var version = "0.31.0-windows.1"

type configuration struct {
	Server          string `json:"server"`
	Tenant          string `json:"tenant"`
	ProvisioningKey string `json:"provisioning_key"`
	Identity        string `json:"identity"`
	Hostname        string `json:"hostname"`
	PrivateKey      string `json:"private_key"`
	SSHPort         uint16 `json:"ssh_port"`
	RDPPort         uint16 `json:"rdp_port"`
	SSHConfig       string `json:"ssh_config"`
}

type agent struct {
	config   configuration
	api      client.Client
	key      *rsa.PrivateKey
	sessions sync.Map
}

func main() {
	path := flag.String("config", `C:\ProgramData\VeraHub\agent.json`, "Agent configuration file")
	pair := flag.Bool("pair", false, "Pair this Windows device with a Hub workspace")
	flag.Parse()
	run := func(ctx context.Context) error {
		raw, err := os.ReadFile(*path)
		if err != nil {
			return errors.New("cannot read agent configuration")
		}
		var config configuration
		if err := json.Unmarshal(raw, &config); err != nil {
			return errors.New("invalid agent configuration")
		}
		a, err := newAgent(config)
		if err != nil {
			return err
		}
		if *pair {
			return a.pair(ctx, *path)
		}
		if a.config.Tenant == "" && a.config.ProvisioningKey == "" {
			return errors.New("device is not paired")
		}
		stopSSH, sshExited, err := startLocalSSH(a.config.SSHConfig)
		if err != nil {
			return err
		}
		defer stopSSH()
		connectionContext, disconnect := context.WithCancel(ctx)
		defer disconnect()
		finished := make(chan error, 1)
		go func() { finished <- a.run(connectionContext) }()
		select {
		case err := <-finished:
			return err
		case <-sshExited:
			disconnect()
			<-finished
			if ctx.Err() != nil {
				return nil
			}
			return errors.New("local Windows SSH service stopped")
		}
	}
	if err := runService(run); err != nil {
		log.Fatal(err)
	}
}

func newAgent(config configuration) (*agent, error) {
	address, err := url.Parse(config.Server)
	if err != nil || (address.Scheme != "https" && address.Scheme != "http") || address.Hostname() == "" || address.User != nil || address.RawQuery != "" || address.Fragment != "" {
		return nil, errors.New("agent requires an HTTP or HTTPS Hub URL")
	}

	if config.Identity == "" || config.PrivateKey == "" {
		return nil, errors.New("persistent device identity and key are required")
	}
	if config.SSHPort == 0 {
		config.SSHPort = 22220
	}
	if config.RDPPort == 0 {
		config.RDPPort = 3389
	}
	raw, err := os.ReadFile(config.PrivateKey)
	if err != nil {
		return nil, errors.New("cannot read the device host key")
	}
	parsed, err := ssh.ParseRawPrivateKey(raw)
	if err != nil {
		return nil, errors.New("invalid device host key")
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok || key.N.BitLen() < 3072 {
		return nil, errors.New("a persistent RSA host key of at least 3072 bits is required")
	}
	api, err := client.NewClient(strings.TrimRight(config.Server, "/"), client.WithVersion(version))
	if err != nil {
		return nil, err
	}
	return &agent{config: config, api: api, key: key}, nil
}

func (a *agent) authorize(ctx context.Context) (*models.DeviceAuthResponse, error) {
	public := x509.MarshalPKCS1PublicKey(&a.key.PublicKey)
	return a.api.AuthDevice(ctx, &models.DeviceAuthRequest{
		DeviceAuth: &models.DeviceAuth{Hostname: a.config.Hostname, Identity: &models.DeviceIdentity{MAC: a.config.Identity}, TenantID: a.config.Tenant,
			ProvisioningKey: a.config.ProvisioningKey, PublicKey: string(pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: public}))},
		Info: &models.DeviceInfo{ID: "windows", PrettyName: "Microsoft Windows", Version: version, Platform: "windows", Arch: "amd64"},
	}, a.key)
}

func (a *agent) run(ctx context.Context) error {
	for ctx.Err() == nil {
		auth, err := a.authorize(ctx)
		if errors.Is(err, client.ErrUnauthorized) {
			return errors.New("device authorization revoked; operator enrollment is required")
		}
		if err == nil && (auth.Status == models.DeviceStatusAccepted || auth.Status == models.DeviceStatusUnused) {
			err = a.connect(ctx, auth)
		}
		if err != nil {
			log.Print("Hub connection unavailable; retrying")
		} else {
			log.Print("Waiting for device approval")
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(5 * time.Second):
		}
	}
	return nil
}

func (a *agent) connect(parent context.Context, auth *models.DeviceAuthResponse) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	listener, err := a.api.NewReverseListenerV2(ctx, auth.Token, "/agent/connection", client.NewReverseV2ConfigFromMap(auth.Config))
	if err != nil {
		return err
	}
	defer listener.Close()
	defer a.closeSessions()
	go func() { <-ctx.Done(); _ = listener.Close(); a.closeSessions() }()
	// Reauthorize periodically so removed/rejected devices lose their tunnel.
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				current, err := a.authorize(ctx)
				if err != nil || current.UID != auth.UID || current.Status != models.DeviceStatusAccepted && current.Status != models.DeviceStatusUnused {
					cancel()
					return
				}
			}
		}
	}()
	transport := tunnel.NewTunnelV2(a.api)
	transport.Handle("/ssh/open/1.0.0", func(ctx tunnel.Context, stream io.ReadWriteCloser) error {
		headers, err := ctx.Headers()
		if err != nil {
			return err
		}
		return a.handleSSH(stream, headers["id"], auth)
	})
	transport.Handle("/ssh/close/1.0.0", func(ctx tunnel.Context, stream io.ReadWriteCloser) error {
		defer stream.Close()
		headers, err := ctx.Headers()
		if err != nil {
			return err
		}
		if conn, ok := a.sessions.Load(headers["id"]); ok {
			_ = conn.(net.Conn).Close()
		}
		return nil
	})
	// This existing broker protocol is restricted to this machine's RDP endpoint.
	// It cannot be used to scan or access other devices on a customer network.
	transport.Handle("/http/proxy/1.0.0", func(ctx tunnel.Context, stream io.ReadWriteCloser) error {
		defer stream.Close()
		headers, err := ctx.Headers()
		if err != nil {
			return err
		}
		host := headers["host"]
		if host != "127.0.0.1" && host != "localhost" && host != "::1" {
			return ctx.Error(errors.New("destination is not permitted"))
		}
		if headers["port"] != fmt.Sprint(a.config.RDPPort) {
			return ctx.Error(errors.New("destination is not permitted"))
		}
		local, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(a.config.RDPPort)), 5*time.Second)
		if err != nil {
			return ctx.Error(errors.New("local desktop service is unavailable"))
		}
		defer local.Close()
		if err := ctx.Status("ok"); err != nil {
			return err
		}
		return copyConnection(stream, local)
	})
	log.Print("Outbound Hub connection established")
	return transport.Listen(ctx, listener)
}

func copyConnection(stream io.ReadWriteCloser, local net.Conn) error {
	done := make(chan error, 2)
	go func() { _, err := io.Copy(local, stream); done <- err }()
	go func() { _, err := io.Copy(stream, local); done <- err }()
	err := <-done
	_ = stream.Close()
	_ = local.Close()
	<-done
	return err
}

func (a *agent) closeSessions() {
	a.sessions.Range(func(_, value any) bool { _ = value.(net.Conn).Close(); return true })
}

func runConsole(run func(context.Context) error) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	return run(ctx)
}

// pair uses the same approval workflow as the Linux agent. The installer runs
// this interactively before handing the persistent connection to Windows SCM.
func (a *agent) pair(ctx context.Context, path string) error {
	public := pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&a.key.PublicKey)})
	result, err := a.api.CreateDevicePairing(&models.DevicePairingRequest{
		Hostname: a.config.Hostname, Identity: &models.DeviceIdentity{MAC: a.config.Identity},
		Info: &models.DeviceInfo{ID: "windows", PrettyName: "Microsoft Windows", Version: version, Platform: "windows", Arch: "amd64"}, PublicKey: string(public),
	})
	if err != nil {
		return errors.New("cannot start Hub device pairing")
	}
	tenant := result.TenantID
	if tenant == "" {
		fmt.Printf("Approve this Windows device at %s/accept-device?code=%s\n", a.config.Server, url.PathEscape(result.Code))
		deadline := time.NewTimer(time.Duration(result.ExpiresIn) * time.Second)
		defer deadline.Stop()
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for tenant == "" {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-deadline.C:
				return errors.New("device pairing expired; rerun the installer")
			case <-ticker.C:
				status, err := a.api.GetDevicePairingStatus(result.Code)
				if err != nil {
					return errors.New("cannot check device pairing")
				}
				if status.Status == models.DeviceStatusRejected {
					return errors.New("device pairing rejected")
				}
				if status.Status == models.DeviceStatusAccepted {
					tenant = status.TenantID
				}
			}
		}
	}
	a.config.Tenant = tenant
	raw, err := json.MarshalIndent(a.config, "", "  ")
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), "agent-config-*.pending")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	if _, err := temporary.Write(raw); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	// Windows does not atomically replace an existing file with os.Rename.
	// Replace the protected file without exposing a partial configuration.
	return replaceConfiguration(temporary.Name(), path)
}
