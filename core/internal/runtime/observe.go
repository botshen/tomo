package runtime

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/observer"
)

// Observer is optional for test and embedded runners. Observation never
// allocates a normal chat, turn, agent grant, terminal or collaboration slot.
type Observer interface {
	Observe(context.Context, ObservationTarget, string) (string, error)
}

// A probe needs routing information only. It cannot carry a persona,
// project directory, grants, credentials, or a conversation ID.
type ObservationTarget struct {
	Engine            model.EngineKind
	Model, EndpointID string
	provider          string
}

func ObservationFor(r Runner, m model.Member) ObservationTarget {
	t := ObservationTarget{Engine: m.Engine, Model: m.Model, EndpointID: m.EndpointID}
	if p, ok := r.(interface{ ObserverProvider(model.Member) string }); ok {
		t.provider = p.ObserverProvider(m)
	}
	return t
}

func (t ObservationTarget) Scope(memberID, workspace string) string {
	parts := []string{memberID, string(t.Engine), t.EndpointID, t.Model, workspace}
	if t.provider != "" {
		parts = append(parts, t.provider)
	}
	return observer.Fingerprint(strings.Join(parts, "\x00"))
}

// A saved HTTP provider can change address under the same display ID.
func (r *MultiRunner) ObserverProvider(m model.Member) string {
	if m.Engine != model.EngineOpenAI {
		return ""
	}
	base, _, _ := r.openAIEndpoint(m)
	return observer.Fingerprint(base)
}

func observationEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, "TOMO_") && !strings.HasPrefix(kv, "PWD=") && !strings.HasPrefix(kv, "OLDPWD=") {
			out = append(out, kv)
		}
	}
	return out
}

func observationRequest(m ObservationTarget, dir, prompt string) Request {
	return Request{
		ObserverOnly:     true,
		observerProvider: m.provider,
		Room:             model.Room{ID: "observer", WorkDir: dir, Delegated: true, CodexSandbox: "read-only"},
		Member:           model.Member{ID: "observer", Alias: "independent observer", Engine: m.Engine, Model: m.Model, EndpointID: m.EndpointID},
		Prompt:           prompt,
	}
}

// Use the same provider selection as the settled turn, with a fresh
// transport for stateful engines. Warm conversation IDs and hidden context
// must not be readable or changed by this request.
func (r *MultiRunner) Observe(ctx context.Context, member ObservationTarget, prompt string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if member.Engine == model.EngineDemo {
		return `{"silent":true}`, nil
	}
	dir, err := os.MkdirTemp("", "tomo-observer-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	req := observationRequest(member, dir, prompt)
	one := &MultiRunner{Config: r.Config}
	switch member.Engine {
	case model.EngineAntigravity:
		c := newACPClient("agy", "acp")
		c.restricted, c.observerDir = true, dir
		one.agyWorker = c
		defer c.resetProcess()
	case model.EngineCodex:
		c := newCodexAppClient()
		c.observerDir = dir
		one.codexApp = c
		defer c.resetProcess()
	case model.EngineACP:
		if r.Config == nil {
			return "", errors.New("no configured observer transport")
		}
	case model.EnginePi, model.EngineClaude, model.EngineOpenAI, model.EngineOllama:
	default:
		return "", errors.New("no observer transport")
	}
	var mu sync.Mutex
	var answer strings.Builder
	invalid := false
	_, err = one.Run(ctx, req, func(chunk Chunk) {
		mu.Lock()
		defer mu.Unlock()
		if chunk.ExternalAction {
			invalid = true
		}
		if invalid {
			return
		}
		text := chunk.TextDelta
		if chunk.Snapshot != nil {
			answer.Reset()
			text = chunk.Snapshot.Answer
		}
		if answer.Len()+len(text) > observer.MaxOutput {
			invalid = true
			return
		}
		answer.WriteString(text)
	})
	if err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	mu.Lock()
	defer mu.Unlock()
	if invalid {
		return "", observer.ErrInvalid
	}
	return answer.String(), nil
}
