//go:build !windows && !linux

package main

import (
	"errors"
	"os/exec"
)

// Unsupported target: never fall back to plaintext state.
// Never silently fall back to a plaintext credential file.
func protectSecret([]byte) ([]byte, error) {
	return nil, errors.New("cofre Linux ainda nao implementado; use a versao Windows nesta etapa")
}
func unprotectSecret([]byte) ([]byte, error) { return nil, errVault }
func securePath(string, bool) error          { return errors.New("cofre Linux ainda nao implementado") }
func prepareChild(*exec.Cmd)                 {}
func ownChild(int) (func(), error)           { return func() {}, nil }
