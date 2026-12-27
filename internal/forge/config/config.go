package config

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/michael-freling/claude-forge/internal/forge/layout"
	"github.com/michael-freling/claude-forge/internal/forge/openshell/spec"
)

const (
	// DefaultAgentImage is the default Docker image for the claude-forge agent.
	DefaultAgentImage = "ghcr.io/michael-freling/claude-forge-agent:latest"

	// DefaultGatewayImage is the default Docker image for the claude-forge gateway.
	DefaultGatewayImage = "ghcr.io/michael-freling/claude-forge-gateway:latest"

	// DefaultGitHubMCPImage is the default Docker image for the GitHub MCP sidecar.
	DefaultGitHubMCPImage = "ghcr.io/michael-freling/claude-forge-github-mcp:latest"

	// DefaultMCPWrapperImage is the default base image used to wrap a stdio MCP
	// server command in a stdio→HTTP bridge (Node, so `npx -y supergateway` and
	// npx-based servers work out of the box). Override per-server via `image`
	// when the wrapped command needs a different runtime or extra CLIs.
	DefaultMCPWrapperImage = "node:22-slim"

	// DefaultMCPPort is the sidecar port used for wrapped stdio servers when the
	// server config does not specify one.
	DefaultMCPPort = 8080

	// DefaultMCPPath is the HTTP path a container MCP sidecar is reached at when
	// the server config does not specify one.
	DefaultMCPPath = "/mcp"
)

// Config holds the claude-forge configuration.
type Config struct {
	Images     ImagesConfig      `yaml:"images"`
	Defaults   DefaultsConfig    `yaml:"defaults"`
	Docker     DockerConfig      `yaml:"docker"`
	MCPServers []MCPServerConfig `yaml:"mcp_servers"`
	OpenShell  OpenShellConfig   `yaml:"openshell"`
}

// OpenShellConfig configures `claude-forge openshell` sessions, which run in
// OpenShell sandboxes instead of Docker containers: no gateway or git proxy,
// the start directory bind-mounted unless MountCurrentDir is false, and
// network access from a generated sandbox policy.
type OpenShellConfig struct {
	// Gateway selects the OpenShell gateway (default: the CLI's active one).
	Gateway string `yaml:"gateway"`
	// Image is the sandbox image (default: images.agent).
	Image  string                `yaml:"image"`
	GitHub OpenShellGitHubConfig `yaml:"github"`
	// Repositories (owner/name) are cloned into the workspace when a sandbox
	// is created.
	Repositories []string `yaml:"repositories"`
	// Plugins (name@marketplace) are installed when a sandbox is created.
	// Nil (the key is absent) installs the plugins enabled on the host; an
	// empty list installs none.
	Plugins []string `yaml:"plugins"`
	// Policy extends the generated sandbox policy: extra allowed and
	// read-only hosts, and built-in groups to drop.
	Policy spec.PolicyConfig `yaml:"policy"`
	// PolicyFile is a full OpenShell policy used verbatim instead of the
	// generated one. Load expands a leading ~ and resolves a relative path
	// against the config directory, so it is absolute afterwards. It cannot
	// be combined with Policy.
	PolicyFile string `yaml:"policy_file"`
	// MountCurrentDir bind-mounts the directory 'openshell start' runs from
	// into the new sandbox's workspace, read-write. Nil (the key is absent)
	// means true; see MountsCurrentDir. The gateway must allow bind mounts.
	MountCurrentDir *bool `yaml:"mount_current_dir"`
	// Uploads are host files copied into every sandbox on start and again on
	// every connect, such as a kubeconfig scoped for the agent. Load resolves
	// each Source to an absolute host path and each Target to an absolute path
	// under the sandbox home.
	Uploads []OpenShellUpload `yaml:"uploads"`
}

// OpenShellUpload is a host file copied into sandboxes.
type OpenShellUpload struct {
	// Source is the host file. A leading ~ is the host home directory; a
	// relative path is relative to the config directory.
	Source string `yaml:"source"`
	// Target is where the file goes in the sandbox: ~/... or an absolute path,
	// either way inside the sandbox home (layout.Home).
	Target string `yaml:"target"`
}

// MountsCurrentDir reports whether 'openshell start' mounts the current
// directory: openshell.mount_current_dir, true when it is not set.
func (c OpenShellConfig) MountsCurrentDir() bool {
	return c.MountCurrentDir == nil || *c.MountCurrentDir
}

// OpenShellGitHubConfig configures GitHub access from OpenShell sandboxes.
type OpenShellGitHubConfig struct {
	// PushRepos limits git push and GitHub REST API writes to these
	// repositories (owner/name). Empty allows whatever the GitHub token
	// allows. Reading and cloning any repository is always allowed.
	PushRepos []string `yaml:"push_repos"`
}

// githubRepoPattern matches a GitHub owner/name.
var githubRepoPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}$`)

// pluginPattern matches a Claude Code plugin ID, name@marketplace.
var pluginPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+$`)

// ValidateGitHubRepo checks a GitHub repository reference (owner/name).
func ValidateGitHubRepo(repo string) error {
	if !githubRepoPattern.MatchString(repo) || strings.HasSuffix(repo, ".git") {
		return fmt.Errorf("invalid repository %q: use owner/name", repo)
	}
	return nil
}

// loadOpenShell resolves openshell.policy_file and validates the openshell
// section.
func loadOpenShell(c *OpenShellConfig, configDir string) error {
	if c.PolicyFile != "" {
		path, err := resolvePath(c.PolicyFile, configDir)
		if err != nil {
			return fmt.Errorf("openshell.policy_file: %w", err)
		}
		c.PolicyFile = path
	}
	for i := range c.Uploads {
		if err := resolveUpload(&c.Uploads[i], configDir); err != nil {
			return fmt.Errorf("openshell.uploads[%d]: %w", i, err)
		}
	}
	return validateOpenShell(*c)
}

// resolveUpload makes an upload's Source an absolute host path and its Target
// an absolute path under the sandbox home. Whether Source exists is checked
// when it is uploaded, so a missing file only warns.
func resolveUpload(u *OpenShellUpload, configDir string) error {
	if strings.TrimSpace(u.Source) == "" {
		return fmt.Errorf("source is required")
	}
	source, err := resolvePath(u.Source, configDir)
	if err != nil {
		return err
	}
	u.Source = source

	target := strings.TrimSpace(u.Target)
	switch {
	case target == "":
		return fmt.Errorf("target is required")
	case target == "~" || strings.HasPrefix(target, "~/"):
		target = layout.Home + strings.TrimPrefix(target, "~")
	case !strings.HasPrefix(target, "/"):
		return fmt.Errorf("target %q must start with ~/ or /", u.Target)
	}
	target = path.Clean(target)
	if !strings.HasPrefix(target, layout.Home+"/") {
		return fmt.Errorf("target %q must be a file inside the sandbox home (%s)", u.Target, layout.Home)
	}
	u.Target = target
	return nil
}

// resolvePath expands a leading ~ to the home directory and makes a relative
// path relative to configDir.
func resolvePath(path, configDir string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("failed to expand %q: %w", path, err)
		}
		path = filepath.Join(home, strings.TrimPrefix(path, "~"))
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(configDir, path)
	}
	return path, nil
}

// validatePolicyFile checks that a policy file exists and is a YAML mapping.
// OpenShell validates its contents when a sandbox is created.
func validatePolicyFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read policy file: %w", err)
	}
	var policy map[string]any
	if err := yaml.Unmarshal(data, &policy); err != nil {
		return fmt.Errorf("failed to parse policy file %s: %w", path, err)
	}
	if len(policy) == 0 {
		return fmt.Errorf("policy file %s is empty", path)
	}
	return nil
}

func validateOpenShell(c OpenShellConfig) error {
	if c.PolicyFile != "" {
		if !c.Policy.IsEmpty() {
			return fmt.Errorf("openshell.policy_file replaces the generated policy and cannot be combined with openshell.policy: put the extra hosts in the policy file")
		}
		if err := validatePolicyFile(c.PolicyFile); err != nil {
			return fmt.Errorf("openshell.policy_file: %w", err)
		}
	}
	if err := c.Policy.Validate(); err != nil {
		return fmt.Errorf("openshell.policy.%w", err)
	}
	for _, r := range c.GitHub.PushRepos {
		if err := ValidateGitHubRepo(r); err != nil {
			return fmt.Errorf("openshell.github.push_repos: %w", err)
		}
	}
	for _, r := range c.Repositories {
		if err := ValidateGitHubRepo(r); err != nil {
			return fmt.Errorf("openshell.repositories: %w", err)
		}
	}
	for _, p := range c.Plugins {
		if !pluginPattern.MatchString(p) {
			return fmt.Errorf("openshell.plugins: invalid plugin %q: use name@marketplace", p)
		}
	}
	return nil
}

// MCPServerConfig configures a custom MCP server exposed to the agent.
//
// It is intentionally general and covers every way an MCP server can run:
//
//   - "http"/"sse": a remote endpoint reached over the network (e.g. a hosted
//     Vercel MCP server). Set URL (and optionally Headers, or OAuth).
//   - "stdio": a command launched by Claude Code inside the agent container.
//     Set Command (and optionally Args, Env). The command must exist in the
//     agent image.
//   - "container": a server claude-forge runs as a per-session sidecar
//     container on the session network, reached over HTTP at
//     http://<name>:<port><path>. Either the Image serves MCP over HTTP
//     directly (set Image + Port), or a stdio Command is wrapped in a
//     stdio→HTTP bridge (set Command; Image defaults to a Node base image).
//
// String values in URL, Headers, Command, Args, Env, and Mounts support ${VAR}
// expansion against the host environment at session start, so secrets such as
// API tokens can be referenced without being committed to config.yaml.
type MCPServerConfig struct {
	// Name is the identifier Claude Code uses for the server (must be unique).
	// For "container" servers it also becomes the sidecar's network alias, so
	// it must be a valid DNS label.
	Name string `yaml:"name"`
	// Type is the MCP transport: "http" (default) or "sse" for remote servers,
	// "stdio" for command-based servers run in the agent, or "container" for a
	// sidecar container. It is inferred when omitted: "stdio" if Command is set,
	// otherwise "http".
	Type string `yaml:"type"`

	// Remote (http/sse) fields.
	URL     string            `yaml:"url"`
	Headers map[string]string `yaml:"headers"`

	// OAuth marks a remote server that authenticates via an interactive OAuth
	// flow (rather than a static token in Headers). OAuth cannot complete inside
	// the headless container, so the token must be obtained once on the host
	// (its tokens live in ~/.claude/.credentials.json, which is mounted into the
	// container). When set, claude-forge preflights the token at session start
	// and warns if it is missing or expired.
	OAuth bool `yaml:"oauth"`

	// Stdio / wrapped-command fields. For "stdio" the command runs in the agent
	// container; for "container" it is wrapped in a stdio→HTTP bridge sidecar.
	Command string            `yaml:"command"`
	Args    []string          `yaml:"args"`
	Env     map[string]string `yaml:"env"`

	// Container (sidecar) fields.
	Image  string   `yaml:"image"`  // sidecar image; defaults to the Node wrapper image for wrapped commands
	Port   int      `yaml:"port"`   // container port serving MCP over HTTP
	Path   string   `yaml:"path"`   // HTTP path; defaults to /mcp
	Mounts []string `yaml:"mounts"` // host:container[:ro] bind mounts for the sidecar

	// Scope controls how a container server's instance is reused:
	//   "global" (default) — a single shared instance reused across all
	//                         sessions, so N sessions don't spawn N copies.
	//                         Global servers are shared across
	//                         projects, outlive individual sessions, and are
	//                         managed via `mcp restart` rather than per-session
	//                         cleanup — so they must not depend on any one
	//                         session's or project's secrets.
	//   "session"          — one sidecar per session, torn down with it. Use for
	//                         servers that need per-session/per-project isolation.
	Scope string `yaml:"scope"`
}

// reservedMCPNames are server names owned by claude-forge's built-in
// integrations; a custom server may not shadow them. Only "github" is
// built in — any other name (including "kubernetes", whose built-in
// integration was removed) is free for custom servers.
var reservedMCPNames = map[string]bool{
	"github": true,
}

// IsContainer reports whether claude-forge runs the server as a sidecar container.
func (m MCPServerConfig) IsContainer() bool {
	return m.Type == "container"
}

// IsStdio reports whether the server is launched as a command inside the agent
// container (stdio transport) rather than reached as a remote endpoint or run
// as a sidecar.
func (m MCPServerConfig) IsStdio() bool {
	return m.Type == "stdio" || (m.Type == "" && m.Command != "")
}

// IsWrappedStdio reports whether a container server wraps a stdio command in a
// stdio→HTTP bridge (as opposed to an image that serves MCP over HTTP itself).
func (m MCPServerConfig) IsWrappedStdio() bool {
	return m.IsContainer() && m.Command != ""
}

// IsGlobal reports whether a container server runs as a single shared instance
// reused across sessions rather than a per-session sidecar. Global is the
// default scope for container servers; only an explicit "session" opts out.
func (m MCPServerConfig) IsGlobal() bool {
	return m.IsContainer() && m.Scope != "session"
}

// validateMCPServers checks that every configured custom MCP server is
// well-formed: named, uniquely named, not shadowing a built-in, and carrying
// the fields its transport requires.
func validateMCPServers(servers []MCPServerConfig) error {
	seen := make(map[string]bool, len(servers))
	for i, s := range servers {
		if s.Name == "" {
			return fmt.Errorf("mcp_servers[%d]: name is required", i)
		}
		if reservedMCPNames[s.Name] {
			return fmt.Errorf("mcp_servers[%d]: name %q is reserved for a built-in server", i, s.Name)
		}
		if seen[s.Name] {
			return fmt.Errorf("mcp_servers[%d]: duplicate name %q", i, s.Name)
		}
		seen[s.Name] = true

		if s.Scope != "" && !s.IsContainer() {
			return fmt.Errorf("mcp_servers[%q]: scope is only valid for container servers", s.Name)
		}

		switch {
		case s.IsContainer():
			if s.OAuth {
				return fmt.Errorf("mcp_servers[%q]: oauth is only valid for http/sse servers", s.Name)
			}
			if s.Scope != "" && s.Scope != "session" && s.Scope != "global" {
				return fmt.Errorf("mcp_servers[%q]: scope must be \"session\" or \"global\", got %q", s.Name, s.Scope)
			}
			// The name becomes the sidecar's DNS alias and URL host.
			if err := validateDNSLabel(s.Name); err != nil {
				return fmt.Errorf("mcp_servers[%q]: %w", s.Name, err)
			}
			if s.Command == "" {
				// Native image that serves MCP over HTTP itself.
				if s.Image == "" {
					return fmt.Errorf("mcp_servers[%q]: image is required for a container server (or set command to wrap a stdio server)", s.Name)
				}
				if s.Port <= 0 {
					return fmt.Errorf("mcp_servers[%q]: port is required for a container server that serves HTTP", s.Name)
				}
			}
		case s.IsStdio():
			if s.Command == "" {
				return fmt.Errorf("mcp_servers[%q]: command is required for a stdio server", s.Name)
			}
			if s.OAuth {
				return fmt.Errorf("mcp_servers[%q]: oauth is only valid for http/sse servers", s.Name)
			}
		default:
			if s.URL == "" {
				return fmt.Errorf("mcp_servers[%q]: url is required for an http/sse server", s.Name)
			}
			if s.Type != "" && s.Type != "http" && s.Type != "sse" {
				return fmt.Errorf("mcp_servers[%q]: type must be \"http\", \"sse\", \"stdio\", or \"container\", got %q", s.Name, s.Type)
			}
		}
	}
	return nil
}

// validateDNSLabel checks that s is a valid RFC 1123 DNS label (lowercase
// alphanumerics and hyphens, not starting or ending with a hyphen, at most 63
// characters) so it can be used as a Docker network alias and URL host.
func validateDNSLabel(s string) error {
	if len(s) == 0 || len(s) > 63 {
		return fmt.Errorf("name must be 1-63 characters to be used as a container hostname")
	}
	for i, r := range s {
		isLower := r >= 'a' && r <= 'z'
		isDigit := r >= '0' && r <= '9'
		if !isLower && !isDigit && r != '-' {
			return fmt.Errorf("name must be a DNS label (lowercase letters, digits, hyphens) to be used as a container hostname")
		}
		if r == '-' && (i == 0 || i == len(s)-1) {
			return fmt.Errorf("name must not start or end with a hyphen to be used as a container hostname")
		}
	}
	return nil
}

// ImagesConfig holds Docker image configuration.
type ImagesConfig struct {
	Agent     string `yaml:"agent"`
	Gateway   string `yaml:"gateway"`
	GitHubMCP string `yaml:"github_mcp"`
}

// DefaultsConfig holds default behavior configuration.
type DefaultsConfig struct {
	SkipPermissions bool `yaml:"skip_permissions"`
	Worktree        bool `yaml:"worktree"`
	// Agent is the Claude Code main-thread agent for every session (passed as
	// `claude --agent <name>`), e.g. "my-plugin:orchestrator". Empty leaves
	// Claude Code's default. The per-session --agent flag overrides it.
	Agent string `yaml:"agent"`
}

// ValidateAgentName checks that name can be passed to Claude Code as the
// value of --agent. An empty name means "no agent" and is valid. A name must
// not contain whitespace or control characters (agent names are single
// tokens such as "orchestrator" or "plugin:orchestrator") and must not start
// with "-", which Claude Code would parse as another flag.
func ValidateAgentName(name string) error {
	if name == "" {
		return nil
	}
	if strings.HasPrefix(name, "-") {
		return fmt.Errorf("agent name %q must not start with \"-\"", name)
	}
	for _, r := range name {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return fmt.Errorf("agent name %q must not contain whitespace or control characters", name)
		}
	}
	return nil
}

// DockerConfig holds Docker-in-Docker (DinD) configuration for the agent.
//
// When enabled, a dedicated dockerd runs inside the agent container so the
// agent can build and run its own containers. The host Docker socket is never
// mounted: the in-container daemon is fully separate, so the agent cannot see,
// inspect, start, or stop containers belonging to the host, to claude-forge
// itself, or to other sessions. Enabling this runs the agent container with
// --privileged (required for a nested dockerd), which weakens the
// container-to-host boundary — leave it disabled unless sessions need Docker.
type DockerConfig struct {
	Enabled bool `yaml:"enabled"`
}

// DefaultConfig returns a Config with all defaults applied.
func DefaultConfig() *Config {
	return &Config{
		Images: ImagesConfig{
			Agent:     DefaultAgentImage,
			Gateway:   DefaultGatewayImage,
			GitHubMCP: DefaultGitHubMCPImage,
		},
	}
}

// Load reads config from configDir/config.yaml.
// Returns default config if file doesn't exist.
// configDir parameter allows overriding the config directory for testing.
func Load(configDir string) (*Config, error) {
	configPath := filepath.Join(configDir, "config.yaml")

	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return DefaultConfig(), nil
		}
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	cfg := DefaultConfig()
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config file: %w", err)
	}

	// Fill in defaults for empty values
	if cfg.Images.Agent == "" {
		cfg.Images.Agent = DefaultAgentImage
	}
	if cfg.Images.Gateway == "" {
		cfg.Images.Gateway = DefaultGatewayImage
	}
	if cfg.Images.GitHubMCP == "" {
		cfg.Images.GitHubMCP = DefaultGitHubMCPImage
	}

	if err := validateMCPServers(cfg.MCPServers); err != nil {
		return nil, err
	}
	if err := loadOpenShell(&cfg.OpenShell, configDir); err != nil {
		return nil, err
	}
	if err := ValidateAgentName(cfg.Defaults.Agent); err != nil {
		return nil, fmt.Errorf("defaults.agent: %w", err)
	}

	return cfg, nil
}
