package server

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/nkurien/typewriter/internal/workspace"
)

// ErrWorkspaceNotFound is returned when activating an unknown workspace name.
var ErrWorkspaceNotFound = errors.New("workspace not found")

// WorkspaceEntry describes a configured workspace returned by /api/meta.
type WorkspaceEntry struct {
	Name   string `json:"name"`
	Mode   string `json:"mode"`
	Path   string `json:"path"`
	Active bool   `json:"active"`
}

// Runtime bundles a started Workspace store with its matching Renderer.
type Runtime struct {
	Name      string
	Mode      string
	Path      string
	URLPrefix string
	Store     workspace.Workspace
	Renderer  Renderer
	CloseFn   func() error
}

// WorkspaceSpec registers a configured workspace with a lazy Start function
// so Hugo is only spawned when a Hugo workspace is actually activated.
type WorkspaceSpec struct {
	Name       string
	Mode       string
	Path       string
	ContentDir string
	URLPrefix  string
	Start      func(ctx context.Context) (*Runtime, error)
}

// Manager owns configured workspaces, lazily starts runtimes on demand,
// supports live switching, and closes every started runtime cleanly on shutdown.
type Manager struct {
	mu       sync.RWMutex
	order    []string
	specs    map[string]WorkspaceSpec
	runtimes map[string]*Runtime
	active   string
}

// NewManager creates a Manager over the provided specs and activates initialName.
func NewManager(ctx context.Context, specs []WorkspaceSpec, initialName string) (*Manager, error) {
	if len(specs) == 0 {
		return nil, errors.New("at least one workspace must be configured")
	}

	m := &Manager{
		order:    make([]string, 0, len(specs)),
		specs:    make(map[string]WorkspaceSpec, len(specs)),
		runtimes: make(map[string]*Runtime, len(specs)),
	}
	for _, spec := range specs {
		if _, exists := m.specs[spec.Name]; exists {
			continue
		}
		m.order = append(m.order, spec.Name)
		m.specs[spec.Name] = spec
	}

	if initialName == "" {
		initialName = m.order[0]
	}

	if _, err := m.Activate(ctx, initialName); err != nil {
		_ = m.Close()
		return nil, err
	}
	return m, nil
}

// Active returns the currently active Runtime.
func (m *Manager) Active() *Runtime {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.runtimes[m.active]
}

// Activate switches the active workspace, starting its runtime lazily if needed.
func (m *Manager) Activate(ctx context.Context, name string) (AppInfo, error) {
	m.mu.Lock()
	spec, ok := m.specs[name]
	if !ok {
		m.mu.Unlock()
		return AppInfo{}, fmt.Errorf("%w: %q", ErrWorkspaceNotFound, name)
	}
	if _, started := m.runtimes[name]; started {
		m.active = name
		info := m.infoLocked()
		m.mu.Unlock()
		return info, nil
	}
	m.mu.Unlock()

	// Start outside the lock so concurrent HTTP requests aren't blocked while Hugo boots.
	rt, err := spec.Start(ctx)
	if err != nil {
		return AppInfo{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, race := m.runtimes[name]; race && existing != nil {
		if rt.CloseFn != nil {
			_ = rt.CloseFn()
		}
	} else {
		m.runtimes[name] = rt
	}
	m.active = name
	return m.infoLocked(), nil
}

// Info returns metadata about the active workspace and all configured workspaces.
func (m *Manager) Info() AppInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.infoLocked()
}

func (m *Manager) infoLocked() AppInfo {
	activeSpec := m.specs[m.active]
	entries := make([]WorkspaceEntry, 0, len(m.order))
	for _, name := range m.order {
		spec := m.specs[name]
		entries = append(entries, WorkspaceEntry{
			Name:   spec.Name,
			Mode:   spec.Mode,
			Path:   spec.Path,
			Active: name == m.active,
		})
	}
	return AppInfo{
		WorkspaceName: activeSpec.Name,
		WorkspaceMode: activeSpec.Mode,
		SitePath:      activeSpec.Path,
		ContentDir:    activeSpec.ContentDir,
		Workspaces:    entries,
	}
}

// Close shuts down every started workspace runtime (e.g. supervised Hugo servers).
func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var firstErr error
	for _, rt := range m.runtimes {
		if rt != nil && rt.CloseFn != nil {
			if err := rt.CloseFn(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}
