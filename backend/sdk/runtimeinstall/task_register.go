package runtimeinstall

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
)

func windowsRegistrationCommand(userID, definition string) (string, error) {
	quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = New-Object Security.Principal.WindowsPrincipal -ArgumentList $identity
if ($principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Use a non-elevated user session' }
$requested = %s
if ($requested -ne $identity.Name -and $requested -ne $identity.User.Value) { throw 'Task user must match the current user' }
$scheduler = New-Object -ComObject 'Schedule.Service'
$scheduler.Connect()
$folder = $scheduler.GetFolder('\')
$definition = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String(%s))
# TASK_CREATE=2, TASK_LOGON_INTERACTIVE_TOKEN=3. Never update an existing task.
$null = $folder.RegisterTask('Xallet Runtime', $definition, 2, $identity.Name, $null, 3, $null)
`, quote(userID), quote(base64.StdEncoding.EncodeToString([]byte(definition))))
	units := utf16.Encode([]rune(script))
	data := make([]byte, len(units)*2)
	for i, unit := range units {
		binary.LittleEndian.PutUint16(data[i*2:], unit)
	}
	encoded := base64.StdEncoding.EncodeToString(data)
	// Leave room for the executable path and fixed flags within Windows'
	// command-line limit. Reject before publishing, never truncate XML.
	if len(encoded) > 30000 {
		return "", errors.New("Windows service definition exceeds registration command limit")
	}
	return encoded, nil
}
