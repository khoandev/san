package llm

import (
	"context"
	"testing"

	"github.com/genai-io/san/internal/setting"
)

type tinyTestProvider struct {
	plainProvider
	name string
}

func (p tinyTestProvider) Name() string { return p.name }
func (tinyTestProvider) ThinkingEfforts(string) []string {
	return []string{"low", "medium", "high"}
}
func (tinyTestProvider) DefaultThinkingEffort(string) string { return "medium" }

func newTinyTestStore(t *testing.T) *Store {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	store, err := NewStore()
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestResolveTinyTargetFallsBackWhenUnset(t *testing.T) {
	store := newTinyTestStore(t)
	fallback := tinyTestProvider{name: "fallback:api_key"}
	got := ResolveTinyTarget(t.Context(), store, setting.TinyModelSettings{}, fallback, "main-model")
	if got.Provider != fallback || got.Model != "main-model" || got.Effort != "low" {
		t.Fatalf("target = %+v, want fallback model at its lowest effort", got)
	}
}

func TestResolveTinyTargetFallsBackWhenVendorNotConnected(t *testing.T) {
	store := newTinyTestStore(t)
	const vendor ProviderID = "tiny-unconnected"
	RegisterProviderDisplay(vendor, ProviderDisplay{Name: "Tiny Unconnected"})
	t.Cleanup(func() { Unregister(vendor, AuthAPIKey) })

	fallback := tinyTestProvider{name: "fallback:api_key"}
	got := ResolveTinyTarget(t.Context(), store, setting.TinyModelSettings{Model: string(vendor) + "/some-model"}, fallback, "main-model")
	if got.Provider != fallback || got.Model != "main-model" {
		t.Fatalf("target = %+v, want fallback model", got)
	}
}

func TestResolveTinyTargetRoutesToConnectedVendor(t *testing.T) {
	store := newTinyTestStore(t)
	const vendor ProviderID = "tiny-connected"
	Register(Meta{Provider: vendor, AuthMethod: AuthAPIKey}, func(context.Context) (Provider, error) {
		return tinyTestProvider{name: string(vendor) + ":api_key"}, nil
	})
	RegisterProviderDisplay(vendor, ProviderDisplay{Name: "Tiny Connected"})
	t.Cleanup(func() { Unregister(vendor, AuthAPIKey) })
	if err := store.Connect(vendor, AuthAPIKey); err != nil {
		t.Fatal(err)
	}

	fallback := tinyTestProvider{name: "fallback:api_key"}
	ref := string(vendor) + "/tiny-large"
	got := ResolveTinyTarget(t.Context(), store, setting.TinyModelSettings{Model: ref}, fallback, "main-model")
	if got.Provider == nil || got.Provider.Name() != string(vendor)+":api_key" || got.Model != "tiny-large" {
		t.Fatalf("target = %+v, want the connected vendor's model", got)
	}
	if got.Effort != "low" {
		t.Fatalf("effort = %q, want the model's lowest rung", got.Effort)
	}

	got = ResolveTinyTarget(t.Context(), store, setting.TinyModelSettings{Model: ref, ThinkingEffort: "high"}, fallback, "main-model")
	if got.Effort != "high" {
		t.Fatalf("effort = %q, want the selected rung", got.Effort)
	}
}

func TestResolveTinyTargetKeepsBareModelOnFallbackProvider(t *testing.T) {
	store := newTinyTestStore(t)
	fallback := tinyTestProvider{name: "fallback:api_key"}
	got := ResolveTinyTarget(t.Context(), store, setting.TinyModelSettings{Model: "bare-model", ThinkingEffort: "high"}, fallback, "main-model")
	if got.Provider != fallback || got.Model != "bare-model" || got.Effort != "high" {
		t.Fatalf("target = %+v, want bare model on the fallback provider", got)
	}
}
