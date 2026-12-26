package openshell

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/michael-freling/claude-forge/internal/forge/config"
	"github.com/michael-freling/claude-forge/internal/forge/openshell/spec"
)

func TestManagerUploadFiles(t *testing.T) {
	host := t.TempDir()
	kubeconfig := filepath.Join(host, "claude-forge-sandbox.yaml")
	require.NoError(t, os.WriteFile(kubeconfig, []byte("apiVersion: v1\n"), 0o600))
	script := filepath.Join(host, "tool.sh")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\n"), 0o755))
	uploads := []config.OpenShellUpload{
		{Source: kubeconfig, Target: "/home/user/.kube/config"},
		{Source: filepath.Join(host, "missing"), Target: "/home/user/missing"},
		{Source: host, Target: "/home/user/dir"},
		{Source: script, Target: "/home/user/bin/tool.sh"},
	}
	exec := "sandbox exec -n demo --no-tty -- "

	check := func(t *testing.T, f *managerFixture) {
		t.Helper()
		assert.Len(t, f.runner.find(exec+"mkdir -p /home/user/.kube"), 1)
		assert.Len(t, f.runner.find("sandbox upload demo "+kubeconfig+" /home/user/.kube/config"), 1)
		assert.Len(t, f.runner.find(exec+"chmod 600 /home/user/.kube/config"), 1, "a 0600 kubeconfig stays 0600")
		assert.Len(t, f.runner.find(exec+"chmod 755 /home/user/bin/tool.sh"), 1)
		assert.Empty(t, f.runner.find("sandbox upload demo "+filepath.Join(host, "missing")))
		assert.Empty(t, f.runner.find("sandbox upload demo "+host+" /home/user/dir"))
		out := f.out.String()
		assert.Contains(t, out, "skipping "+filepath.Join(host, "missing"))
		assert.Contains(t, out, "skipping "+host+": not a regular file")
		assert.Contains(t, out, "Uploaded "+kubeconfig+" to /home/user/.kube/config")
	}

	t.Run("start uploads them", func(t *testing.T) {
		f := newManagerFixture(t)
		f.runner.responses["sandbox list"] = sandboxListJSON()
		f.m.Config.OpenShell.Uploads = uploads
		require.NoError(t, f.m.Start(context.Background(), StartOptions{Name: "demo"}))
		check(t, f)
	})

	t.Run("connect uploads them again", func(t *testing.T) {
		f := newManagerFixture(t)
		f.runner.responses["sandbox list"] = sandboxListJSON(sandboxJSON("demo", "Ready", true))
		f.env[spec.EnvAnthropicAPIKey] = "key"
		f.m.Config.OpenShell.Uploads = uploads
		require.NoError(t, f.m.Connect(context.Background(), "demo", StartOptions{}))
		check(t, f)
	})

	t.Run("none configured", func(t *testing.T) {
		f := newManagerFixture(t)
		f.runner.responses["sandbox list"] = sandboxListJSON()
		require.NoError(t, f.m.Start(context.Background(), StartOptions{Name: "demo"}))
		assert.Empty(t, f.runner.find(exec+"chmod"))
	})

	failures := []struct {
		name, prefix, want string
	}{
		{"mkdir fails", exec + "mkdir -p /home/user/.kube", "failed to create /home/user/.kube"},
		{"upload fails", "sandbox upload demo " + kubeconfig, "failed to upload " + kubeconfig},
		{"chmod fails", exec + "chmod 600", "failed to set the mode of /home/user/.kube/config"},
	}
	for _, tt := range failures {
		t.Run(tt.name, func(t *testing.T) {
			f := newManagerFixture(t)
			f.runner.responses["sandbox list"] = sandboxListJSON()
			f.runner.failures[tt.prefix] = errFake
			f.m.Config.OpenShell.Uploads = uploads[:1]
			err := f.m.Start(context.Background(), StartOptions{Name: "demo"})
			require.ErrorIs(t, err, errFake)
			assert.Contains(t, err.Error(), tt.want)
			assert.Empty(t, f.runner.find("sandbox exec -n demo --tty"), "claude must not start after a failed upload")
		})
	}
}
