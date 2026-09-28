package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecoveryFile(t *testing.T) {
	for _, tc := range []struct {
		name, text, want string
		fail             bool
	}{
		{"phrase", "alpha beta\n", "alpha beta", false},
		{"passphrase spaces", "  alpha beta  \r\n", "  alpha beta  ", false},
		{"empty", " \n", "", true},
		{"oversize", strings.Repeat("x", 16385), "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "private-input")
			if err := os.WriteFile(path, []byte(tc.text), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := readRecoveryFile(path)
			if (err != nil) != tc.fail || got != tc.want {
				t.Fatalf("unexpected input result; error: %v", err)
			}
			if err != nil && strings.Contains(err.Error(), path) {
				t.Fatal("error exposed private path")
			}
		})
	}
	if _, err := readRecoveryFile(t.TempDir()); err == nil {
		t.Fatal("accepted directory")
	}
}

func TestEntityCreateRecoveryFiles(t *testing.T) {
	t.Setenv("XALLET_RECOVERY_PASSPHRASE", "environment-value")
	path := filepath.Join(t.TempDir(), "input")
	if err := os.WriteFile(path, []byte("  private value  \n"), 0600); err != nil {
		t.Fatal(err)
	}
	requests := 0
	client := testAPIClient(t, func(r *http.Request) *http.Response {
		requests++
		var input struct {
			Security map[string]string `json:"security"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Fatal(err)
		}
		if input.Security["recoveryPhrase"] != "  private value  " || input.Security["recoveryPassphrase"] != "  private value  " {
			t.Fatal("file input not preserved or environment took precedence")
		}
		return testResponse(r, http.StatusOK, `{"data":{}}`)
	})
	if err := commandEntity(context.Background(), client, []string{"create", "--recovery-phrase-file", path, "--recovery-passphrase-file", path}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--recovery-phrase", "--recovery-passphrase"} {
		if err := commandEntity(context.Background(), client, []string{"create", flag, "literal", flag + "-file", path}, io.Discard, io.Discard); err == nil {
			t.Fatal("accepted ambiguous recovery input")
		}
	}
	if requests != 1 {
		t.Fatal("invalid input reached daemon")
	}
}
