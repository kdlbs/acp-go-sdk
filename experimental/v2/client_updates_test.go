package v2_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/coder/acp-go-sdk/experimental/v2"
)

func TestClient_PromptAcknowledgement(t *testing.T) {
	fixtures := loadWireFixtures(t)
	for _, tt := range []struct {
		name         string
		runningFirst bool
	}{
		{"Codex order", true},
		{"Claude order", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			events := make(chan v2.UpdateSessionNotification, 3)
			runningEntered := make(chan struct{}, 1)
			releaseRunning := make(chan struct{}, 1)
			client, peer := newScriptedPeer(t, v2.ClientHandlers{
				SessionUpdate: func(ctx context.Context, note v2.UpdateSessionNotification) error {
					if state, ok := note.Update.Value.(*v2.StateUpdate); ok && state.State == v2.StateRunning {
						runningEntered <- struct{}{}
						select {
						case <-releaseRunning:
						case <-ctx.Done():
							return ctx.Err()
						}
					}
					events <- note
					return nil
				},
			})
			t.Cleanup(func() { close(releaseRunning) })
			initializeClient(t, peer, client)
			req := decodeFixture[v2.PromptRequest](t, fixtures["prompt_request"])
			pending := startCall(func() (v2.PromptResponse, error) { return client.Prompt(peer.ctx, req) })
			frame := peer.request(t, "session/prompt", fixtures["prompt_request"])

			if tt.runningFirst {
				peer.update(t, req.SessionID, fixtures["state_running"])
				await(t, peer.ctx, runningEntered)
				peer.reply(t, frame.ID, fixtures["prompt_response"])
				blocked, cancel := context.WithTimeout(peer.ctx, 20*time.Millisecond)
				select {
				case got := <-pending:
					cancel()
					t.Fatalf("prompt returned while the earlier update was blocked: %+v", got)
				case <-blocked.Done():
					cancel()
				}
				releaseRunning <- struct{}{}
			} else {
				peer.reply(t, frame.ID, fixtures["prompt_response"])
				peer.update(t, req.SessionID, fixtures["state_running"])
				await(t, peer.ctx, runningEntered)
			}

			ack := awaitCall(t, peer, pending)
			if ack.MessageID != "user-1" {
				t.Fatalf("acknowledged message ID = %q", ack.MessageID)
			}
			if tt.runningFirst {
				select {
				case running := <-events:
					assertState(t, running, v2.StateRunning, "")
				default:
					t.Fatal("prompt returned before delivery of the earlier running update")
				}
			} else {
				releaseRunning <- struct{}{}
				assertState(t, await(t, peer.ctx, events), v2.StateRunning, "")
			}

			// The peer holds the tail of the turn until Prompt returns.
			peer.update(t, req.SessionID, fixtures["agent_message_chunk"])
			peer.update(t, req.SessionID, fixtures["state_idle"])
			chunk := await(t, peer.ctx, events)
			payload, ok := chunk.Update.Value.(*v2.MessageChunk)
			if !ok || chunk.Update.Type() != v2.UpdateAgentMessageChunk || payload.MessageID != "agent-1" ||
				payload.Content.Text == nil || *payload.Content.Text != "Fixture answer" {
				t.Fatalf("agent chunk = %+v", chunk)
			}
			assertState(t, await(t, peer.ctx, events), v2.StateIdle, v2.StopReasonEndTurn)
		})
	}
}

func TestClient_PromptRequiresMessageID(t *testing.T) {
	for _, raw := range []string{`{}`, `null`, `{"messageId":null}`, `{"messageId":1}`, `{"stopReason":"end_turn"}`} {
		t.Run(raw, func(t *testing.T) {
			client, peer := newScriptedPeer(t, v2.ClientHandlers{})
			initializeClient(t, peer, client)
			req := v2.PromptRequest{SessionID: "session-1", Prompt: []v2.ContentBlock{v2.TextBlock("fixture")}}
			pending := startCall(func() (v2.PromptResponse, error) { return client.Prompt(peer.ctx, req) })
			frame := peer.request(t, "session/prompt", nil)
			peer.reply(t, frame.ID, json.RawMessage(raw))
			if result := await(t, peer.ctx, pending); result.err == nil || isRemoteError(result.err) {
				t.Fatalf("malformed prompt response = %+v", result)
			}
		})
	}
}

func TestClient_ReplayOrdering(t *testing.T) {
	fixtures := loadWireFixtures(t)
	sequence := []string{"user_message", "agent_message", "agent_message_chunk", "future_update", "replay_complete", "state_idle"}
	events := make(chan v2.UpdateSessionNotification, len(sequence))
	client, peer := newScriptedPeer(t, v2.ClientHandlers{
		SessionUpdate: func(_ context.Context, note v2.UpdateSessionNotification) error {
			events <- note
			return nil
		},
	})
	initializeClient(t, peer, client)
	req := decodeFixture[v2.ResumeSessionRequest](t, fixtures["session_resume_start"])
	pending := startCall(func() (v2.ResumeSessionResponse, error) { return client.ResumeSession(peer.ctx, req) })
	frame := peer.request(t, "session/resume", fixtures["session_resume_start"])
	for _, update := range sequence {
		peer.update(t, req.SessionID, fixtures[update])
	}
	peer.reply(t, frame.ID, fixtures["session_resume_response"])
	response := awaitCall(t, peer, pending)
	assertWireJSON(t, marshalFixture(t, response), fixtures["session_resume_response"])
	for _, update := range sequence {
		select {
		case note := <-events:
			if note.SessionID != req.SessionID {
				t.Fatalf("replay session ID = %q", note.SessionID)
			}
			assertWireJSON(t, marshalFixture(t, note.Update), fixtures[update])
		default:
			t.Fatalf("resume returned before %s", update)
		}
	}
}

func TestClient_CancelSession(t *testing.T) {
	fixtures := loadWireFixtures(t)
	events := make(chan v2.UpdateSessionNotification, 2)
	client, peer := newScriptedPeer(t, v2.ClientHandlers{
		SessionUpdate: func(_ context.Context, note v2.UpdateSessionNotification) error {
			events <- note
			return nil
		},
	})
	initializeClient(t, peer, client)
	cancel := v2.CancelSessionNotification{SessionID: "session-1"}
	peer.update(t, cancel.SessionID, fixtures["state_running"])
	assertState(t, await(t, peer.ctx, events), v2.StateRunning, "")
	if err := client.Cancel(peer.ctx, cancel); err != nil {
		t.Fatal(err)
	}
	frame := peer.read(t)
	if frame.Method != "session/cancel" || frame.ID != nil {
		t.Fatalf("cancel frame = %+v", frame)
	}
	assertWireJSON(t, frame.Params, fixtures["session_cancel"])
	peer.update(t, cancel.SessionID, json.RawMessage(`{"sessionUpdate":"state_update","state":"idle","stopReason":"cancelled"}`))
	assertState(t, await(t, peer.ctx, events), v2.StateIdle, v2.StopReasonCancelled)
}

func assertState(t *testing.T, note v2.UpdateSessionNotification, state v2.SessionState, reason v2.StopReason) {
	t.Helper()
	update, ok := note.Update.Value.(*v2.StateUpdate)
	if !ok || update.State != state {
		t.Fatalf("state update = %+v, want state %q", note.Update.Value, state)
	}
	got, present := update.StopReason.Get()
	if got != reason || present != (reason != "") {
		t.Fatalf("state stop reason = %q (present %v), want %q", got, present, reason)
	}
}

func TestUsageUpdate_IndependentOptionalFields(t *testing.T) {
	t.Run("full", func(t *testing.T) {
		raw := []byte(`{"sessionUpdate":"usage_update","used":12,"size":100,"cost":{"amount":1.25,"currency":"USD"}}`)
		var update v2.SessionUpdate
		if err := json.Unmarshal(raw, &update); err != nil {
			t.Fatal(err)
		}
		usage := update.Value.(*v2.UsageUpdate)
		used, ok := usage.Used.Get()
		if !ok || used != 12 {
			t.Fatalf("used = %v %v", used, ok)
		}
		size, ok := usage.Size.Get()
		if !ok || size != 100 {
			t.Fatalf("size = %v %v", size, ok)
		}
		cost, ok := usage.Cost.Get()
		if !ok || cost.Amount.String() != "1.25" || cost.Currency != "USD" {
			t.Fatalf("cost = %+v %v", cost, ok)
		}
		out, err := json.Marshal(update)
		if err != nil {
			t.Fatal(err)
		}
		assertWireJSON(t, out, raw)
	})

	cases := []struct {
		name     string
		raw      string
		usedSet  bool
		usedNull bool
		used     uint64
		sizeSet  bool
		sizeNull bool
		size     uint64
		costSet  bool
		costNull bool
		cost     string
		costBad  bool
		metaSet  bool
		metaNull bool
		wantJSON string
	}{
		{"used only", `{"sessionUpdate":"usage_update","used":12}`, true, false, 12, false, false, 0, false, false, "", false, false, false, `{"sessionUpdate":"usage_update","used":12}`},
		{"size only", `{"sessionUpdate":"usage_update","size":100}`, false, false, 0, true, false, 100, false, false, "", false, false, false, `{"sessionUpdate":"usage_update","size":100}`},
		{"null clears used", `{"sessionUpdate":"usage_update","used":null,"size":100}`, true, true, 0, true, false, 100, false, false, "", false, false, false, `{"sessionUpdate":"usage_update","used":null,"size":100}`},
		{"null clears size", `{"sessionUpdate":"usage_update","used":12,"size":null}`, true, false, 12, true, true, 0, false, false, "", false, false, false, `{"sessionUpdate":"usage_update","used":12,"size":null}`},
		{"zero distinct from omitted", `{"sessionUpdate":"usage_update","used":0,"size":0}`, true, false, 0, true, false, 0, false, false, "", false, false, false, `{"sessionUpdate":"usage_update","used":0,"size":0}`},
		{"cost only", `{"sessionUpdate":"usage_update","cost":{"amount":0,"currency":"USD"}}`, false, false, 0, false, false, 0, true, false, "0", false, false, false, `{"sessionUpdate":"usage_update","cost":{"amount":0,"currency":"USD"}}`},
		{"cost null", `{"sessionUpdate":"usage_update","used":5,"cost":null}`, true, false, 5, false, false, 0, true, true, "", false, false, false, `{"sessionUpdate":"usage_update","used":5,"cost":null}`},
		{"metadata only", `{"sessionUpdate":"usage_update","_meta":{"sample":true}}`, false, false, 0, false, false, 0, false, false, "", false, true, false, `{"sessionUpdate":"usage_update","_meta":{"sample":true}}`},
		{"malformed cost keeps counts", `{"sessionUpdate":"usage_update","used":12,"size":100,"cost":{"amount":"bad","currency":"USD"}}`, true, false, 12, true, false, 100, false, false, "", true, false, false, ``},
		{"false cost keeps metadata", `{"sessionUpdate":"usage_update","used":12,"cost":"wrong","_meta":{"x":1}}`, true, false, 12, false, false, 0, false, false, "", true, true, false, ``},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			var update v2.SessionUpdate
			if err := json.Unmarshal([]byte(tt.raw), &update); err != nil {
				t.Fatal(err)
			}
			usage, ok := update.Value.(*v2.UsageUpdate)
			if !ok {
				t.Fatalf("value = %T", update.Value)
			}
			if usage.Used.IsSet() != tt.usedSet || usage.Used.IsNull() != tt.usedNull {
				t.Fatalf("used state = set:%v null:%v", usage.Used.IsSet(), usage.Used.IsNull())
			}
			if got, ok := usage.Used.Get(); ok != (tt.usedSet && !tt.usedNull) || (ok && got != tt.used) {
				t.Fatalf("used = %v %v", got, ok)
			}
			if usage.Size.IsSet() != tt.sizeSet || usage.Size.IsNull() != tt.sizeNull {
				t.Fatalf("size state = set:%v null:%v", usage.Size.IsSet(), usage.Size.IsNull())
			}
			if got, ok := usage.Size.Get(); ok != (tt.sizeSet && !tt.sizeNull) || (ok && got != tt.size) {
				t.Fatalf("size = %v %v", got, ok)
			}
			if usage.Cost.IsSet() != tt.costSet || usage.Cost.IsNull() != tt.costNull || usage.CostInvalid != tt.costBad {
				t.Fatalf("cost state = set:%v null:%v invalid:%v", usage.Cost.IsSet(), usage.Cost.IsNull(), usage.CostInvalid)
			}
			if cost, ok := usage.Cost.Get(); ok && cost.Amount.String() != tt.cost {
				t.Fatalf("cost amount = %q", cost.Amount)
			}
			if usage.Meta.IsSet() != tt.metaSet || usage.Meta.IsNull() != tt.metaNull {
				t.Fatalf("meta state = set:%v null:%v", usage.Meta.IsSet(), usage.Meta.IsNull())
			}
			if tt.wantJSON != "" {
				out, err := json.Marshal(update)
				if err != nil {
					t.Fatal(err)
				}
				assertWireJSON(t, out, json.RawMessage(tt.wantJSON))
			}
		})
	}
}
