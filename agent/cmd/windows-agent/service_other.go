//go:build !windows

package main

import (
	"context"
	"os"
)

func runService(run func(context.Context) error) error { return runConsole(run) }

func replaceConfiguration(source, target string) error     { return os.Rename(source, target) }
func startLocalSSH(_ string) (func(), <-chan error, error) { return func() {}, make(chan error), nil }
