package wxchannels

import (
	"fmt"

	"github.com/rs/zerolog"
	"gorm.io/gorm"

	"wx_channel/internal/adapterctx"
	"wx_channel/internal/config"
	"wx_channel/internal/events"
	"wx_channel/internal/interceptor"
	"wx_channel/internal/webassets"
	scraper "wx_channel/pkg/scraper/wxchannels"
)

// Deps holds the dependencies needed to register the wxchannels adapter.
type Deps struct {
	StaticAssets     *webassets.Registry
	RouteRegistrar   RouteRegistrar
	Interceptor      *interceptor.Interceptor
	DB               *gorm.DB
	Logger           *zerolog.Logger
	Bus              *events.Bus
	Config           *config.Config
	RefreshInterval  int
	SphCookie        string
	RemoteServerMode bool
}

// Handle provides access to the adapter's runtime components.
type Handle struct {
	routes         *WebsocketRoutes
	interceptorCfg *InterceptorPluginConfig
}

// Register wires up all wxchannels adapter components: static assets,
// interceptor plugins, HTTP routes, and lifecycle hooks.
func Register(d Deps) (*Handle, error) {
	// 1. Static assets
	if d.StaticAssets != nil {
		if err := scraper.RegisterStaticAssets(d.StaticAssets); err != nil {
			return nil, fmt.Errorf("wxchannels static assets: %w", err)
		}
	}

	// 2. Interceptor plugins
	icfg := NewConfig(d.Config)
	if d.Interceptor != nil {
		for _, p := range icfg.GetPlugins(adapterctx.AdapterContext{DB: d.DB, Logger: *d.Logger, Bus: d.Bus, BasePath: d.Config.GetDownloadDir()}) {
			d.Interceptor.AddPostPlugin(p)
		}
	}

	// 3. Routes
	r := NewWebsocketRoutes(d.RefreshInterval, d.DB, d.SphCookie, d.RemoteServerMode)
	if d.RouteRegistrar != nil {
		r.RegisterRoutes(d.RouteRegistrar)
	}

	// 4. Lifecycle hooks
	RegisterLifecycleHooks(adapterctx.AdapterContext{DB: d.DB, Logger: *d.Logger, Bus: d.Bus, BasePath: d.Config.GetDownloadDir()})

	return &Handle{routes: r, interceptorCfg: icfg}, nil
}

// Stop shuts down the adapter's routes.
func (h *Handle) Stop() {
	if h != nil && h.routes != nil {
		h.routes.Stop()
	}
}

// HasGlobalScript reports whether a global inject script is configured.
func (h *Handle) HasGlobalScript() bool {
	return h != nil && h.interceptorCfg != nil && h.interceptorCfg.HasGlobalScript()
}

// GlobalScriptFilepath returns the global inject script filepath.
func (h *Handle) GlobalScriptFilepath() string {
	if h != nil && h.interceptorCfg != nil {
		return h.interceptorCfg.GlobalScriptFilepath()
	}
	return ""
}
