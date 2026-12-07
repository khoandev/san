package llm

import (
	"context"
	"strings"

	"github.com/genai-io/san/internal/setting"
)

// TinyTarget names the provider, model and reasoning rung an auxiliary call
// runs on. A nil Provider or empty Model means the caller keeps its main model.
type TinyTarget struct {
	Provider Provider
	Model    string
	Effort   string
}

// ResolveTinyTarget resolves the configured tiny model against the connected
// providers. An empty ref keeps the fallback model; a bare id stays on the
// fallback provider; a "vendor/model" ref routes to that connected provider and
// falls back when it is not connected. An empty thinking effort picks the
// model's lightest rung.
func ResolveTinyTarget(ctx context.Context, store *Store, cfg setting.TinyModelSettings, fallbackProvider Provider, fallbackModel string) TinyTarget {
	target := TinyTarget{Provider: fallbackProvider, Model: fallbackModel}
	ref := strings.TrimSpace(cfg.Model)
	info := modelInfo(fallbackProvider, fallbackModel)
	if ref != "" {
		if vendor, id, ok := ParseVendorModel(ref); ok {
			if p, err := NewProviderPool(store).Resolve(ctx, vendor); err == nil {
				target.Provider, target.Model = p, id
				info = modelInfo(p, id)
				info.Provider = vendor
			}
		} else {
			target.Model = ref
			info = modelInfo(fallbackProvider, ref)
		}
	}
	if target.Model == "" {
		return target
	}
	if ref != "" && strings.TrimSpace(cfg.ThinkingEffort) != "" {
		target.Effort = ResolveThinkingEffortForModel(target.Provider, store, info, cfg.ThinkingEffort)
		return target
	}
	target.Effort = LowestEffort(target.Provider, store, info)
	return target
}

// LowestEffort is the model's lightest reasoning rung, "" when it has none: a
// pick from a short list needs no thought, and every second of it is waited on.
func LowestEffort(p Provider, store *Store, model *CurrentModelInfo) string {
	if efforts := ThinkingEffortsForModel(p, store, model); len(efforts) > 0 {
		return efforts[0]
	}
	return ""
}

// modelInfo names the model behind a provider, including the vendor and auth
// method when the provider reports them, so cached capability lookups hit.
func modelInfo(p Provider, model string) *CurrentModelInfo {
	info := &CurrentModelInfo{ModelID: model}
	if p == nil {
		return info
	}
	if vendor, auth, ok := strings.Cut(p.Name(), ":"); ok {
		info.Provider, info.AuthMethod = ProviderID(vendor), AuthMethod(auth)
	}
	return info
}
