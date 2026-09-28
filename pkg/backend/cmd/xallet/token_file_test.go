package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTokenFileOverridesEnvironment(t *testing.T) {
	t.Setenv("XALLET_TOKEN", "environment-token")
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("file-token\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	config, args, err := parseGlobalOptions([]string{"--token-file", path, "status"})
	if err != nil || config.token != "file-token" || len(args) != 1 || args[0] != "status" {
		t.Fatalf("token file parsing failed: %v", err)
	}
	for _, values := range [][]string{
		{"--token", "literal", "--token-file", path},
		{"--token-file", path, "--token", "literal"},
		{"--token-file", path, "--token-file", path},
		{"--token-file"},
	} {
		if _, _, err := parseGlobalOptions(values); err == nil {
			t.Fatal("ambiguous or missing token input accepted")
		}
	}
}

func TestTokenFileRejectsUnsafeInputWithoutEcho(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private-token")
	for _, value := range []string{"", "one\ntwo", strings.Repeat("x", 16385)} {
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := parseGlobalOptions([]string{"--token-file", path, "status"}); err == nil || strings.Contains(err.Error(), path) {
			t.Fatal("invalid input accepted or private path exposed")
		}
	}
}
