package tasks

import (
	"fmt"
	"sort"
	"sync"
)

// DefaultBackend is the backend a project gets when neither config.yaml nor
// the project names one.
const DefaultBackend = "github"

var (
	registryMu sync.RWMutex
	registry   = map[string]Factory{}
)

// Register makes a backend available under name. Backend packages call it
// from init(); cmd/loom imports them for the side effect.
func Register(name string, f Factory) {
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, dup := registry[name]; dup {
		panic(fmt.Sprintf("tasks: backend %q registered twice", name))
	}
	registry[name] = f
}

// Build constructs the named backend.
func Build(name string, cfg BackendConfig) (Backend, error) {
	registryMu.RLock()
	f, ok := registry[name]
	registryMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unknown task backend %q (registered: %v)", name, Registered())
	}
	return f(cfg)
}

// Registered lists backend names, sorted.
func Registered() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	out := make([]string, 0, len(registry))
	for n := range registry {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
