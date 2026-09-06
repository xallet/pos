package hostexec

import (
	"os"
	"runtime"
	"testing"

	hostprotocol "github.com/akive/xallet/backend/protocol/host"
)

func TestCommandPlacesBrokerLauncherBeforeResolvedExecutable(t *testing.T) {
	launcher, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command, err := Command(nil, "", "/resolved/worker", []string{"--example"}, hostprotocol.ProcessEnforcement{
		Mode: hostprotocol.ProcessEnforcementOSSandbox, Platform: runtime.GOOS, Mechanism: "test-launcher",
		Launcher: launcher, LauncherArgs: []string{"--policy"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(command.Args) != 4 || command.Args[0] != launcher || command.Args[1] != "--policy" || command.Args[2] != "/resolved/worker" || command.Args[3] != "--example" {
		t.Fatalf("unexpected enforced command: %#v", command.Args)
	}
}
