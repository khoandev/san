package runtime

import (
	"context"
	"testing"

	"github.com/genai-io/san/internal/llm"
	"github.com/genai-io/sdk-go/pkg/ai"
)

type recallTestProvider struct{ name string }

func (p recallTestProvider) Client(string, map[string]string) (*ai.Client, error) { return nil, nil }
func (recallTestProvider) ListModels(context.Context) ([]llm.ModelInfo, error)    { return nil, nil }
func (p recallTestProvider) Name() string                                         { return p.name }

func TestMemoryRecallerUsesTinyTarget(t *testing.T) {
	mainProvider := recallTestProvider{name: "main:api_key"}
	tinyProvider := recallTestProvider{name: "tiny:api_key"}
	params := BuildParams{
		Provider: mainProvider,
		ModelID:  "main-model",
		TinyModel: func() llm.TinyTarget {
			return llm.TinyTarget{Provider: tinyProvider, Model: "tiny-model", Effort: "low"}
		},
	}
	r := params.MemoryRecaller()
	if r.Provider != tinyProvider || r.Model != "tiny-model" || r.Effort != "low" {
		t.Fatalf("recaller = %+v, want the tiny target", r)
	}

	params.TinyModel = func() llm.TinyTarget { return llm.TinyTarget{} }
	r = params.MemoryRecaller()
	if r.Provider != mainProvider || r.Model != "main-model" {
		t.Fatalf("recaller = %+v, want the main model when the tiny target is empty", r)
	}
}
