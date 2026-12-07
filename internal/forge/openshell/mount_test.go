package openshell

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/michael-freling/claude-forge/internal/forge/layout"
	"github.com/michael-freling/claude-forge/internal/forge/openshell/spec"
)

func TestCurrentDirMount(t *testing.T) {
	root := t.TempDir()
	root, err := filepath.EvalSymlinks(root)
	require.NoError(t, err)
	home := filepath.Join(root, "home", "octo")
	project := filepath.Join(home, "src", "my-blog")
	plain := filepath.Join(root, "data", "notes") // not under home, not a git repo
	require.NoError(t, os.MkdirAll(project, 0o755))
	require.NoError(t, os.MkdirAll(plain, 0o755))
	link := filepath.Join(root, "link")
	require.NoError(t, os.Symlink(project, link))

	tests := []struct {
		name    string
		dir     string
		home    string
		want    *Mount
		wantErr string
	}{
		{name: "project under home", dir: project, home: home,
			want: &Mount{Source: project, Target: layout.Workspace + "/my-blog"}},
		{name: "plain directory", dir: plain, home: home,
			want: &Mount{Source: plain, Target: layout.Workspace + "/notes"}},
		{name: "symlink resolved", dir: link, home: home,
			want: &Mount{Source: project, Target: layout.Workspace + "/my-blog"}},
		{name: "no home known", dir: plain, home: "",
			want: &Mount{Source: plain, Target: layout.Workspace + "/notes"}},
		{name: "home itself", dir: home, home: home, wantErr: "is the home directory or contains it"},
		{name: "ancestor of home", dir: filepath.Join(root, "home"), home: home, wantErr: "--no-mount-current-dir"},
		{name: "filesystem root", dir: "/", home: home, wantErr: "refusing to mount /"},
		{name: "root without home", dir: "/", home: "", wantErr: "has no directory name"},
		{name: "missing", dir: filepath.Join(root, "missing"), home: home, wantErr: "failed to resolve the current directory"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CurrentDirMount(tt.dir, tt.home)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestDriverConfigJSON(t *testing.T) {
	got, err := driverConfigJSON(Mount{Source: "/host/my blog", Target: layout.Workspace + "/my blog"})
	require.NoError(t, err)
	var parsed map[string]struct {
		Mounts []map[string]any `json:"mounts"`
	}
	require.NoError(t, json.Unmarshal([]byte(got), &parsed))
	want := map[string]any{"type": "bind", "source": "/host/my blog", "target": layout.Workspace + "/my blog", "read_only": false}
	require.Len(t, parsed, len(mountDrivers))
	for _, driver := range mountDrivers {
		assert.Equal(t, []map[string]any{want}, parsed[driver].Mounts, driver)
	}
}

func TestMemoryWithMount(t *testing.T) {
	mount := &Mount{Source: "/home/octo/blog", Target: layout.Workspace + "/blog"}
	got := Memory("net", true, nil, mount)
	assert.Contains(t, got, "`"+mount.Target+"`: the user's directory `"+mount.Source+"`")
	assert.Contains(t, got, "never discard, reset or clean")
	assert.NotContains(t, got, "Nothing on\nthe user's machine is mounted")
	assert.Contains(t, got, "Outside\n`"+mount.Target+"`")

	without := Memory("net", true, nil, nil)
	assert.Contains(t, without, "Nothing on\nthe user's machine is mounted here")
	assert.Contains(t, without, "The user sees\nyour work through what you push")
}

func TestStageHomeMountMarker(t *testing.T) {
	host := t.TempDir()
	mount := &Mount{Source: "/home/octo/blog", Target: layout.Workspace + "/blog"}

	stage := t.TempDir()
	require.NoError(t, StageHome(stage, HomeOptions{ClaudeDir: host, ConfigDir: host, HomeDir: host, Mount: mount}))
	data, err := os.ReadFile(filepath.Join(stage, mountMarker))
	require.NoError(t, err)
	var got Mount
	require.NoError(t, json.Unmarshal(data, &got))
	assert.Equal(t, *mount, got)
	memory, err := os.ReadFile(filepath.Join(stage, ".claude", "CLAUDE.md"))
	require.NoError(t, err)
	assert.Contains(t, string(memory), mount.Source)

	none := t.TempDir()
	require.NoError(t, StageHome(none, HomeOptions{ClaudeDir: host, ConfigDir: host, HomeDir: host}))
	assert.NoFileExists(t, filepath.Join(none, mountMarker))
}

func TestManagerStartWithMount(t *testing.T) {
	mount := &Mount{Source: "/host/blog", Target: layout.Workspace + "/blog"}
	markerDest := layout.Home + "/" + mountMarker

	t.Run("mounts and records the mount", func(t *testing.T) {
		f := newManagerFixture(t)
		f.runner.responses["sandbox list"] = sandboxListJSON()

		require.NoError(t, f.m.Start(context.Background(), StartOptions{Name: "demo", Mount: mount}))
		create := f.runner.find("sandbox create")
		require.Len(t, create, 1)
		args := create[0].Args
		i := indexOf(args, "--driver-config-json")
		require.GreaterOrEqual(t, i, 0)
		want, err := driverConfigJSON(*mount)
		require.NoError(t, err)
		assert.Equal(t, want, args[i+1])
		assert.Less(t, i, indexOf(args, "--"), "the driver config must come before the command")
		assert.Len(t, f.runner.find("sandbox exec -n demo --no-tty -- test -d "+mount.Target), 1)
		assert.Contains(t, uploadDests(f.runner, "demo"), markerDest)
		assert.Contains(t, f.out.String(), "Mounting /host/blog at "+mount.Target)
	})

	t.Run("driver ignored the mount", func(t *testing.T) {
		f := newManagerFixture(t)
		f.runner.responses["sandbox list"] = sandboxListJSON()
		f.runner.failures["sandbox exec -n demo --no-tty -- test -d"] = errFake

		require.NoError(t, f.m.Start(context.Background(), StartOptions{Name: "demo", Mount: mount}))
		assert.Contains(t, f.out.String(), "is not mounted in sandbox demo")
		assert.NotContains(t, uploadDests(f.runner, "demo"), markerDest)
	})

	t.Run("create failure explains the gateway setup", func(t *testing.T) {
		f := newManagerFixture(t)
		f.runner.responses["sandbox list"] = sandboxListJSON()
		f.runner.failures["sandbox create"] = errFake

		err := f.m.Start(context.Background(), StartOptions{Name: "demo", Mount: mount})
		require.ErrorIs(t, err, errFake)
		assert.Contains(t, err.Error(), "enable_bind_mounts = true")
		assert.Contains(t, err.Error(), "--no-mount-current-dir")
	})

	t.Run("create failure without a mount is unchanged", func(t *testing.T) {
		f := newManagerFixture(t)
		f.runner.responses["sandbox list"] = sandboxListJSON()
		f.runner.failures["sandbox create"] = errFake

		err := f.m.Start(context.Background(), StartOptions{Name: "demo"})
		require.ErrorIs(t, err, errFake)
		assert.NotContains(t, err.Error(), "enable_bind_mounts")
		assert.NotContains(t, strings.Join(f.runner.find("sandbox create")[0].Args, " "), "--driver-config-json")
	})
}

func TestManagerConnectMount(t *testing.T) {
	markerDest := layout.Home + "/" + mountMarker
	catPrefix := "sandbox exec -n demo --no-tty -- bash -c cat"

	tests := []struct {
		name       string
		marker     string
		fail       bool
		wantMarker bool
		wantWarn   bool
	}{
		{name: "recorded mount", marker: `{"source":"/host/blog","target":"` + layout.Workspace + `/blog"}` + "\n", wantMarker: true},
		{name: "no marker", marker: ""},
		{name: "unreadable marker", marker: "not json", wantWarn: true},
		{name: "marker without target", marker: `{"source":"/host/blog"}`, wantWarn: true},
		{name: "exec fails", fail: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newManagerFixture(t)
			f.runner.responses["sandbox list"] = sandboxListJSON(sandboxJSON("demo", "Ready", true))
			f.runner.responses["provider get "+GitHubProviderName] = "ok"
			f.env[spec.EnvAnthropicAPIKey] = "key"
			if tt.fail {
				f.runner.failures[catPrefix] = errFake
			} else {
				f.runner.responses[catPrefix] = tt.marker
			}

			require.NoError(t, f.m.Connect(context.Background(), "demo", StartOptions{}))
			assert.Len(t, f.runner.find(catPrefix), 1)
			assert.Equal(t, tt.wantMarker, contains(uploadDests(f.runner, "demo"), markerDest))
			assert.Equal(t, tt.wantWarn, strings.Contains(f.out.String(), "ignoring an unreadable"))
		})
	}
}

func indexOf(args []string, s string) int {
	for i, a := range args {
		if a == s {
			return i
		}
	}
	return -1
}

func contains(list []string, s string) bool { return indexOf(list, s) >= 0 }

// uploadDests returns the destinations of the uploads into sandbox name.
func uploadDests(r *fakeRunner, name string) []string {
	var dests []string
	for _, u := range r.find("sandbox upload " + name) {
		dests = append(dests, u.Args[4])
	}
	return dests
}
