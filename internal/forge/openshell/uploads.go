package openshell

import (
	"context"
	"fmt"
	"os"
	"path"
	"strconv"
)

// uploadFiles copies openshell.uploads into the sandbox: on start, and again on
// every connect, so a rotated credential (such as a kubeconfig token) reaches
// existing sandboxes. Each file keeps its host permission bits, so a 0600
// kubeconfig stays 0600.
//
// A missing or unreadable source, or one that is not a regular file, only
// warns: one bad entry must not keep the session from starting. A failed
// upload into a running sandbox is an error, like the home upload.
func (m *Manager) uploadFiles(ctx context.Context, name string) error {
	for _, u := range m.Config.OpenShell.Uploads {
		info, err := os.Stat(u.Source)
		if err != nil {
			m.logf("Warning: openshell.uploads: skipping %s: %v", u.Source, err)
			continue
		}
		if !info.Mode().IsRegular() {
			m.logf("Warning: openshell.uploads: skipping %s: not a regular file", u.Source)
			continue
		}
		if _, err := m.Client.Run(ctx, name, "", nil, "mkdir", "-p", path.Dir(u.Target)); err != nil {
			return fmt.Errorf("failed to create %s in sandbox %s: %w", path.Dir(u.Target), name, err)
		}
		if err := m.Client.Upload(ctx, name, u.Source, u.Target); err != nil {
			return fmt.Errorf("failed to upload %s to sandbox %s: %w", u.Source, name, err)
		}
		mode := strconv.FormatUint(uint64(info.Mode().Perm()), 8)
		if _, err := m.Client.Run(ctx, name, "", nil, "chmod", mode, u.Target); err != nil {
			return fmt.Errorf("failed to set the mode of %s in sandbox %s: %w", u.Target, name, err)
		}
		m.logf("Uploaded %s to %s", u.Source, u.Target)
	}
	return nil
}
