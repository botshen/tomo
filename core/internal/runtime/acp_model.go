package runtime

import (
	"errors"
	"slices"
	"strings"
)

// ACP has two model selectors. A config option uses its own value (often
// the base model), whereas session/set_model uses the exact advertised ID.
type acpChoice struct {
	Value   any
	Options []acpChoice
}

type acpSessionInfo struct {
	SessionID string
	Modes     *struct {
		CurrentModeID  string
		AvailableModes []struct{ ID string }
	}
	ConfigOptions []struct {
		ID, Category string
		CurrentValue any
		Options      []acpChoice
	}
	Models *struct {
		CurrentModelID  string
		AvailableModels []struct{ ModelID string }
	}
}

type acpSelector struct {
	id, current string
	values      []string
}

func (s *acpSelector) accepts(value string) bool {
	// Some clients echo a cached currentValue even after their catalogue
	// failed to load. Only trust it in the absence of a list interface.
	return slices.Contains(s.values, value) || s.values == nil && s.current == value
}

func (s *acpSelector) collect(options []acpChoice) {
	if options != nil && s.values == nil {
		s.values = []string{}
	}
	for _, opt := range options {
		raw, _ := opt.Value.(string)
		if value := strings.TrimSpace(raw); value != "" {
			s.values = append(s.values, value)
		}
		s.collect(opt.Options)
	}
}

func (sess *acpSessionState) readOptions(info acpSessionInfo) {
	if info.Modes != nil {
		sess.appliedMode = strings.TrimSpace(info.Modes.CurrentModeID)
		for _, mode := range info.Modes.AvailableModes {
			if mode.ID == "auto" {
				sess.supportsAuto = true
			}
		}
	}
	for _, opt := range info.ConfigOptions {
		current, _ := opt.CurrentValue.(string)
		selector := acpSelector{id: opt.ID, current: strings.TrimSpace(current)}
		switch {
		case opt.ID == "model" || opt.Category == "model":
			selector.collect(opt.Options)
			sess.model = selector
		case opt.ID == "thought_level" || opt.Category == "thought_level":
			selector.collect(opt.Options)
			sess.effort = selector
		}
	}
	if info.Models != nil {
		sess.legacy.current = strings.TrimSpace(info.Models.CurrentModelID)
		if info.Models.AvailableModels != nil {
			sess.legacy.values = []string{}
		}
		for _, item := range info.Models.AvailableModels {
			if id := strings.TrimSpace(item.ModelID); id != "" {
				sess.legacy.values = append(sess.legacy.values, id)
			}
		}
	}
}

func (sess *acpSessionState) modelTarget(want, effort string, registered bool) (*acpSelector, string, error) {
	want = strings.TrimSpace(want)
	if want == "" || registered && want == "default" {
		return nil, "", nil
	}
	m := &sess.model
	if m.id != "" && m.accepts(want) {
		return m, want, nil
	}
	legacy := &sess.legacy
	if !registered && strings.TrimSpace(effort) != "" {
		// Built-in discovery separates an advertised level suffix. Never
		// probe a guessed variant or select a different model implicitly.
		full := want + "-" + strings.TrimSpace(effort)
		if legacy.accepts(full) {
			return legacy, full, nil
		}
	}
	if legacy.accepts(want) {
		return legacy, want, nil
	}
	if len(m.values) > 0 || len(legacy.values) > 0 {
		return nil, "", errors.New(IssueText("model"))
	}
	// Some user-registered programs implement a setter but do not advertise
	// a catalogue. An explicitly empty list is different from no list API.
	if registered && m.values == nil && legacy.values == nil {
		if m.id != "" {
			return m, want, nil
		}
		return legacy, want, nil
	}
	return nil, "", errors.New(IssueText("catalog"))
}
