package traefik

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"slices"

	"github.com/codename-dev/codename/internal/ports/runtime"
)

// OwnedRoutes lists only this target's bound records. Observe checks the live provider state.
func (r *Renderer) OwnedRoutes(ctx context.Context) ([]runtime.ResourceRef, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	refs, err := r.routeFiles(stageDir, ".json")
	if err != nil {
		return nil, err
	}
	var owned []runtime.ResourceRef
	for _, ref := range refs {
		known, err := r.known(ref)
		if err == nil && !known.Removed && known.Group != (runtime.ID{}) {
			owned = append(owned, known.Handle.Resource)
		}
	}
	return owned, nil
}

// transitionBackends runs under the publication lock.
func (r *Renderer) transitionBackends(ctx context.Context, known confirmedRoute) error {
	if r.recoveryRequired {
		return ErrRoute
	}
	ready, err := r.projectedBackends(known)
	if err != nil {
		return err
	}
	return r.confirmLoadedBackends(ctx, known, ready)
}

// A health projection may omit unhealthy servers, but it cannot add a
// different router, service or destination to the approved revision.
func (r *Renderer) projectedBackends(known confirmedRoute) (map[string]bool, error) {
	if known.Removed || r.owners[known.Hostname] != known.Handle.Resource.ID {
		return nil, ErrRoute
	}
	var active document
	watched, err := r.readRegular(activePath(known.Handle.Resource))
	if err != nil {
		return nil, err
	}
	approved, err := known.approvedDocument()
	if err != nil || json.Unmarshal(watched, &active) != nil ||
		!reflect.DeepEqual(active.HTTP.Routers, approved.HTTP.Routers) || len(active.HTTP.Services) != 1 {
		return nil, ErrRoute
	}
	name := routeName(known.Handle.Resource)
	serviceName := approved.HTTP.Routers[name].Service
	service, exists := active.HTTP.Services[serviceName]
	if !exists {
		return nil, ErrRoute
	}
	configured := make(map[string]bool, len(known.Backends))
	for _, backend := range approved.HTTP.Services[serviceName].LoadBalancer.Servers {
		configured[backend.URL] = true
	}
	ready := make(map[string]bool)
	for _, backend := range service.LoadBalancer.Servers {
		if !configured[backend.URL] || ready[backend.URL] {
			return nil, ErrRoute
		}
		ready[backend.URL] = true
	}
	return ready, nil
}

func (r *Renderer) confirmLoadedBackends(ctx context.Context, known confirmedRoute, ready map[string]bool) error {
	if r.loadedBackends == nil || known.Group == (runtime.ID{}) {
		return ErrRoute
	}
	loaded, err := r.loadedBackends(ctx, known.Handle.Resource, known.Hostname, known.Revision)
	if err != nil || ctx.Err() != nil || !slices.Equal(slices.Sorted(slices.Values(loaded)), slices.Sorted(maps.Keys(ready))) {
		return ErrRoute
	}
	return nil
}
