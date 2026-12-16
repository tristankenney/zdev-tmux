// Command zdev-centre is the command-centre day view; see
// docs/design/command-centre.md, "The day view".
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/tristankenney/zdev/zdevd/internal/config"
	"github.com/tristankenney/zdev/zdevd/internal/platform"
	"github.com/tristankenney/zdev/zdevd/internal/proto"
	"github.com/tristankenney/zdev/zdevd/internal/socket"
)

func main() {
	os.Exit(run())
}

func run() int {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	config.ApplyUserEnv()

	socketPath := platform.ResolveSocketPath()
	snap, err := pollSnapshot(ctx, socketPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "zdev-centre: %v\n", err)
		return 1
	}
	if snap.Schema != proto.SchemaVersion {
		fmt.Fprintf(os.Stderr, "zdev-centre: schema mismatch: got %q, want %q (rebuild zdev-centre)\n",
			snap.Schema, proto.SchemaVersion)
		return 1
	}

	model := newCentreModel(ctx, socketPath, snap)
	if dir, err := os.UserCacheDir(); err == nil {
		model.cachePath = filepath.Join(dir, "zdev", "centre-digest.json")
		model.restoreDigest()
	}
	p := tea.NewProgram(model, tea.WithAltScreen(), tea.WithContext(ctx))
	// A popup torn down by tmux mid-session (a jump's switch-client, a
	// detach) is "the popup closed", not a failure.
	_, _ = p.Run()
	return 0
}

func pollSnapshot(ctx context.Context, socketPath string) (*proto.Snapshot, error) {
	dctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	snap, conn, err := socket.Subscribe(dctx, socketPath, "", "")
	if err != nil {
		return nil, err
	}
	_ = conn.Close()
	return snap, nil
}
