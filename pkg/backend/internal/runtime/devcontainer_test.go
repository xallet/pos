package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type devcontainerFeatureEngine struct {
	id          EngineID
	featureJSON string
	installSh   string
	execCalls   [][]string
}

func (e *devcontainerFeatureEngine) ID() EngineID { return e.id }

func (e *devcontainerFeatureEngine) Pull(context.Context, string, string) error { return nil }

func (e *devcontainerFeatureEngine) Build(context.Context, string, ImageBuildSpec, string) error {
	return nil
}

func (e *devcontainerFeatureEngine) Create(context.Context, InstanceSpec) (EngineInstance, error) {
	return EngineInstance{ID: "feature-instance", EngineID: e.id}, nil
}

func (e *devcontainerFeatureEngine) Start(context.Context, EngineInstance) error { return nil }

func (e *devcontainerFeatureEngine) Stop(context.Context, EngineInstance, int) error { return nil }

func (e *devcontainerFeatureEngine) Remove(context.Context, EngineInstance) error { return nil }

func (e *devcontainerFeatureEngine) Logs(context.Context, EngineInstance, int) (string, error) {
	return "", nil
}

func (e *devcontainerFeatureEngine) Inspect(context.Context, EngineInstance) (EngineInstanceState, error) {
	return EngineInstanceState{Exists: true, Running: true}, nil
}

func (e *devcontainerFeatureEngine) Exec(_ context.Context, _ EngineInstance, command []string) (string, error) {
	e.execCalls = append(e.execCalls, append([]string(nil), command...))
	switch strings.Join(command, " ") {
	case "cat /devcontainer-feature.json":
		return e.featureJSON, nil
	case "cat /install.sh":
		return e.installSh, nil
	default:
		return "", errors.New("unexpected feature command")
	}
}

func (e *devcontainerFeatureEngine) Stats(context.Context, EngineInstance) (map[string]string, error) {
	return nil, nil
}

func (e *devcontainerFeatureEngine) Events(context.Context, string, string) (string, error) {
	return "", nil
}

func (e *devcontainerFeatureEngine) PruneImages(context.Context) (string, error) { return "", nil }

func (e *devcontainerFeatureEngine) PruneVolumes(context.Context) (string, error) { return "", nil }

type devcontainerHostRunner struct {
	root  string
	calls int
}

func (r *devcontainerHostRunner) Root() string { return r.root }

func (r *devcontainerHostRunner) Run(context.Context, string, map[string]string, string, ...string) ([]byte, error) {
	r.calls++
	return nil, errors.New("host runner must not extract OCI feature files")
}

func TestResolveDevContainerApplicationSpec(t *testing.T) {
	tests := []struct {
		name    string
		load    Manifest
		driver  *Driver
		want    PocketSpec
		wantErr bool
		errMsg  string
	}{
		{
			name: "image only",
			load: Manifest{ID: "test-image", ServiceID: "svc"},
			driver: &Driver{
				Kind: DriverDevContainer,
				DevContainer: &DevContainerSpec{
					Image:           "mcr.microsoft.com/devcontainers/javascript-node:20",
					AppPort:         3000,
					ForwardPorts:    []any{3000, 4000},
					ContainerEnv:    map[string]string{"NODE_ENV": "development"},
					ContainerUser:   "node",
					WorkspaceFolder: "/workspaces/test",
					Init:            true,
					Privileged:      false,
					CapAdd:          []string{"SYS_PTRACE"},
					SecurityOpt:     []string{"seccomp=unconfined"},
					RunArgs:         []string{"--shm-size=256m"},
					Features: map[string]DevContainerFeatureRef{
						"git": {Version: "1"},
					},
					PostCreateCommand: []string{"npm install"},
					PostStartCommand:  []string{"npm run dev"},
				},
				Platform: "linux/amd64",
			},
			want: PocketSpec{
				Name: "test-image",
				Items: map[string]PocketItem{
					"main": {
						Image:             "mcr.microsoft.com/devcontainers/javascript-node:20",
						PullPolicy:        "always",
						Platform:          "linux/amd64",
						Replicas:          1,
						Environment:       map[string]string{"NODE_ENV": "development"},
						User:              "node",
						WorkingDir:        "/workspaces/test",
						Init:              true,
						CapAdd:            []string{"SYS_PTRACE"},
						SecurityOpt:       []string{"seccomp=unconfined"},
						RunArgs:           []string{"--shm-size=256m"},
						PostStartCommands: []string{"echo \"git feature installed\"", "npm install", "npm run dev"},
						Extension: PocketItemExtension{
							Engine: EnginePlacement{Pin: EngineDocker},
							Endpoints: map[string]EndpointSpec{
								"app":       {Target: 3000, Protocol: "tcp", Visibility: "application"},
								"port-4000": {Target: 4000, Protocol: "tcp", Visibility: "application"},
							},
						},
					},
				},
			},
		},
		{
			name: "build only",
			load: Manifest{ID: "test-build", ServiceID: "svc"},
			driver: &Driver{
				Kind: DriverDevContainer,
				DevContainer: &DevContainerSpec{
					Build: &DevContainerBuild{
						Dockerfile: "Dockerfile",
						Context:    "src",
						Target:     "dev",
						Args:       map[string]string{"VERSION": "1"},
					},
					AppPort: 8080,
				},
				Platform: "linux/arm64",
			},
			want: PocketSpec{
				Name: "test-build",
				Items: map[string]PocketItem{
					"main": {
						Image: "test-build-devcontainer:latest",
						Build: &ImageBuildSpec{
							Context:  "src",
							File:     "Dockerfile",
							Target:   "dev",
							Args:     map[string]string{"VERSION": "1"},
							Platform: "linux/arm64",
						},
						PullPolicy: "always",
						Platform:   "linux/arm64",
						Replicas:   1,
						WorkingDir: "/workspaces/test-build",
						Extension: PocketItemExtension{
							Engine: EnginePlacement{Pin: EngineDocker},
							Endpoints: map[string]EndpointSpec{
								"app": {Target: 8080, Protocol: "tcp", Visibility: "application"},
							},
						},
					},
				},
			},
		},
		{
			name:    "nil spec",
			load:    Manifest{ID: "test-nil", ServiceID: "svc"},
			driver:  &Driver{Kind: DriverDevContainer},
			wantErr: true,
			errMsg:  "devcontainer spec is nil",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveDevContainerPocketSpec(tt.load, tt.driver)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ResolveDevContainerPocketSpec() expected error, got nil")
				}
				if tt.errMsg != "" && !strings.Contains(err.Error(), tt.errMsg) {
					t.Fatalf("ResolveDevContainerPocketSpec() error = %v, want %v", err, tt.errMsg)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveDevContainerPocketSpec() error = %v", err)
			}
			if got.Name != tt.want.Name {
				t.Fatalf("Name = %v, want %v", got.Name, tt.want.Name)
			}
			if len(got.Items) != len(tt.want.Items) {
				t.Fatalf("Services count = %d, want %d", len(got.Items), len(tt.want.Items))
			}
			gotSvc := got.Items["main"]
			wantSvc := tt.want.Items["main"]
			if gotSvc.Image != wantSvc.Image {
				t.Fatalf("Image = %v, want %v", gotSvc.Image, wantSvc.Image)
			}
			if gotSvc.Platform != wantSvc.Platform {
				t.Fatalf("Platform = %v, want %v", gotSvc.Platform, wantSvc.Platform)
			}
			if gotSvc.User != wantSvc.User {
				t.Fatalf("User = %v, want %v", gotSvc.User, wantSvc.User)
			}
			if gotSvc.WorkingDir != wantSvc.WorkingDir {
				t.Fatalf("WorkingDir = %v, want %v", gotSvc.WorkingDir, wantSvc.WorkingDir)
			}
			if gotSvc.Init != wantSvc.Init {
				t.Fatalf("Init = %v, want %v", gotSvc.Init, wantSvc.Init)
			}
			if gotSvc.Privileged != wantSvc.Privileged {
				t.Fatalf("Privileged = %v, want %v", gotSvc.Privileged, wantSvc.Privileged)
			}
			if len(gotSvc.CapAdd) != len(wantSvc.CapAdd) {
				t.Fatalf("CapAdd count = %d, want %d", len(gotSvc.CapAdd), len(wantSvc.CapAdd))
			}
			if len(gotSvc.SecurityOpt) != len(wantSvc.SecurityOpt) {
				t.Fatalf("SecurityOpt count = %d, want %d", len(gotSvc.SecurityOpt), len(wantSvc.SecurityOpt))
			}
			if len(gotSvc.RunArgs) != len(wantSvc.RunArgs) {
				t.Fatalf("RunArgs count = %d, want %d", len(gotSvc.RunArgs), len(wantSvc.RunArgs))
			}
			if len(gotSvc.PostStartCommands) != len(wantSvc.PostStartCommands) {
				t.Fatalf("PostStartCommands count = %d, want %d", len(gotSvc.PostStartCommands), len(wantSvc.PostStartCommands))
			}
			if len(gotSvc.Extension.Endpoints) != len(wantSvc.Extension.Endpoints) {
				t.Fatalf("Endpoints count = %d, want %d", len(gotSvc.Extension.Endpoints), len(wantSvc.Extension.Endpoints))
			}
		})
	}
}

func TestParseFeatureJSON(t *testing.T) {
	tests := []struct {
		name          string
		input         string
		wantID        string
		wantVersion   string
		wantDependsOn []string
		wantDepVer    map[string]string
	}{
		{
			name:        "simple feature",
			input:       `{"id":"git","version":"1.0.0","name":"Git"}`,
			wantID:      "git",
			wantVersion: "1.0.0",
		},
		{
			name:          "array dependsOn",
			input:         `{"id":"node","dependsOn":["ghcr.io/devcontainers/features/python:1"]}`,
			wantID:        "node",
			wantDependsOn: []string{"ghcr.io/devcontainers/features/python:1"},
		},
		{
			name:          "object dependsOn",
			input:         `{"id":"java","dependsOn":{"ghcr.io/devcontainers/features/git:1":{"version":"1"}}}`,
			wantID:        "java",
			wantDependsOn: []string{"ghcr.io/devcontainers/features/git:1"},
			wantDepVer:    map[string]string{"ghcr.io/devcontainers/features/git:1": "1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			meta, err := parseFeatureJSON([]byte(tt.input))
			if err != nil {
				t.Fatalf("parseFeatureJSON() error = %v", err)
			}
			if meta.ID != tt.wantID {
				t.Errorf("ID = %v, want %v", meta.ID, tt.wantID)
			}
			if meta.Version != tt.wantVersion {
				t.Errorf("Version = %v, want %v", meta.Version, tt.wantVersion)
			}
			if len(meta.DependsOn) != len(tt.wantDependsOn) {
				t.Errorf("DependsOn count = %d, want %d", len(meta.DependsOn), len(tt.wantDependsOn))
			}
			for i := range meta.DependsOn {
				if meta.DependsOn[i] != tt.wantDependsOn[i] {
					t.Errorf("DependsOn[%d] = %v, want %v", i, meta.DependsOn[i], tt.wantDependsOn[i])
				}
			}
			for k, v := range tt.wantDepVer {
				if got, ok := meta.DependsOnVersion[k]; !ok || got != v {
					t.Errorf("DependsOnVersion[%s] = %v, want %v", k, got, v)
				}
			}
		})
	}
}

func TestResolveDevContainerApplicationSpecWithRunnerFallback(t *testing.T) {
	load := Manifest{ID: "test", ServiceID: "svc"}
	driver := &Driver{
		Kind: DriverDevContainer,
		DevContainer: &DevContainerSpec{
			Image:    "mcr.microsoft.com/devcontainers/javascript-node:20",
			Features: map[string]DevContainerFeatureRef{"nonexistent-feature-does-not-exist": {}},
		},
	}
	// Without engines/runner, OCI features fall back to local resolution and
	// fail because no .devcontainer/git/install.sh exists.
	_, err := ResolveDevContainerPocketSpecWithRunner(load, driver, nil, nil)
	if err == nil {
		t.Fatal("expected error for missing local feature, got nil")
	}
	if !strings.Contains(err.Error(), "local feature nonexistent-feature-does-not-exist not found") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestResolveOCIDevContainerFeatureUsesSelectedContainerManager(t *testing.T) {
	engine := &devcontainerFeatureEngine{
		id:          EnginePodman,
		featureJSON: `{"id":"feature","version":"1.0.0"}`,
		installSh:   "echo install",
	}
	engines := NewContainerEngineRegistry(engine)
	runner := &devcontainerHostRunner{root: t.TempDir()}
	load := Manifest{ID: "feature-load", ServiceID: "svc"}
	driver := &Driver{
		Kind: DriverDevContainer,
		DevContainer: &DevContainerSpec{
			Image: "example/devcontainer:latest",
			Features: map[string]DevContainerFeatureRef{
				"ghcr.io/example/feature": {Version: "1"},
			},
		},
	}

	spec, err := ResolveDevContainerPocketSpecWithRunner(load, driver, engines, runner)
	if err != nil {
		t.Fatalf("resolve OCI devcontainer feature: %v", err)
	}
	if runner.calls != 0 {
		t.Fatalf("OCI feature extraction crossed the host runner %d time(s)", runner.calls)
	}
	wantCommands := [][]string{{"cat", "/devcontainer-feature.json"}, {"cat", "/install.sh"}}
	if len(engine.execCalls) != len(wantCommands) {
		t.Fatalf("Container Manager Exec calls = %#v, want %#v", engine.execCalls, wantCommands)
	}
	for index := range wantCommands {
		if strings.Join(engine.execCalls[index], " ") != strings.Join(wantCommands[index], " ") {
			t.Fatalf("Container Manager Exec call %d = %#v, want %#v", index, engine.execCalls[index], wantCommands[index])
		}
	}
	if commands := spec.Items["main"].PostStartCommands; len(commands) != 1 || commands[0] != "echo install" {
		t.Fatalf("resolved feature install command = %#v", commands)
	}
}

func TestLoadCachedFeature(t *testing.T) {
	cacheDir := t.TempDir()
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatalf(" MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "install.sh"), []byte("echo cached"), 0o755); err != nil {
		t.Fatalf("write cache: %v", err)
	}
	scripts, err := loadCachedFeature(cacheDir)
	if err != nil {
		t.Fatalf("loadCachedFeature() error = %v", err)
	}
	if len(scripts) != 1 {
		t.Fatalf("script count = %d, want 1", len(scripts))
	}
	if scripts[0].Content != "echo cached" {
		t.Errorf("Content = %q, want %q", scripts[0].Content, "echo cached")
	}
}
