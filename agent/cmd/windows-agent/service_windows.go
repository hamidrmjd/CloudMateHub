package main

import (
	"context"
	"errors"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

type service struct{ run func(context.Context) error }

func (s service) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.run(ctx) }()
	current := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	status <- current
	for {
		select {
		case err := <-done:
			if err != nil {
				log.Print(err)
				return true, 1
			}
			return false, 0
		case request := <-requests:
			switch request.Cmd {
			case svc.Interrogate:
				status <- current
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				cancel()
				<-done
				return false, 0
			}
		}
	}
}

func runService(run func(context.Context) error) error {
	active, err := svc.IsWindowsService()
	if err != nil {
		return err
	}
	if active {
		return svc.Run("VeraHubAgent", service{run: run})
	}
	return runConsole(run)
}

func replaceConfiguration(source, target string) error {
	from, err := windows.UTF16PtrFromString(source)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

func startLocalSSH(config string) (func(), <-chan error, error) {
	if config == "" {
		return nil, nil, errors.New("local SSH configuration is missing")
	}
	binary := filepath.Join(os.Getenv("WINDIR"), "System32", "OpenSSH", "sshd.exe")
	command := exec.Command(binary, "-D", "-e", "-f", config)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := command.Start(); err != nil {
		return nil, nil, errors.New("cannot start the local Windows SSH service")
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	select {
	case <-done:
		return nil, nil, errors.New("local Windows SSH service exited during startup")
	case <-time.After(time.Second):
	}
	return func() { _ = command.Process.Kill() }, done, nil
}
