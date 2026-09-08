package main

import (
	"errors"
	"io"
	"os"
	"strings"
)

// Never include paths, file contents, or underlying OS diagnostics in errors.
func readRecoveryFile(path string) (string, error) {
	return readSecretFile(path)
}

func readSecretFile(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("secret input must be a readable regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", errors.New("cannot open secret input")
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("secret input must be a regular file")
	}
	const limit = 16 * 1024
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return "", errors.New("cannot read secret input")
	}
	if len(data) > limit {
		return "", errors.New("secret input exceeds 16 KiB")
	}
	// Strip a text file's final newline, not spaces that may be part of a
	// passphrase. The server owns phrase normalization and validation.
	value := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if strings.TrimSpace(value) == "" {
		return "", errors.New("secret input is empty")
	}
	return value, nil
}
