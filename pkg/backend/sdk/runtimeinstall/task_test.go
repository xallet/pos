package runtimeinstall

import (
	"encoding/xml"
	"strings"
	"testing"
)

func windowsConfig() Config {
	return Config{Platform: "windows", Executable: `C:\Program Files\Xallet\xalletd.exe`, Root: `C:\Program Files\Xallet`, DataRoot: `C:\Users\Test\Xallet`, IPCRoot: `C:\Users\Test\IPC`, UserID: `MACHINE\Test`}
}

func TestWindowsTaskDirectExecution(t *testing.T) {
	c := windowsConfig()
	d, err := Render(c)
	if err != nil {
		t.Fatal(err)
	}
	var task struct {
		XMLName    xml.Name `xml:"Task"`
		Principals struct {
			Principal struct {
				UserID    string `xml:"UserId"`
				LogonType string
				RunLevel  string
			}
		}
		Actions struct {
			Exec struct{ Command, Arguments, WorkingDirectory string }
		}
	}
	if err := xml.Unmarshal([]byte(d.Content), &task); err != nil {
		t.Fatal(err)
	}
	if task.XMLName.Space != "http://schemas.microsoft.com/windows/2004/02/mit/task" || d.Name != "Xallet Runtime.xml" {
		t.Fatal("wrong task schema or identity")
	}
	if task.Actions.Exec.Command != c.Executable || task.Actions.Exec.WorkingDirectory != c.Root {
		t.Fatal("task does not directly execute selected daemon")
	}
	if task.Principals.Principal.UserID != c.UserID || task.Principals.Principal.LogonType != "InteractiveToken" || task.Principals.Principal.RunLevel != "LeastPrivilege" {
		t.Fatal("task principal is not a non-elevated interactive user")
	}
	for _, value := range []string{`"--root"`, windowsArgument(c.Root), windowsArgument(c.DataRoot), windowsArgument(c.IPCRoot), `"--node-key-provider" "platform"`} {
		if !strings.Contains(task.Actions.Exec.Arguments, value) {
			t.Fatalf("missing argument %s", value)
		}
	}
}

func TestWindowsArgumentQuotesTrailingSlashes(t *testing.T) {
	if got := windowsArgument(`C:\space dir\`); got != `"C:\space dir\\"` {
		t.Fatalf("trailing slash: %q", got)
	}
	if got := windowsArgument(`a"b`); got != `"a\"b"` {
		t.Fatalf("embedded quote: %q", got)
	}
}

func TestWindowsTaskRejectsAmbiguousPathsAndUser(t *testing.T) {
	for _, value := range []string{`C:relative`, `\\server\share\xalletd.exe`, `C:\%TEMP%\xalletd.exe`, `C:\file:stream`, "/unix/path"} {
		c := windowsConfig()
		c.Executable = value
		if _, err := Render(c); err == nil {
			t.Fatalf("accepted %q", value)
		}
	}
	c := windowsConfig()
	c.UserID = ""
	if _, err := Render(c); err == nil {
		t.Fatal("missing principal accepted")
	}
}
