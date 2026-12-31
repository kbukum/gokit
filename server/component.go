package server

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/kbukum/gokit/component"
)

// DefaultComponentName is the registry name of a Component created without WithName.
const DefaultComponentName = "http-server"

// Ensure *Server satisfies component.Component at compile time.
var _ component.Component = (*Component)(nil)

// Ensure *Component satisfies component.Describable at compile time.
var _ component.Describable = (*Component)(nil)

// Ensure *Component satisfies component.RouteProvider at compile time.
var _ component.RouteProvider = (*Component)(nil)

// Component wraps Server to implement component.Component.
type Component struct {
	server *Server
	name   string
}

// ComponentOption configures a Component.
type ComponentOption func(*Component)

// WithName sets the component's registry and health name. Give each server a distinct name when one registry hosts several servers. The registry rejects an empty name.
func WithName(name string) ComponentOption {
	return func(c *Component) { c.name = name }
}

// NewComponent returns a component.Component backed by the given Server, named [DefaultComponentName] unless WithName is given.
func NewComponent(s *Server, opts ...ComponentOption) *Component {
	c := &Component{server: s, name: DefaultComponentName}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Handle mounts handler at pattern on the server's root ServeMux, as [Server.Handle] does. With it the component is a bootstrap.Listener that modules mount routes on.
func (sc *Component) Handle(pattern string, handler http.Handler) error {
	return sc.server.Handle(pattern, handler)
}

// Fallback serves requests that no Gin route or mounted handler matches, as [Server.Fallback] does.
func (sc *Component) Fallback(handler http.Handler) error { return sc.server.Fallback(handler) }

// Name returns the component name used for registration.
func (sc *Component) Name() string { return sc.name }

// Start starts the underlying HTTP server.
func (sc *Component) Start(ctx context.Context) error {
	return sc.server.Start(ctx)
}

// Stop gracefully shuts down the underlying HTTP server.
func (sc *Component) Stop(ctx context.Context) error {
	return sc.server.Stop(ctx)
}

func (sc *Component) Quiesce() error                         { return sc.server.Quiesce() }
func (sc *Component) DrainPhase() component.DrainPhase       { return component.DrainIngress }
func (sc *Component) ShutdownPhase() component.ShutdownPhase { return component.PhaseAdmin }
func (sc *Component) Drain(ctx context.Context) error        { return sc.server.drain(ctx) }

// Health is healthy while the server is serving and not shutting down.
func (sc *Component) Health(ctx context.Context) component.Health {
	sc.server.admissionMu.Lock()
	closing, serving := sc.server.closing, sc.server.serving
	sc.server.admissionMu.Unlock()
	if serving && !closing {
		return component.Health{
			Name:   sc.name,
			Status: component.StatusHealthy,
		}
	}
	message := "HTTP server is not serving"
	if closing {
		message = "HTTP server is shutting down"
	}
	return component.Health{
		Name:    sc.name,
		Status:  component.StatusUnhealthy,
		Message: message,
	}
}

// Describe returns infrastructure summary info for the bootstrap display.
func (sc *Component) Describe() component.Description {
	cfg := sc.server.config
	details := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)

	// Include mounted ConnectRPC/gRPC services
	if mounts := sc.server.Mounts(); len(mounts) > 0 {
		services := extractServiceNames(mounts)
		if len(services) > 0 {
			details += " + ConnectRPC: " + strings.Join(services, ", ")
		}
	}

	return component.Description{
		Name:    "HTTP Server",
		Type:    "server",
		Details: details,
		Port:    cfg.Port,
	}
}

// Routes returns all registered HTTP routes for the startup summary.
func (sc *Component) Routes() []component.Route {
	ginRoutes := sc.server.engine.Routes()

	// Sort: API routes first (by path), then system routes
	sort.Slice(ginRoutes, func(i, j int) bool {
		iSys := systemPaths[ginRoutes[i].Path]
		jSys := systemPaths[ginRoutes[j].Path]
		if iSys != jSys {
			return !iSys
		}
		if ginRoutes[i].Path != ginRoutes[j].Path {
			return ginRoutes[i].Path < ginRoutes[j].Path
		}
		return methodOrder(ginRoutes[i].Method) < methodOrder(ginRoutes[j].Method)
	})

	routes := make([]component.Route, 0, len(ginRoutes)+len(sc.server.mounts))
	for _, r := range ginRoutes {
		handler := formatHandlerName(r.Handler)
		if systemPaths[r.Path] {
			handler += " ⚙️"
		}
		routes = append(routes, component.Route{
			Method:  r.Method,
			Path:    r.Path,
			Handler: handler,
		})
	}

	// Append mounted handlers (ConnectRPC services)
	for _, m := range sc.server.mounts {
		routes = append(routes, component.Route{
			Method:  "CONNECT",
			Path:    m.Pattern,
			Handler: extractSingleServiceName(m.Pattern),
		})
	}

	return routes
}
