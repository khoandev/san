package tui

import (
	"context"
	"testing"

	"github.com/genai-io/san/internal/aside"
	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/llm"
	"github.com/genai-io/san/internal/session"
	"github.com/genai-io/sdk-go/pkg/ai"
	"github.com/genai-io/sdk-go/pkg/ai/aitest"
)

func TestBtwAsideOwnership(t *testing.T) {
	for _, mode := range []string{"current", "stale", "closed", "default"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			ctx := context.Background()
			store, err := session.OpenStore(ctx, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			owner, err := store.Create(ctx, session.CreateOptions{ID: "side-test"})
			if err != nil {
				t.Fatal(err)
			}
			defer owner.Close()
			var recording *session.Session
			if mode != "default" {
				recording = owner
			}
			chain := []core.Message{core.UserMessage("work", nil)}
			chain[0].ID = core.NewMessageID()
			provider := &compactHTTPProvider{client: ai.NewClientWithDriver(aitest.New(aitest.Says("because")), ai.Model{ID: "m"})}
			request := aside.NewSnapshot(aside.SnapshotOptions{
				Client: llm.NewClient(provider, "m", 100), Messages: chain, Owner: recording, Purpose: session.PurposeBtw,
			}, "why?")
			req := asideRequest{label: session.PurposeBtw, snapshot: request, owner: recording}
			answer := answerBtw(ctx, req)
			if answer != "because" {
				t.Fatalf("answer = %q", answer)
			}
			if mode == "closed" {
				if err := owner.Close(); err != nil {
					t.Fatal(err)
				}
			}
			m := newTestModel(t)
			m.features.sessionID = "same"
			m.features.Session = recording
			askSessionID := m.sessionID()
			before := len(m.conv.Messages)
			if mode == "stale" {
				m.features.Session = nil
			}
			m.onBtwAnswer(btwAnswerMsg{ask: btwAsk{question: "why?", sessionID: askSessionID}, answer: answer, owner: recording, recording: request.Recording()})
			accepted := mode == "current" || mode == "default"
			if (len(m.conv.Messages) > before) != accepted {
				t.Fatalf("accepted output = %v, want %v", m.conv.Messages, accepted)
			}
			snapshot := owner.Snapshot()
			annotations, starts, finishes := 0, 0, 0
			var startSeq uint64
			for _, event := range snapshot.Events() {
				switch event.Type {
				case session.EventAnnotationAdd:
					annotations++
					if event.Source == nil || event.Source.Seq != startSeq {
						t.Fatal("side reply does not reference its request")
					}
				case session.EventInferenceStart:
					starts++
					startSeq = event.Seq
					if payload := event.Payload.(*session.InferenceStartPayload); payload.Purpose != session.PurposeBtw {
						t.Fatalf("purpose = %q", payload.Purpose)
					}
					if mode == "closed" {
						continue
					}
					native, err := owner.InferenceRequest(ctx, event.Seq)
					if err != nil {
						t.Fatal(err)
					}
					if len(native.Messages) != len(chain)+2 {
						t.Fatalf("native request lost messages: %+v", native)
					}
				case session.EventInferenceFinish:
					finishes++
					payload := event.Payload.(*session.InferenceFinishPayload)
					if event.Source == nil || event.Source.Seq != startSeq || payload.Output == nil || payload.Output.Text != answer {
						t.Fatalf("missing paired By the Way response: %+v", event)
					}
				}
			}
			if mode == "default" {
				if starts != 0 {
					t.Fatal("default path recorded")
				}
				return
			}
			if starts != 1 {
				t.Fatalf("starts = %d", starts)
			}
			if mode != "closed" && finishes != 1 {
				t.Fatalf("finishes = %d", finishes)
			}
			wantAnnotations := 0
			if mode == "current" {
				wantAnnotations = 1
			}
			if annotations != wantAnnotations {
				t.Fatalf("annotations = %d", annotations)
			}
			if len(snapshot.Messages()) != 0 {
				t.Fatal("side prompt or answer entered main context")
			}
		})
	}
}
