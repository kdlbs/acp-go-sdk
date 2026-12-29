package acp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestInitialConfigOption_DiscriminatorValidation(t *testing.T) {
	cases := []struct {
		name    string
		payload string
		valid   bool
		valueID string
	}{
		{"boolean false", `{"configId":"review","type":"boolean","value":false}`, true, ""},
		{"omitted type", `{"configId":"mode","value":"fast"}`, true, "fast"},
		{"unknown string type", `{"configId":"mode","type":"vendor_custom","value":"fast"}`, true, "fast"},
		{"boolean tagged string rejected", `{"configId":"mode","type":"boolean","value":"fast"}`, false, ""},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			var option InitialSessionConfigOption
			err := json.Unmarshal([]byte(tt.payload), &option)
			if tt.valid {
				if err != nil {
					t.Fatal(err)
				}
				if err := option.Validate(); err != nil {
					t.Fatal(err)
				}
				if tt.valueID != "" {
					if option.ValueId == nil || string(option.ValueId.Value) != tt.valueID || option.ValueId.ConfigId != "mode" {
						t.Fatalf("option = %+v", option)
					}
				} else if option.Boolean == nil || option.Boolean.Value {
					t.Fatalf("boolean option = %+v", option)
				}
				encoded, err := json.Marshal(option)
				if err != nil {
					t.Fatal(err)
				}
				expected := tt.payload
				if strings.Contains(tt.payload, `"type":"vendor_custom"`) {
					expected = `{"configId":"mode","value":"fast"}`
				}
				assertJSONEqual(t, encoded, []byte(expected))
				return
			}
			if err == nil {
				t.Fatalf("accepted invalid payload: %+v", option)
			}
		})
	}
}

func TestSetConfigOption_DiscriminatorValidation(t *testing.T) {
	valid := []string{
		`{"sessionId":"s","configId":"review","type":"boolean","value":false}`,
		`{"sessionId":"s","configId":"mode","value":"fast"}`,
	}
	for _, payload := range valid {
		var request SetSessionConfigOptionRequest
		if err := json.Unmarshal([]byte(payload), &request); err != nil {
			t.Fatalf("%s: %v", payload, err)
		}
		if err := request.Validate(); err != nil {
			t.Fatalf("%s: %v", payload, err)
		}
		encoded, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		assertJSONEqual(t, encoded, []byte(payload))
	}
	for _, payload := range []string{
		`{"sessionId":"s","configId":"mode","type":"boolean","value":"fast"}`,
		`{"sessionId":"s","configId":"mode","type":"id","value":true}`,
	} {
		var request SetSessionConfigOptionRequest
		if err := json.Unmarshal([]byte(payload), &request); err == nil {
			t.Fatalf("accepted invalid payload: %s", payload)
		}
	}
	var unknown SetSessionConfigOptionRequest
	if err := json.Unmarshal([]byte(`{"sessionId":"s","configId":"mode","type":"vendor_custom","value":"fast"}`), &unknown); err != nil {
		t.Fatal(err)
	}
	if unknown.ValueId == nil || string(unknown.ValueId.Value) != "fast" {
		t.Fatalf("unknown string type = %+v", unknown)
	}
}

func TestLegacyUsage_FieldsRoundTrip(t *testing.T) {
	const usage = `{"inputTokens":40,"outputTokens":8,"totalTokens":48,"cachedReadTokens":3,"thoughtTokens":2}`
	for _, target := range []any{&PromptResponse{}, &IdleStateUpdate{}} {
		payload := `{"stopReason":"end_turn","usage":` + usage + `}`
		if err := json.Unmarshal([]byte(payload), target); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(target)
		if err != nil {
			t.Fatal(err)
		}
		var wire map[string]json.RawMessage
		if err := json.Unmarshal(encoded, &wire); err != nil {
			t.Fatal(err)
		}
		assertJSONEqual(t, wire["usage"], []byte(usage))
	}
	var response PromptResponse
	if err := json.Unmarshal([]byte(`{"stopReason":"end_turn"}`), &response); err != nil {
		t.Fatal(err)
	}
	if response.Usage != nil {
		t.Fatalf("missing usage decoded as %+v", response.Usage)
	}
	var state StateUpdate
	if err := json.Unmarshal([]byte(`{"sessionUpdate":"state_update","state":"idle","usage":{"inputTokens":40,"outputTokens":8,"totalTokens":48}}`), &state); err != nil {
		t.Fatal(err)
	}
	if state.Idle == nil || state.Idle.Usage == nil || state.Idle.Usage.TotalTokens != 48 {
		t.Fatalf("idle usage = %+v", state.Idle)
	}
}

func TestLegacyFilePlan_RoundTrip(t *testing.T) {
	const payload = `{"sessionUpdate":"plan_update","plan":{"type":"file","planId":"plan-1","uri":"file:///tmp/plan.md"}}`
	var update SessionUpdate
	if err := json.Unmarshal([]byte(payload), &update); err != nil {
		t.Fatal(err)
	}
	if update.PlanUpdate == nil || update.PlanUpdate.Plan.File == nil ||
		update.PlanUpdate.Plan.File.Uri != "file:///tmp/plan.md" {
		t.Fatalf("plan update = %+v", update.PlanUpdate)
	}
	if err := update.Validate(); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(update)
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, encoded, []byte(payload))
	var markdown struct {
		Plan PlanUpdateContent `json:"plan"`
	}
	if err := json.Unmarshal([]byte(`{"plan":{"type":"markdown","planId":"p","content":"# Plan","path":"/tmp/plan.md"}}`), &markdown); err != nil {
		t.Fatal(err)
	}
	if markdown.Plan.Markdown == nil || markdown.Plan.Markdown.Path == nil || *markdown.Plan.Markdown.Path != "/tmp/plan.md" {
		t.Fatalf("markdown path = %+v", markdown.Plan.Markdown)
	}
}

func TestAuthStatus_SnapshotFiltering(t *testing.T) {
	const payload = `{"state":"future_state","accounts":[{"label":"Valid","active":true},{"description":"missing label"},{"label":"Other"}],"extra":"ignored"}`
	for _, target := range []any{&AuthStatusResponse{}, &AuthStatusUpdateNotification{}} {
		if err := json.Unmarshal([]byte(payload), target); err != nil {
			t.Fatal(err)
		}
		var accounts []AuthAccount
		var state AuthState
		switch value := target.(type) {
		case *AuthStatusResponse:
			accounts, state = value.Accounts, value.State
		case *AuthStatusUpdateNotification:
			accounts, state = value.Accounts, value.State
		}
		if state != AuthStateUnknown {
			t.Fatalf("state = %q, want unknown", state)
		}
		if len(accounts) != 2 || accounts[0].Label != "Valid" || accounts[1].Label != "Other" {
			t.Fatalf("accounts = %+v", accounts)
		}
	}
	for _, target := range []any{&AuthStatusResponse{}, &AuthStatusUpdateNotification{}} {
		if err := json.Unmarshal([]byte(`{"state":"authenticated","accounts":"malformed"}`), target); err != nil {
			t.Fatalf("malformed optional accounts poisoned snapshot: %v", err)
		}
	}
}

type authSubscriberClient struct {
	clientFuncs
	snapshots []AuthStatusUpdateNotification
}

func (c *authSubscriberClient) AuthStatusUpdate(_ context.Context, note AuthStatusUpdateNotification) error {
	c.snapshots = append(c.snapshots, note)
	return nil
}

func TestClientAuthStatusUpdate_OptionalSilent(t *testing.T) {
	params := json.RawMessage(`{"state":"authenticated","accounts":[{"label":"Valid"}]}`)
	silent := &ClientSideConnection{client: &clientFuncs{}}
	if _, err := silent.handle(context.Background(), ClientMethodAuthStatusUpdate, params); err != nil {
		t.Fatalf("unsubscribed auth notification returned %v", err)
	}
	subscriber := &authSubscriberClient{}
	conn := &ClientSideConnection{client: subscriber}
	if _, err := conn.handle(context.Background(), ClientMethodAuthStatusUpdate, params); err != nil {
		t.Fatal(err)
	}
	if len(subscriber.snapshots) != 1 || subscriber.snapshots[0].State != AuthStateAuthenticated {
		t.Fatalf("snapshots = %+v", subscriber.snapshots)
	}
}
