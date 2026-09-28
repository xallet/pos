package runtimeinstall

import (
	"encoding/base64"
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestWindowsRegistrationIsCreateOnlyAndUserBound(t *testing.T) {
	definition := `<Task><Command>C:\User's Folder\xalletd.exe</Command></Task>`
	encoded, err := windowsRegistrationCommand(`MACHINE\O'Neil`, definition)
	if err != nil {
		t.Fatal(err)
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(data[i*2:])
	}
	script := string(utf16.Decode(units))
	for _, fragment := range []string{`'MACHINE\O''Neil'`, base64.StdEncoding.EncodeToString([]byte(definition)), `$requested -ne $identity.Name`, `$identity.User.Value`, `WindowsBuiltInRole]::Administrator`, `RegisterTask('Xallet Runtime', $definition, 2, $identity.Name, $null, 3, $null)`} {
		if !strings.Contains(script, fragment) {
			t.Fatalf("missing registration guard: %s", fragment)
		}
	}
	if strings.Contains(script, "-Force") || strings.Contains(script, "DeleteTask") || strings.Contains(script, "ReadAllText") {
		t.Fatal("registration contains replacement behavior or rereads a mutable file")
	}
}

func TestWindowsRegistrationRejectsOversizedDefinition(t *testing.T) {
	if command, err := windowsRegistrationCommand(`MACHINE\User`, strings.Repeat("x", 10000)); err == nil || command != "" {
		t.Fatal("oversized registration command accepted")
	}
}

func TestWindowsRenderedTaskFitsRegistrationTransport(t *testing.T) {
	c := windowsConfig()
	d, err := Render(c)
	if err != nil {
		t.Fatal(err)
	}
	if command, err := windowsRegistrationCommand(c.UserID, d.Content); err != nil || command == "" {
		t.Fatalf("normal rendered task cannot be registered: %v", err)
	}
}
