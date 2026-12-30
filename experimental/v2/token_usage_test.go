package v2_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/coder/acp-go-sdk"
	"github.com/coder/acp-go-sdk/experimental/v2"
)

func TestTokenUsage_DecodeValid(t *testing.T) {
	valid := []struct {
		name  string
		raw   string
		check func(*v2.TokenUsageUpdate)
	}{
		{
			name: "full",
			raw:  `{"sessionUpdate":"token_usage","usage":{"totalTokens":140,"inputTokens":100,"outputTokens":40,"thoughtTokens":8,"cachedReadTokens":30,"cachedWriteTokens":10,"_meta":{"fixture":true}},"model":"fixture-model","_meta":{"trace":1}}`,
			check: func(u *v2.TokenUsageUpdate) {
				model, ok := u.Model.Get()
				if u.Usage.TotalTokens != 140 || !optionalEquals(u.Usage.InputTokens, 100) ||
					!optionalEquals(u.Usage.OutputTokens, 40) || !optionalEquals(u.Usage.ThoughtTokens, 8) ||
					!optionalEquals(u.Usage.CachedReadTokens, 30) || !optionalEquals(u.Usage.CachedWriteTokens, 10) ||
					!ok || model != "fixture-model" || !u.Usage.Meta.IsSet() || !u.Meta.IsSet() {
					t.Fatalf("update = %+v", u)
				}
			},
		},
		{
			name: "null model",
			raw:  `{"sessionUpdate":"token_usage","usage":{"totalTokens":3},"model":null}`,
			check: func(u *v2.TokenUsageUpdate) {
				if !u.Model.IsNull() || u.Usage.TotalTokens != 3 || u.Usage.InputTokens.IsSet() {
					t.Fatalf("update = %+v", u)
				}
			},
		},
		{
			name: "partial",
			raw:  `{"sessionUpdate":"token_usage","usage":{"totalTokens":0,"inputTokens":null,"outputTokens":0}}`,
			check: func(u *v2.TokenUsageUpdate) {
				if u.Usage.TotalTokens != 0 || !u.Usage.InputTokens.IsNull() || !optionalEquals(u.Usage.OutputTokens, 0) {
					t.Fatalf("update = %+v", u)
				}
			},
		},
	}
	for _, tt := range valid {
		t.Run(tt.name, func(t *testing.T) {
			var update v2.SessionUpdate
			if err := json.Unmarshal([]byte(tt.raw), &update); err != nil {
				t.Fatal(err)
			}
			if update.Type() != v2.UpdateTokenUsage {
				t.Fatalf("type = %q", update.Type())
			}
			typed, ok := update.Value.(*v2.TokenUsageUpdate)
			if !ok {
				t.Fatalf("value = %T", update.Value)
			}
			tt.check(typed)
			encoded, err := json.Marshal(update)
			if err != nil {
				t.Fatal(err)
			}
			assertWireJSON(t, encoded, []byte(tt.raw))
		})
	}
}

func TestTokenUsage_MalformedStaysRaw(t *testing.T) {
	for _, raw := range []string{
		`{"sessionUpdate":"token_usage"}`,
		`{"sessionUpdate":"token_usage","usage":null}`,
		`{"sessionUpdate":"token_usage","usage":{}}`,
		`{"sessionUpdate":"token_usage","usage":{"totalTokens":null}}`,
		`{"sessionUpdate":"token_usage","usage":{"totalTokens":-1}}`,
		`{"sessionUpdate":"token_usage","usage":{"totalTokens":1.5}}`,
		`{"sessionUpdate":"token_usage","usage":{"totalTokens":"1"}}`,
		`{"sessionUpdate":"token_usage","usage":{"totalTokens":18446744073709551616}}`,
		`{"sessionUpdate":"token_usage","usage":{"totalTokens":1,"inputTokens":-1}}`,
		`{"sessionUpdate":"token_usage","usage":{"totalTokens":1,"inputTokens":18446744073709551616}}`,
		`{"sessionUpdate":"token_usage","usage":{"totalTokens":1,"outputTokens":"2"}}`,
		`{"sessionUpdate":"token_usage","usage":{"totalTokens":1,"futureCount":2}}`,
		`{"sessionUpdate":"token_usage","usage":{"totalTokens":1},"model":7}`,
		`{"sessionUpdate":"token_usage","usage":{"totalTokens":1},"futureShape":true}`,
	} {
		var update v2.SessionUpdate
		if err := json.Unmarshal([]byte(raw), &update); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		unknown, ok := update.Value.(*v2.UnknownSessionUpdate)
		if !ok || unknown.Kind != v2.UpdateTokenUsage {
			t.Fatalf("%s decoded as %T", raw, update.Value)
		}
		encoded, err := json.Marshal(update)
		if err != nil {
			t.Fatal(err)
		}
		assertWireJSON(t, encoded, []byte(raw))
	}
}

func TestTokenUsage_CallbackAndOrdering(t *testing.T) {
	fixtures := loadWireFixtures(t)
	events := make(chan string, 3)
	client, peer := newScriptedPeer(t, v2.ClientHandlers{
		SessionUpdate: func(_ context.Context, note v2.UpdateSessionNotification) error {
			switch value := note.Update.Value.(type) {
			case *v2.UnknownSessionUpdate:
				events <- "raw:" + string(value.Kind)
			case *v2.TokenUsageUpdate:
				events <- "typed"
			default:
				events <- "other:" + string(note.Update.Type())
			}
			return nil
		},
	})
	initializeClient(t, peer, client)
	req := decodeFixture[v2.PromptRequest](t, fixtures["prompt_request"])
	pending := startCall(func() (v2.PromptResponse, error) { return client.Prompt(peer.ctx, req) })
	frame := peer.request(t, "session/prompt", fixtures["prompt_request"])
	peer.update(t, req.SessionID, json.RawMessage(`{"sessionUpdate":"token_usage","usage":{"totalTokens":18446744073709551616}}`))
	peer.update(t, req.SessionID, json.RawMessage(`{"sessionUpdate":"token_usage","usage":{"totalTokens":140,"inputTokens":100,"outputTokens":40},"model":"fixture-model"}`))
	peer.reply(t, frame.ID, fixtures["prompt_response"])
	ack := awaitCall(t, peer, pending)
	if ack.MessageID != "user-1" {
		t.Fatalf("ack = %+v", ack)
	}
	for _, want := range []string{"raw:token_usage", "typed"} {
		if got := await(t, peer.ctx, events); got != want {
			t.Fatalf("event = %q, want %q", got, want)
		}
	}
}

func TestUsageUpdate_IgnoresCumulativeUsage(t *testing.T) {
	raw := []byte(`{"sessionUpdate":"usage_update","used":12,"size":100,"cumulativeUsage":{"totalTokens":140}}`)
	var update v2.SessionUpdate
	if err := json.Unmarshal(raw, &update); err != nil {
		t.Fatal(err)
	}
	usage, ok := update.Value.(*v2.UsageUpdate)
	if !ok || usage.CostInvalid {
		t.Fatalf("value = %+v", update.Value)
	}
	if used, ok := usage.Used.Get(); !ok || used != 12 {
		t.Fatalf("used = %v %v", used, ok)
	}
	encoded, err := json.Marshal(update)
	if err != nil {
		t.Fatal(err)
	}
	assertWireJSON(t, encoded, []byte(`{"sessionUpdate":"usage_update","used":12,"size":100}`))
}

func optionalEquals(option acp.Optional[uint64], want uint64) bool {
	value, ok := option.Get()
	return ok && value == want
}
