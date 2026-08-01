package wxmp

import (
	"fmt"

	"github.com/rs/zerolog"
	"gorm.io/gorm"

	"wx_channel/internal/adapterctx"
	"wx_channel/internal/config"
	"wx_channel/internal/events"
	"wx_channel/internal/interceptor"
	"wx_channel/internal/webassets"
	scraper "wx_channel/pkg/scraper/wxmp"
)

// Deps holds the dependencies needed to register the wxmp adapter.
type Deps struct {
	StaticAssets   *webassets.Registry
	RouteRegistrar RouteRegistrar
	Interceptor    *interceptor.Interceptor
	DB             *gorm.DB
	Logger         *zerolog.Logger
	Bus            *events.Bus
	Config         *config.Config
}

// Handle provides access to the adapter's runtime components.
type Handle struct {
	routes *Routes
}

// Register wires up all wxmp adapter components: static assets,
// interceptor plugins, and HTTP routes.
func Register(d Deps) (*Handle, error) {
	// 1. Static assets
	if d.StaticAssets != nil {
		if err := scraper.RegisterStaticAssets(d.StaticAssets); err != nil {
			return nil, fmt.Errorf("wxmp static assets: %w", err)
		}
	}

	// 2. Interceptor plugins
	icfg := NewConfig(d.Config)
	if d.Interceptor != nil {
		for _, p := range icfg.GetPlugins(adapterctx.AdapterContext{DB: d.DB, Logger: *d.Logger}) {
			d.Interceptor.AddPostPlugin(p)
		}
	}

	// 3. Routes
	r := NewRoutes(d.Config, false, d.Logger, d.DB)
	if d.RouteRegistrar != nil {
		r.RegisterRoutes(d.RouteRegistrar)
	}

	// 4. Lifecycle hooks
	RegisterLifecycleHooks(adapterctx.AdapterContext{DB: d.DB, Logger: *d.Logger, Bus: d.Bus, BasePath: d.Config.GetDownloadDir()})

	return &Handle{routes: r}, nil
}

// Stop shuts down the adapter's routes.
func (h *Handle) Stop() {
	if h != nil && h.routes != nil {
		h.routes.Stop()
	}
}
