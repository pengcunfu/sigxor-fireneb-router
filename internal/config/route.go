package config

import "time"

// RouteSelection 是一次请求的选路结果。
type RouteSelection struct {
	ProviderName string
	Provider     *Provider
	Window       *Window

	// ModelRoute 非 nil 表示这次请求直连某个模型（客户端指定或配置里的默认模型）。
	ModelRoute *ModelRoute
	// ModelName 是实际生效的模型名（models 中的键）；按时段自动路由时为空。
	ModelName string
	// ViaDefault 为真表示路由来自 config.default_model，而不是客户端指定的模型。
	ViaDefault bool
}

// SelectRoute 根据当前时刻选择上游。未命中任何时段时使用 default_provider。
func SelectRoute(cfg *Config, now time.Time) (string, *Provider, *Window) {
	minutes := now.Hour()*60 + now.Minute()
	for i := range cfg.Windows {
		w := &cfg.Windows[i]
		var hit bool
		switch {
		case w.startMin < w.endMin:
			hit = minutes >= w.startMin && minutes < w.endMin
		case w.startMin > w.endMin:
			// 跨天，例如 22:00-06:00
			hit = minutes >= w.startMin || minutes < w.endMin
		}
		if hit {
			if p, ok := cfg.Providers[w.Provider]; ok {
				return w.Provider, p, w
			}
		}
	}
	return cfg.DefaultProvider, cfg.Providers[cfg.DefaultProvider], nil
}

// SelectRouteForModel 按客户端模型名选路：
//
//  1. 客户端写的模型名命中 models 时，直连对应 provider；
//  2. 没命中但配置了 default_model 时，直连 default_model；
//  3. 其余情况（空、auto、未配置的模型名）按时段自动路由。
func SelectRouteForModel(cfg *Config, now time.Time, clientModel string) RouteSelection {
	if !cfg.IsAutoModel(clientModel) {
		if route, key, ok := cfg.LookupModel(clientModel); ok {
			if p, ok := cfg.Providers[route.Provider]; ok {
				return RouteSelection{
					ProviderName: route.Provider,
					Provider:     p,
					ModelRoute:   route,
					ModelName:    key,
				}
			}
		}
	}
	// 客户端没指定可识别的模型：优先用配置里的默认模型，再按时段路由。
	if def := cfg.DefaultModel; def != "" {
		if route, key, ok := cfg.LookupModel(def); ok {
			if p, ok := cfg.Providers[route.Provider]; ok {
				return RouteSelection{
					ProviderName: route.Provider,
					Provider:     p,
					ModelRoute:   route,
					ModelName:    key,
					ViaDefault:   true,
				}
			}
		}
	}
	name, p, w := SelectRoute(cfg, now)
	return RouteSelection{ProviderName: name, Provider: p, Window: w}
}
