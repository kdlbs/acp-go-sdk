package v2

import (
	"bytes"
	"encoding/json"

	"github.com/coder/acp-go-sdk"
)

// TokenUsage reports the tokens a completed model call used (draft update).
// Counts other than TotalTokens are optional and nullable in the draft schema.
type TokenUsage struct {
	TotalTokens       uint64                        `json:"totalTokens"`
	InputTokens       acp.Optional[uint64]          `json:"inputTokens"`
	OutputTokens      acp.Optional[uint64]          `json:"outputTokens"`
	ThoughtTokens     acp.Optional[uint64]          `json:"thoughtTokens"`
	CachedReadTokens  acp.Optional[uint64]          `json:"cachedReadTokens"`
	CachedWriteTokens acp.Optional[uint64]          `json:"cachedWriteTokens"`
	Meta              acp.Optional[json.RawMessage] `json:"_meta"`
}

func (u TokenUsage) MarshalJSON() ([]byte, error) {
	type fields TokenUsage
	return marshalPatch(fields(u), map[string]bool{
		"inputTokens":       u.InputTokens.IsSet(),
		"outputTokens":      u.OutputTokens.IsSet(),
		"thoughtTokens":     u.ThoughtTokens.IsSet(),
		"cachedReadTokens":  u.CachedReadTokens.IsSet(),
		"cachedWriteTokens": u.CachedWriteTokens.IsSet(),
		"_meta":             u.Meta.IsSet(),
	})
}

// TokenUsageUpdate is the typed draft token_usage session update. Frames whose
// shape changed or is malformed stay as UnknownSessionUpdate raw payloads.
type TokenUsageUpdate struct {
	Usage TokenUsage                    `json:"usage"`
	Model acp.Optional[string]          `json:"model"`
	Meta  acp.Optional[json.RawMessage] `json:"_meta"`
}

func (*TokenUsageUpdate) updateType() SessionUpdateType { return UpdateTokenUsage }

func (u TokenUsageUpdate) MarshalJSON() ([]byte, error) {
	type fields TokenUsageUpdate
	return marshalPatch(fields(u), map[string]bool{
		"model": u.Model.IsSet(),
		"_meta": u.Meta.IsSet(),
	})
}

func decodeTokenUsageUpdate(data []byte) (*TokenUsageUpdate, bool) {
	obj, err := readObject(data)
	if err != nil {
		return nil, false
	}
	for key := range obj {
		switch key {
		case "sessionUpdate", "usage", "model", "_meta":
		default:
			return nil, false
		}
	}
	usageRaw, ok := obj["usage"]
	if !ok || bytes.Equal(bytes.TrimSpace(usageRaw), []byte("null")) {
		return nil, false
	}
	usage, ok := decodeTokenUsage(usageRaw)
	if !ok {
		return nil, false
	}
	update := &TokenUsageUpdate{Usage: usage}
	if raw, ok := obj["model"]; ok {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			update.Model = acp.OptionalNull[string]()
		} else {
			var model string
			if err := json.Unmarshal(raw, &model); err != nil {
				return nil, false
			}
			update.Model = acp.OptionalValue(model)
		}
	}
	if raw, ok := obj["_meta"]; ok {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			update.Meta = acp.OptionalNull[json.RawMessage]()
		} else {
			if _, err := readObject(raw); err != nil {
				return nil, false
			}
			update.Meta = acp.OptionalValue(json.RawMessage(bytes.Clone(raw)))
		}
	}
	return update, true
}

func decodeTokenUsage(data []byte) (TokenUsage, bool) {
	obj, err := readObject(data)
	if err != nil {
		return TokenUsage{}, false
	}
	for key := range obj {
		switch key {
		case "totalTokens", "inputTokens", "outputTokens", "thoughtTokens", "cachedReadTokens", "cachedWriteTokens", "_meta":
		default:
			return TokenUsage{}, false
		}
	}
	total, ok := requiredUint64(obj, "totalTokens")
	if !ok {
		return TokenUsage{}, false
	}
	usage := TokenUsage{TotalTokens: total}
	optional := []struct {
		name   string
		target *acp.Optional[uint64]
	}{
		{"inputTokens", &usage.InputTokens},
		{"outputTokens", &usage.OutputTokens},
		{"thoughtTokens", &usage.ThoughtTokens},
		{"cachedReadTokens", &usage.CachedReadTokens},
		{"cachedWriteTokens", &usage.CachedWriteTokens},
	}
	for _, field := range optional {
		value, state, valid := optionalUint64(obj, field.name)
		if !valid {
			return TokenUsage{}, false
		}
		switch state {
		case optionalNull:
			*field.target = acp.OptionalNull[uint64]()
		case optionalPresent:
			*field.target = acp.OptionalValue(value)
		}
	}
	if raw, ok := obj["_meta"]; ok {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			usage.Meta = acp.OptionalNull[json.RawMessage]()
		} else {
			if _, err := readObject(raw); err != nil {
				return TokenUsage{}, false
			}
			usage.Meta = acp.OptionalValue(json.RawMessage(bytes.Clone(raw)))
		}
	}
	return usage, true
}

func requiredUint64(obj wireObject, name string) (uint64, bool) {
	raw, ok := obj[name]
	if !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return 0, false
	}
	value, ok := parseUint64(raw)
	return value, ok
}

type optionalState int

const (
	optionalAbsent optionalState = iota
	optionalNull
	optionalPresent
)

func optionalUint64(obj wireObject, name string) (uint64, optionalState, bool) {
	raw, ok := obj[name]
	if !ok {
		return 0, optionalAbsent, true
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return 0, optionalNull, true
	}
	value, ok := parseUint64(raw)
	if !ok {
		return 0, optionalAbsent, false
	}
	return value, optionalPresent, true
}

func parseUint64(raw json.RawMessage) (uint64, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] < '0' || trimmed[0] > '9' {
		return 0, false
	}
	var value uint64
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return 0, false
	}
	return value, true
}
