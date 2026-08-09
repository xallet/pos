package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveDevContainerApplicationSpec(t *testing.T) {
	tests := []struct {
		name     string
		workload Manifest
		driver   *Driver
		want     ApplicationSpec
		wantErr  bool
		errMsg   string
	}{
		{
			name:     "image only",
			workload: Manifest{ID: "test-image", ServiceID: "svc"},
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
			want: ApplicationSpec{
				Name: "test-image",
				Services: map[string]ApplicationService{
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
						Extension: ApplicationServiceExtension{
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
			name:     "build only",
			workload: Manifest{ID: "test-build", ServiceID: "svc"},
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
			want: ApplicationSpec{
				Name: "test-build",
				Services: map[string]ApplicationService{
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
						Extension: ApplicationServiceExtension{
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
			name:     "nil spec",
			workload: Manifest{ID: "test-nil", ServiceID: "svc"},
			driver:   &Driver{Kind: DriverDevContainer},
			wantErr:  true,
			errMsg:   "devcontainer spec is nil",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveDevContainerApplicationSpec(tt.workload, tt.driver)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ResolveDevContainerApplicationSpec() expected error, got nil")
				}
				if tt.errMsg != "" && !strings.Contains(err.Error(), tt.errMsg) {
					t.Fatalf("ResolveDevContainerApplicationSpec() error = %v, want %v", err, tt.errMsg)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveDevContainerApplicationSpec() error = %v", err)
			}
			if got.Name != tt.want.Name {
				t.Fatalf("Name = %v, want %v", got.Name, tt.want.Name)
			}
			if len(got.Services) != len(tt.want.Services) {
				t.Fatalf("Services count = %d, want %d", len(got.Services), len(tt.want.Services))
			}
			gotSvc := got.Services["main"]
			wantSvc := tt.want.Services["main"]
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
			name: "object dependsOn",
			input: `{"id":"java","dependsOn":{"ghcr.io/devcontainers/features/git:1":{"version":"1"}}}`,
			wantID:          "java",
			wantDependsOn:   []string{"ghcr.io/devcontainers/features/git:1"},
			wantDepVer:      map[string]string{"ghcr.io/devcontainers/features/git:1": "1"},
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
	workload := Manifest{ID: "test", ServiceID: "svc"}
	driver := &Driver{
		Kind: DriverDevContainer,
		DevContainer: &DevContainerSpec{
			Image:      "mcr.microsoft.com/devcontainers/javascript-node:20",
			Features:   map[string]DevContainerFeatureRef{"nonexistent-feature-does-not-exist": {}},
		},
	}
	// Without engines/runner, OCI features fall back to local resolution and
		// fail because no .devcontainer/git/install.sh exists.
	_, err := ResolveDevContainerApplicationSpecWithRunner(workload, driver, nil, nil)
	if err == nil {
		t.Fatal("expected error for missing local feature, got nil")
	}
	if !strings.Contains(err.Error(), "local feature nonexistent-feature-does-not-exist not found") {
		t.Fatalf("unexpected error: %v", err)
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
