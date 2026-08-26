package installerprobe

import (
	"context"
	"errors"
	"strings"
	"testing"

	installerprotocol "github.com/akive/xallet/backend/protocol/installer"
)

type recordingActionRunner struct {
	calls []string
}

func (r *recordingActionRunner) Run(_ context.Context, binary string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, binary+" "+strings.Join(args, " "))
	if binary == "brew" && len(args) > 0 && args[0] == "list" {
		return []byte("jq 1.7.1\nnode 22.0.0\n"), nil
	}
	return []byte("native output that must stay private"), nil
}

func TestActionsVerifyChangeAndListWithoutRawOutput(t *testing.T) {
	runner := &recordingActionRunner{}
	actions := NewActions(ActionConfig{
		Runner: runner,
		LookPath: func(binary string) (string, error) {
			if binary == "brew" || binary == "python3" {
				return "/private/" + binary, nil
			}
			return "", errors.New("not found")
		},
	})
	installed, err := actions.Verify(context.Background(), "python", "python3")
	if err != nil || !installed {
		t.Fatalf("expected verified binary, installed=%t err=%v", installed, err)
	}
	if err := actions.Change(context.Background(), "homebrew", installerprotocol.OperationInstall, "python@3.12", "", nil); err != nil {
		t.Fatal(err)
	}
	installations, err := actions.List(context.Background(), "homebrew")
	if err != nil || len(installations) != 2 || installations[0].Name != "jq" {
		t.Fatalf("unexpected listed installations: %+v err=%v", installations, err)
	}
	if len(runner.calls) != 2 || runner.calls[0] != "brew install python@3.12" || runner.calls[1] != "brew list --versions" {
		t.Fatalf("unexpected native action calls: %v", runner.calls)
	}
}

func TestActionsSupportExplicitShellBootstrap(t *testing.T) {
	var command string
	var args []string
	actions := NewActions(ActionConfig{
		Runner: commandRunnerFunc(func(_ context.Context, value string, values ...string) ([]byte, error) {
			command = value
			args = append([]string(nil), values...)
			return nil, nil
		}),
	})
	if err := actions.Change(context.Background(), "shell", installerprotocol.OperationInstall, "Homebrew", "/bin/bash", []string{"-lc", "install-homebrew"}); err != nil {
		t.Fatal(err)
	}
	if command != "/bin/bash" || strings.Join(args, "|") != "-lc|install-homebrew" {
		t.Fatalf("unexpected shell bootstrap command=%q args=%v", command, args)
	}
}

func TestActionsSupportAdditionalNativeManagers(t *testing.T) {
	managerCases := []struct {
		manager string
		binary  string
		args    string
	}{
		{manager: "macports", binary: "sudo", args: "port install jq"},
		{manager: "snap", binary: "snap", args: "install jq"},
		{manager: "flatpak", binary: "flatpak", args: "install --assumeyes org.example.App"},
		{manager: "nix", binary: "nix", args: "profile install nixpkgs#jq"},
		{manager: "apk", binary: "apk", args: "add --no-cache jq"},
		{manager: "scoop", binary: "scoop", args: "install jq"},
		{manager: "npm", binary: "npm", args: "install --global jq"},
		{manager: "pnpm", binary: "pnpm", args: "add --global jq"},
		{manager: "yarn", binary: "yarn", args: "global add jq"},
		{manager: "pip", binary: "pip3", args: "install jq"},
		{manager: "cargo", binary: "cargo", args: "install jq"},
		{manager: "gem", binary: "gem", args: "install jq"},
		{manager: "composer", binary: "composer", args: "global require jq"},
	}
	for _, testCase := range managerCases {
		t.Run(testCase.manager, func(t *testing.T) {
			runner := &recordingActionRunner{}
			actions := NewActions(ActionConfig{
				Runner: runner,
				LookPath: func(binary string) (string, error) {
					if binary == testCase.binary || binary == testCase.manager || (testCase.manager == "macports" && binary == "port") {
						return "/private/" + binary, nil
					}
					return "", errors.New("not found")
				},
			})
			packageName := "jq"
			if testCase.manager == "flatpak" {
				packageName = "org.example.App"
			}
			if testCase.manager == "nix" {
				packageName = "nixpkgs#jq"
			}
			if err := actions.Change(context.Background(), testCase.manager, installerprotocol.OperationInstall, packageName, "", nil); err != nil {
				t.Fatal(err)
			}
			if len(runner.calls) != 1 || runner.calls[0] != testCase.binary+" "+testCase.args {
				t.Fatalf("unexpected native action call: %v", runner.calls)
			}
		})
	}
}

func TestActionsParseAdditionalManagerListings(t *testing.T) {
	port := parseListedInstallations([]byte("The following ports are currently installed:\n  jq @1.7.1_0 (active)\n"), "port")
	if len(port) != 1 || port[0].Name != "jq" || port[0].Version != "1.7.1_0" {
		t.Fatalf("unexpected MacPorts listing: %+v", port)
	}
	apk := parseListedInstallations([]byte("jq-1.7.1-r0\n"), "apk")
	if len(apk) != 1 || apk[0].Name != "jq" || apk[0].Version != "1.7.1-r0" {
		t.Fatalf("unexpected APK listing: %+v", apk)
	}
	nix := parseListedInstallations([]byte(`{"elements":[{"active":true,"attrPath":"legacyPackages.x86_64-linux.jq","originalUrl":"flake:nixpkgs#jq","storePaths":["/nix/store/private-jq"]}]}`), "nix-json")
	if len(nix) != 1 || nix[0].Name != "jq" || nix[0].Version != "flake:nixpkgs#jq" {
		t.Fatalf("unexpected Nix listing: %+v", nix)
	}
}

func TestActionsListNixProfile(t *testing.T) {
	runner := commandRunnerFunc(func(_ context.Context, binary string, args ...string) ([]byte, error) {
		if binary != "nix" || strings.Join(args, " ") != "profile list --json" {
			t.Fatalf("unexpected Nix list command: %s %s", binary, strings.Join(args, " "))
		}
		return []byte(`{"elements":[{"active":true,"name":"jq","originalUrl":"flake:nixpkgs#jq"}]}`), nil
	})
	actions := NewActions(ActionConfig{
		Runner: runner,
		LookPath: func(binary string) (string, error) {
			if binary == "nix" {
				return "/private/bin/nix", nil
			}
			return "", errors.New("not found")
		},
	})
	installations, err := actions.List(context.Background(), "nix")
	if err != nil || len(installations) != 1 || installations[0].Name != "jq" {
		t.Fatalf("unexpected Nix actions listing: %+v err=%v", installations, err)
	}
}

type commandRunnerFunc func(context.Context, string, ...string) ([]byte, error)

func (f commandRunnerFunc) Run(ctx context.Context, command string, args ...string) ([]byte, error) {
	return f(ctx, command, args...)
}
