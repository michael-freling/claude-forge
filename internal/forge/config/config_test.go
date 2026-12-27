package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

	assert.Equal(t, DefaultAgentImage, cfg.Images.Agent)
	assert.Equal(t, DefaultGatewayImage, cfg.Images.Gateway)
	assert.False(t, cfg.Defaults.SkipPermissions)
	assert.False(t, cfg.Defaults.Worktree)
	assert.Empty(t, cfg.Defaults.Agent)
	assert.False(t, cfg.Docker.Enabled)
}

// TestLoad_LeftoverKubernetesSectionIgnored covers migration from the removed
// built-in Kubernetes integration: a config.yaml that still carries a
// kubernetes: block must load fine — yaml.Unmarshal is not strict, so unknown
// top-level keys are simply ignored.
func TestLoad_LeftoverKubernetesSectionIgnored(t *testing.T) {
	dir := t.TempDir()
	configYAML := `kubernetes:
  enabled: true
  image: ghcr.io/containers/kubernetes-mcp-server:latest
  token_duration: 48h
  default_context: dev
  contexts:
    - host_context: dev
      service_account_name: claude-forge-agent
      service_account_namespace: default
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(configYAML), 0o644))

	cfg, err := Load(dir)
	require.NoError(t, err, "a leftover kubernetes: block must not break config loading")
	assert.Equal(t, DefaultConfig(), cfg)
}

func TestLoad_DockerEnabled(t *testing.T) {
	dir := t.TempDir()
	configYAML := `docker:
  enabled: true
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(configYAML), 0o644))

	cfg, err := Load(dir)

	require.NoError(t, err)
	assert.True(t, cfg.Docker.Enabled)
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name        string
		configYAML  string
		want        *Config
		wantErr     bool
		errContains string
	}{
		{
			name: "full config",
			configYAML: `images:
  agent: custom-agent:v1
  gateway: custom-gateway:v2
defaults:
  skip_permissions: true
  worktree: true
  agent: my-plugin:orchestrator
`,
			want: &Config{
				Images: ImagesConfig{
					Agent:     "custom-agent:v1",
					Gateway:   "custom-gateway:v2",
					GitHubMCP: DefaultGitHubMCPImage,
				},
				Defaults: DefaultsConfig{
					SkipPermissions: true,
					Worktree:        true,
					Agent:           "my-plugin:orchestrator",
				},
			},
		},
		{
			name: "partial config fills defaults for images",
			configYAML: `defaults:
  skip_permissions: true
`,
			want: &Config{
				Images: ImagesConfig{
					Agent:     DefaultAgentImage,
					Gateway:   DefaultGatewayImage,
					GitHubMCP: DefaultGitHubMCPImage,
				},
				Defaults: DefaultsConfig{
					SkipPermissions: true,
					Worktree:        false,
				},
			},
		},
		{
			name: "partial config with only agent image",
			configYAML: `images:
  agent: my-agent:latest
`,
			want: &Config{
				Images: ImagesConfig{
					Agent:     "my-agent:latest",
					Gateway:   DefaultGatewayImage,
					GitHubMCP: DefaultGitHubMCPImage,
				},
			},
		},
		{
			name:       "empty config uses all defaults",
			configYAML: "",
			want:       DefaultConfig(),
		},
		{
			name: "explicit empty image strings get defaults",
			configYAML: `images:
  agent: ""
  gateway: ""
`,
			want: DefaultConfig(),
		},
		{
			name:        "agent starting with a hyphen",
			configYAML:  "defaults:\n  agent: --dangerously-skip-permissions\n",
			wantErr:     true,
			errContains: "defaults.agent",
		},
		{
			name:        "agent with whitespace",
			configYAML:  "defaults:\n  agent: \"my agent\"\n",
			wantErr:     true,
			errContains: "whitespace",
		},
		{
			name:        "invalid YAML",
			configYAML:  "invalid: yaml: [broken",
			wantErr:     true,
			errContains: "failed to parse config file",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()

			if tt.configYAML != "" || tt.name == "empty config uses all defaults" {
				err := os.WriteFile(filepath.Join(tmpDir, "config.yaml"), []byte(tt.configYAML), 0o644)
				require.NoError(t, err)
			}

			got, err := Load(tmpDir)

			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errContains)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestLoad_FileDoesNotExist(t *testing.T) {
	tmpDir := t.TempDir()

	got, err := Load(tmpDir)

	require.NoError(t, err)
	assert.Equal(t, DefaultConfig(), got)
}

func TestLoad_UnreadableFile(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	// Create a directory where the file should be, causing a read error
	err := os.MkdirAll(configPath, 0o755)
	require.NoError(t, err)

	_, err = Load(tmpDir)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to read config file")
}

func TestLoad_ExplicitEmptyGitHubMCPImage(t *testing.T) {
	tmpDir := t.TempDir()

	configYAML := `images:
  github_mcp: ""
`
	err := os.WriteFile(filepath.Join(tmpDir, "config.yaml"), []byte(configYAML), 0o644)
	require.NoError(t, err)

	got, err := Load(tmpDir)

	require.NoError(t, err)
	assert.Equal(t, DefaultAgentImage, got.Images.Agent)
	assert.Equal(t, DefaultGatewayImage, got.Images.Gateway)
	assert.Equal(t, DefaultGitHubMCPImage, got.Images.GitHubMCP)
}

func TestLoad_PartialGatewayOnly(t *testing.T) {
	tmpDir := t.TempDir()

	configYAML := `images:
  gateway: my-gateway:latest
`
	err := os.WriteFile(filepath.Join(tmpDir, "config.yaml"), []byte(configYAML), 0o644)
	require.NoError(t, err)

	got, err := Load(tmpDir)

	require.NoError(t, err)
	assert.Equal(t, DefaultAgentImage, got.Images.Agent)
	assert.Equal(t, "my-gateway:latest", got.Images.Gateway)
}

func TestLoad_MCPServers(t *testing.T) {
	tmpDir := t.TempDir()

	configYAML := `mcp_servers:
  - name: vercel
    type: http
    url: https://mcp.vercel.com
    headers:
      Authorization: "Bearer ${VERCEL_TOKEN}"
  - name: local
    type: stdio
    command: my-mcp
    args: ["--flag"]
    env:
      API_KEY: "${MY_KEY}"
`
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "config.yaml"), []byte(configYAML), 0o644))

	got, err := Load(tmpDir)
	require.NoError(t, err)
	require.Len(t, got.MCPServers, 2)

	assert.Equal(t, "vercel", got.MCPServers[0].Name)
	assert.Equal(t, "https://mcp.vercel.com", got.MCPServers[0].URL)
	assert.Equal(t, "Bearer ${VERCEL_TOKEN}", got.MCPServers[0].Headers["Authorization"])
	assert.False(t, got.MCPServers[0].IsStdio())

	assert.Equal(t, "local", got.MCPServers[1].Name)
	assert.True(t, got.MCPServers[1].IsStdio())
	assert.Equal(t, []string{"--flag"}, got.MCPServers[1].Args)
}

// TestLoad_MCPServers_KubernetesNameAllowed verifies "kubernetes" is no longer
// reserved: the built-in integration that owned the name was removed, so users
// may name a custom server (e.g. the first-party k8s-mcp image) "kubernetes".
func TestLoad_MCPServers_KubernetesNameAllowed(t *testing.T) {
	tmpDir := t.TempDir()
	configYAML := `mcp_servers:
  - name: kubernetes
    type: container
    scope: global
    image: ghcr.io/michael-freling/claude-forge-k8s-mcp:latest
    port: 8080
`
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "config.yaml"), []byte(configYAML), 0o644))

	got, err := Load(tmpDir)
	require.NoError(t, err)
	require.Len(t, got.MCPServers, 1)
	assert.Equal(t, "kubernetes", got.MCPServers[0].Name)
}

func TestLoad_MCPServers_ValidationErrors(t *testing.T) {
	tests := []struct {
		name        string
		configYAML  string
		errContains string
	}{
		{
			name:        "missing name",
			configYAML:  "mcp_servers:\n  - url: https://example.com\n",
			errContains: "name is required",
		},
		{
			name:        "reserved name",
			configYAML:  "mcp_servers:\n  - name: github\n    url: https://example.com\n",
			errContains: "reserved",
		},
		{
			name:        "duplicate name",
			configYAML:  "mcp_servers:\n  - name: a\n    url: https://a.com\n  - name: a\n    url: https://b.com\n",
			errContains: "duplicate name",
		},
		{
			name:        "remote without url",
			configYAML:  "mcp_servers:\n  - name: a\n    type: http\n",
			errContains: "url is required",
		},
		{
			name:        "stdio without command",
			configYAML:  "mcp_servers:\n  - name: a\n    type: stdio\n",
			errContains: "command is required",
		},
		{
			name:        "invalid type",
			configYAML:  "mcp_servers:\n  - name: a\n    type: grpc\n    url: https://a.com\n",
			errContains: "type must be",
		},
		{
			name:        "oauth on stdio server",
			configYAML:  "mcp_servers:\n  - name: a\n    type: stdio\n    command: x\n    oauth: true\n",
			errContains: "oauth is only valid",
		},
		{
			name:        "container missing image and command",
			configYAML:  "mcp_servers:\n  - name: a\n    type: container\n    port: 8080\n",
			errContains: "image is required for a container server",
		},
		{
			name:        "container native missing port",
			configYAML:  "mcp_servers:\n  - name: a\n    type: container\n    image: img:1\n",
			errContains: "port is required",
		},
		{
			name:        "container name not a dns label",
			configYAML:  "mcp_servers:\n  - name: My_Server\n    type: container\n    image: img:1\n    port: 8080\n",
			errContains: "DNS label",
		},
		{
			name:        "container name trailing hyphen",
			configYAML:  "mcp_servers:\n  - name: srv-\n    type: container\n    image: img:1\n    port: 8080\n",
			errContains: "start or end with a hyphen",
		},
		{
			name:        "container name too long",
			configYAML:  "mcp_servers:\n  - name: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n    type: container\n    image: img:1\n    port: 8080\n",
			errContains: "1-63 characters",
		},
		{
			name:        "scope on non-container server",
			configYAML:  "mcp_servers:\n  - name: a\n    type: http\n    url: https://a.com\n    scope: global\n",
			errContains: "scope is only valid for container servers",
		},
		{
			name:        "invalid scope value",
			configYAML:  "mcp_servers:\n  - name: a\n    type: container\n    image: img:1\n    port: 8080\n    scope: cluster\n",
			errContains: "scope must be",
		},
		{
			name:        "oauth on container server",
			configYAML:  "mcp_servers:\n  - name: a\n    type: container\n    image: img:1\n    port: 8080\n    oauth: true\n",
			errContains: "oauth is only valid",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "config.yaml"), []byte(tt.configYAML), 0o644))

			_, err := Load(tmpDir)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.errContains)
		})
	}
}

func TestLoad_MCPServers_Container(t *testing.T) {
	tmpDir := t.TempDir()
	configYAML := `mcp_servers:
  - name: native
    type: container
    scope: session
    image: ghcr.io/x/mcp:1
    port: 9000
    path: /mcp
  - name: wrapped
    type: container
    command: my-mcp
    args: ["--flag"]
    mounts:
      - "~/.config/gcloud:/creds:ro"
`
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "config.yaml"), []byte(configYAML), 0o644))

	got, err := Load(tmpDir)
	require.NoError(t, err)
	require.Len(t, got.MCPServers, 2)

	assert.True(t, got.MCPServers[0].IsContainer())
	assert.False(t, got.MCPServers[0].IsWrappedStdio())
	assert.Equal(t, 9000, got.MCPServers[0].Port)

	assert.True(t, got.MCPServers[1].IsWrappedStdio())
	assert.Equal(t, []string{"~/.config/gcloud:/creds:ro"}, got.MCPServers[1].Mounts)

	// Explicit scope: session opts out of the default global scope.
	assert.False(t, got.MCPServers[0].IsGlobal())
	// No scope defaults to global.
	assert.True(t, got.MCPServers[1].IsGlobal())
}

func TestLoad_MCPServers_GlobalScope(t *testing.T) {
	tmpDir := t.TempDir()
	configYAML := `mcp_servers:
  - name: gcloud
    type: container
    scope: global
    command: npx
    args: ["-y", "@google-cloud/gcloud-mcp"]
`
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "config.yaml"), []byte(configYAML), 0o644))
	got, err := Load(tmpDir)
	require.NoError(t, err)
	require.Len(t, got.MCPServers, 1)
	assert.True(t, got.MCPServers[0].IsGlobal())
	assert.True(t, got.MCPServers[0].IsWrappedStdio())
}

func TestValidateAgentName(t *testing.T) {
	tests := []struct {
		name        string
		agent       string
		errContains string
	}{
		{name: "empty means unset", agent: ""},
		{name: "plain name", agent: "orchestrator"},
		{name: "plugin-scoped name", agent: "my-plugin:orchestrator"},
		{name: "leading hyphen", agent: "-p", errContains: "must not start with"},
		{name: "space", agent: "my agent", errContains: "whitespace"},
		{name: "tab", agent: "my\tagent", errContains: "whitespace"},
		{name: "newline", agent: "agent\n", errContains: "whitespace"},
		{name: "control character", agent: "agent\x00", errContains: "control"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateAgentName(tt.agent)
			if tt.errContains == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.errContains)
		})
	}
}

func TestLoad_OpenShell(t *testing.T) {
	tests := []struct {
		name    string
		yaml    string
		want    []string
		wantErr string
	}{
		{name: "push repos", yaml: "openshell:\n  image: img:1\n  github:\n    push_repos: [octo/demo, octo/.github]\n", want: []string{"octo/demo", "octo/.github"}},
		{name: "default", yaml: "", want: nil},
		{name: "invalid repo", yaml: "openshell:\n  github:\n    push_repos: [demo]\n", wantErr: "invalid repository"},
		{name: "git suffix", yaml: "openshell:\n  github:\n    push_repos: [octo/demo.git]\n", wantErr: "invalid repository"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(tt.yaml), 0o644))
			cfg, err := Load(dir)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.OpenShell.GitHub.PushRepos)
		})
	}
}

func TestLoad_OpenShellRepositoriesAndPlugins(t *testing.T) {
	tests := []struct {
		name      string
		yaml      string
		wantRepos []string
		// wantPlugins distinguishes nil (key absent) from an empty list.
		wantPlugins []string
		wantErr     string
	}{
		{name: "absent", yaml: "openshell:\n  image: img:1\n"},
		{name: "explicit empty plugins", yaml: "openshell:\n  plugins: []\n", wantPlugins: []string{}},
		{
			name:        "lists",
			yaml:        "openshell:\n  repositories: [octo/demo, octo/.github]\n  plugins: [a@m1, b-c@m-2]\n",
			wantRepos:   []string{"octo/demo", "octo/.github"},
			wantPlugins: []string{"a@m1", "b-c@m-2"},
		},
		{name: "invalid repository", yaml: "openshell:\n  repositories: [demo]\n", wantErr: "openshell.repositories: invalid repository"},
		{name: "repository git suffix", yaml: "openshell:\n  repositories: [octo/demo.git]\n", wantErr: "invalid repository"},
		{name: "plugin without marketplace", yaml: "openshell:\n  plugins: [demo]\n", wantErr: "openshell.plugins: invalid plugin"},
		{name: "plugin with space", yaml: "openshell:\n  plugins: [\"a b@m\"]\n", wantErr: "invalid plugin"},
		{name: "plugin with two markers", yaml: "openshell:\n  plugins: [a@b@c]\n", wantErr: "invalid plugin"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(tt.yaml), 0o644))
			cfg, err := Load(dir)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantRepos, cfg.OpenShell.Repositories)
			assert.Equal(t, tt.wantPlugins, cfg.OpenShell.Plugins)
			assert.Equal(t, tt.wantPlugins == nil, cfg.OpenShell.Plugins == nil, "nil and empty plugin lists mean different things")
		})
	}
}

func TestValidateGitHubRepo(t *testing.T) {
	tests := []struct {
		repo    string
		wantErr bool
	}{
		{repo: "octo/demo"},
		{repo: "octo/.github"},
		{repo: "demo", wantErr: true},
		{repo: "octo/demo.git", wantErr: true},
		{repo: "-octo/demo", wantErr: true},
		{repo: "octo/de/mo", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.repo, func(t *testing.T) {
			err := ValidateGitHubRepo(tt.repo)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestLoad_OpenShellMountCurrentDir(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want bool
	}{
		{name: "absent means on", yaml: "openshell:\n  image: img:1\n", want: true},
		{name: "explicit true", yaml: "openshell:\n  mount_current_dir: true\n", want: true},
		{name: "explicit false", yaml: "openshell:\n  mount_current_dir: false\n", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(tt.yaml), 0o644))
			cfg, err := Load(dir)
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.OpenShell.MountsCurrentDir())
		})
	}
	assert.True(t, DefaultConfig().OpenShell.MountsCurrentDir())
}

func TestLoad_OpenShellUploads(t *testing.T) {
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	tests := []struct {
		name    string
		yaml    string
		want    []OpenShellUpload // with "CONFIG" replaced by the config dir
		wantErr string
	}{
		{name: "absent", yaml: "openshell:\n  image: img:1\n"},
		{
			name: "tilde source and target",
			yaml: "openshell:\n  uploads:\n    - source: ~/.kube/claude-forge-sandbox.yaml\n      target: ~/.kube/config\n",
			want: []OpenShellUpload{{Source: filepath.Join(home, ".kube/claude-forge-sandbox.yaml"), Target: "/home/user/.kube/config"}},
		},
		{
			name: "relative source and absolute target",
			yaml: "openshell:\n  uploads:\n    - source: files/token\n      target: /home/user/.config/x/token\n",
			want: []OpenShellUpload{{Source: "CONFIG/files/token", Target: "/home/user/.config/x/token"}},
		},
		{
			name: "target is cleaned",
			yaml: "openshell:\n  uploads:\n    - source: /etc/hosts\n      target: ~/a/../b//c\n",
			want: []OpenShellUpload{{Source: "/etc/hosts", Target: "/home/user/b/c"}},
		},
		{name: "missing source", yaml: "openshell:\n  uploads:\n    - target: ~/x\n", wantErr: "openshell.uploads[0]: source is required"},
		{name: "missing target", yaml: "openshell:\n  uploads:\n    - source: /etc/hosts\n", wantErr: "target is required"},
		{name: "relative target", yaml: "openshell:\n  uploads:\n    - source: /etc/hosts\n      target: .kube/config\n", wantErr: "must start with ~/ or /"},
		{name: "outside home", yaml: "openshell:\n  uploads:\n    - source: /etc/hosts\n      target: /etc/hosts\n", wantErr: "inside the sandbox home"},
		{name: "escapes home", yaml: "openshell:\n  uploads:\n    - source: /etc/hosts\n      target: ~/../../etc/passwd\n", wantErr: "inside the sandbox home"},
		{name: "home itself", yaml: "openshell:\n  uploads:\n    - source: /etc/hosts\n      target: \"~\"\n", wantErr: "inside the sandbox home"},
		{name: "second entry", yaml: "openshell:\n  uploads:\n    - source: /etc/hosts\n      target: ~/ok\n    - source: /etc/hosts\n      target: /tmp/x\n", wantErr: "openshell.uploads[1]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(tt.yaml), 0o644))
			cfg, err := Load(dir)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			for i := range tt.want {
				tt.want[i].Source = strings.Replace(tt.want[i].Source, "CONFIG", dir, 1)
			}
			assert.Equal(t, tt.want, cfg.OpenShell.Uploads)
		})
	}
}
