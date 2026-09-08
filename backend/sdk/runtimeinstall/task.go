package runtimeinstall

import (
	"fmt"
	"strings"
)

func windowsAbsolutePath(value string) bool {
	// Require a local drive path. Percent expansion, UNC/device paths and
	// alternate data streams are intentionally not supported by this renderer.
	return len(value) >= 3 && ((value[0] >= 'A' && value[0] <= 'Z') || (value[0] >= 'a' && value[0] <= 'z')) && value[1] == ':' && (value[2] == '\\' || value[2] == '/') && !strings.ContainsAny(value[2:], `:*?"<>|%`)
}

func renderWindows(c Config) Definition {
	provider := c.KeyProvider
	if provider == "" {
		provider = "platform"
	}
	args := []string{"--root", c.Root, "--data-root", c.DataRoot, "--ipc-root", c.IPCRoot, "--bind", fmt.Sprintf("127.0.0.1:%d", c.Port), "--node-key-provider", provider}
	for i := range args {
		args[i] = windowsArgument(args[i])
	}
	content := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<Task version="1.3" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
<RegistrationInfo><URI>\Xallet Runtime</URI><Description>Xallet per-user runtime</Description></RegistrationInfo>
<Triggers><LogonTrigger><Enabled>true</Enabled><UserId>%s</UserId></LogonTrigger></Triggers>
<Principals><Principal id="User"><UserId>%s</UserId><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>
<Settings><MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy><DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries><StopIfGoingOnBatteries>false</StopIfGoingOnBatteries><StartWhenAvailable>true</StartWhenAvailable><ExecutionTimeLimit>PT0S</ExecutionTimeLimit><RestartOnFailure><Interval>PT1M</Interval><Count>999</Count></RestartOnFailure></Settings>
<Actions Context="User"><Exec><Command>%s</Command><Arguments>%s</Arguments><WorkingDirectory>%s</WorkingDirectory></Exec></Actions>
</Task>
`, xmlText(c.UserID), xmlText(c.UserID), xmlText(c.Executable), xmlText(strings.Join(args, " ")), xmlText(c.Root))
	return Definition{Name: "Xallet Runtime.xml", Content: content}
}

func windowsArgument(value string) string {
	var out strings.Builder
	out.WriteByte('"')
	slashes := 0
	for _, r := range value {
		if r == '\\' {
			slashes++
			continue
		}
		if r == '"' {
			out.WriteString(strings.Repeat(`\`, slashes*2+1))
		} else {
			out.WriteString(strings.Repeat(`\`, slashes))
		}
		slashes = 0
		out.WriteRune(r)
	}
	out.WriteString(strings.Repeat(`\`, slashes*2))
	out.WriteByte('"')
	return out.String()
}
