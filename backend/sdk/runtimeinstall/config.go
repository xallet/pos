// Package runtimeinstall owns Xallet's backend service definitions and
// registration. Clients connect to the independently installed backend;
// they do not bundle the daemon or maintain their own service generators.
// Rendering is pure; publication never replaces existing configuration.
package runtimeinstall

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Config struct {
	Platform   string
	Executable string
	Root       string
	DataRoot   string
	IPCRoot    string
	Port       int
	// Empty selects platform custody; file must be an explicit operator choice.
	KeyProvider string
	// UserID is the explicit account name or SID for Windows task registration.
	UserID string
}

type Definition struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

func Render(c Config) (Definition, error) {
	if c.Platform != "darwin" && c.Platform != "linux" && c.Platform != "windows" {
		return Definition{}, errors.New("unsupported service platform")
	}
	if c.IPCRoot == "" {
		c.IPCRoot = c.DataRoot
	}
	for _, value := range []string{c.Executable, c.Root, c.DataRoot, c.IPCRoot} {
		absolute := path.IsAbs(value)
		if c.Platform == "windows" {
			absolute = windowsAbsolutePath(value)
		}
		if !absolute || !validText(value) {
			return Definition{}, errors.New("service paths must be absolute valid text without control characters")
		}
	}
	if c.Port == 0 {
		c.Port = 8090
	}
	if c.Port < 1024 || c.Port > 65535 {
		return Definition{}, errors.New("service port must be between 1024 and 65535")
	}
	if c.KeyProvider != "" && c.KeyProvider != "platform" && c.KeyProvider != "file" {
		return Definition{}, errors.New("unsupported key provider")
	}
	if c.KeyProvider == "" {
		c.KeyProvider = "platform"
	}
	if c.Platform == "windows" {
		if strings.TrimSpace(c.UserID) == "" || !validText(c.UserID) {
			return Definition{}, errors.New("Windows service rendering requires a user ID")
		}
		return renderWindows(c), nil
	}
	env := map[string]string{
		"XALLET_ROOT":      c.Root,
		"XALLET_DATA_ROOT": c.DataRoot,
		"XALLET_IPC_ROOT":  c.IPCRoot,
		"XALLET_BIND":      fmt.Sprintf("127.0.0.1:%d", c.Port),
	}
	// Pin custody even when the caller selects the default. Omitting it
	// would allow a service-manager environment to select file custody.
	env["XALLET_NODE_KEY_PROVIDER"] = c.KeyProvider
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var out strings.Builder
	if c.Platform == "darwin" {
		out.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<plist version=\"1.0\"><dict>\n")
		pair := func(key, value string) {
			fmt.Fprintf(&out, "<key>%s</key><string>%s</string>\n", xmlText(key), xmlText(value))
		}
		pair("Label", "com.xallet")
		fmt.Fprintf(&out, "<key>ProgramArguments</key><array><string>%s</string></array>\n", xmlText(c.Executable))
		pair("WorkingDirectory", c.Root)
		out.WriteString("<key>EnvironmentVariables</key><dict>\n")
		for _, key := range keys {
			pair(key, env[key])
		}
		out.WriteString("</dict>\n<key>RunAtLoad</key><true/>\n<key>KeepAlive</key><true/>\n<key>ThrottleInterval</key><integer>5</integer>\n")
		out.WriteString("</dict></plist>\n")
		return Definition{Name: "com.xallet.plist", Content: out.String()}, nil
	}
	out.WriteString("[Unit]\nDescription=Xallet Runtime\n\n[Service]\n")
	// systemd performs specifier expansion in these fields and dollar
	// expansion in ExecStart, even though there is no shell involved.
	fmt.Fprintf(&out, "ExecStart=%s\nWorkingDirectory=%s\n", systemdQuote(strings.ReplaceAll(c.Executable, "$", "$$")), systemdQuote(c.Root))
	for _, key := range keys {
		fmt.Fprintf(&out, "Environment=%s\n", systemdQuote(key+"="+env[key]))
	}
	out.WriteString("Restart=on-failure\nRestartSec=5\n\n[Install]\nWantedBy=default.target\n")
	return Definition{Name: "xalletd.service", Content: out.String()}, nil
}

func validText(value string) bool {
	return utf8.ValidString(value) && strings.IndexFunc(value, unicode.IsControl) == -1
}

func xmlText(value string) string {
	var out bytes.Buffer
	_ = xml.EscapeText(&out, []byte(value))
	return out.String()
}

func systemdQuote(value string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%", "\t", `\t`).Replace(value) + `"`
}
