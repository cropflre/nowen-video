//go:build !windows

package main

import "os/exec"

func openPlaylistFile(name string) error {
	return exec.Command("xdg-open", name).Run()
}
