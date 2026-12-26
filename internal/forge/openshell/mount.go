package openshell

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/michael-freling/claude-forge/internal/forge/layout"
)

// Mount is a host directory bind-mounted read-write into a sandbox.
type Mount struct {
	// Source is the absolute host path. The gateway's container runtime
	// resolves it, so it must exist where that runtime runs (the same
	// machine for a local gateway).
	Source string `json:"source"`
	// Target is the path in the sandbox, under the workspace.
	Target string `json:"target"`
}

// mountDrivers are the OpenShell compute drivers whose driver_config accepts
// bind mounts in the same shape. The gateway forwards only the block keyed by
// its own driver and ignores the others, so sending both is safe; other
// drivers (vm, kubernetes) ignore the mount, which Start detects and reports.
var mountDrivers = []string{"docker", "podman"}

// mountMarker records the sandbox's mount in its home directory, so connect
// can describe it to the agent again: the mount is fixed when the sandbox is
// created, and connect cannot ask the gateway for it.
const mountMarker = ".claude-forge-mount.json"

// CurrentDirMount returns the mount for the host directory dir: it is
// mounted at <workspace>/<base name of dir>. Symlinks are resolved, since the
// container runtime needs the real path.
//
// The home directory and its ancestors are refused: mounting them would
// expose the whole home directory (SSH keys, credentials, the host's
// ~/.claude) to the sandbox.
func CurrentDirMount(dir, homeDir string) (*Mount, error) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve the current directory %s: %w", dir, err)
	}
	real, err = filepath.Abs(real)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve the current directory %s: %w", dir, err)
	}
	if homeDir != "" {
		if home, err := filepath.EvalSymlinks(homeDir); err == nil {
			homeDir = home
		}
		if rel, err := filepath.Rel(real, homeDir); err == nil && (rel == "." || !strings.HasPrefix(rel, "..")) {
			return nil, fmt.Errorf("refusing to mount %s into the sandbox: it is the home directory or contains it; "+
				"run from a project directory, or pass --no-mount-current-dir", real)
		}
	}
	base := filepath.Base(real)
	if base == "." || base == string(filepath.Separator) || base == ".." {
		return nil, fmt.Errorf("cannot mount %s into the sandbox: it has no directory name", real)
	}
	return &Mount{Source: real, Target: path.Join(layout.Workspace, base)}, nil
}

// driverConfigJSON is the --driver-config-json value that bind-mounts m.
func driverConfigJSON(m Mount) (string, error) {
	bind := map[string]any{
		"type":      "bind",
		"source":    m.Source,
		"target":    m.Target,
		"read_only": false,
	}
	config := map[string]any{}
	for _, driver := range mountDrivers {
		config[driver] = map[string]any{"mounts": []any{bind}}
	}
	data, err := json.Marshal(config)
	if err != nil {
		return "", fmt.Errorf("failed to encode the driver config: %w", err)
	}
	return string(data), nil
}

// mountSetupHint explains what a gateway needs for bind mounts. It is added
// to a failed sandbox create that asked for one.
const mountSetupHint = `The sandbox asked for a bind mount of the current directory (openshell.mount_current_dir,
on by default). The OpenShell gateway must allow it, in its gateway config:

  [openshell.drivers.docker]          # or [openshell.drivers.podman]
  allow_driver_config = true
  enable_bind_mounts = true

  [openshell.drivers.docker.resource_admission]
  enabled = false

Restart the gateway after changing it. To start without the mount, pass
--no-mount-current-dir or set openshell.mount_current_dir: false.`

// checkMount reports whether the mount target exists in the sandbox. A
// gateway whose driver does not take the docker/podman mount config (vm,
// kubernetes) creates the sandbox without it.
func (m *Manager) checkMount(ctx context.Context, name string, mount *Mount) bool {
	_, err := m.Client.Run(ctx, name, "", nil, "test", "-d", mount.Target)
	return err == nil
}

// readMount returns the mount recorded in the sandbox, or nil when there is
// none (a sandbox created without one, or by an older claude-forge).
func (m *Manager) readMount(ctx context.Context, name string) *Mount {
	out, err := m.Client.Run(ctx, name, "", nil, "bash", "-c", `cat "$1" 2>/dev/null || true`, "bash",
		path.Join(layout.Home, mountMarker))
	if err != nil {
		return nil
	}
	data := strings.TrimSpace(string(out))
	if data == "" {
		return nil
	}
	var mount Mount
	if err := json.Unmarshal([]byte(data), &mount); err != nil || mount.Target == "" {
		m.logf("Warning: ignoring an unreadable %s in sandbox %s", mountMarker, name)
		return nil
	}
	return &mount
}
