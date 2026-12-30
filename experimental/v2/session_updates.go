package v2

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/coder/acp-go-sdk"
)

type ConfigOptionUpdate struct {
	ConfigOptions []SessionConfigOption `json:"configOptions"`
	Meta          json.RawMessage       `json:"_meta,omitempty"`
}

func (ConfigOptionUpdate) updateType() SessionUpdateType { return UpdateConfigOption }

type AvailableCommandsUpdate struct {
	AvailableCommands []AvailableCommand `json:"availableCommands"`
	Meta              json.RawMessage    `json:"_meta,omitempty"`
}

func (AvailableCommandsUpdate) updateType() SessionUpdateType { return UpdateAvailableCommands }

type SessionInfoUpdate struct {
	Title     acp.Optional[string]          `json:"title"`
	UpdatedAt acp.Optional[string]          `json:"updatedAt"`
	Meta      acp.Optional[json.RawMessage] `json:"_meta"`
}

func (SessionInfoUpdate) updateType() SessionUpdateType { return UpdateSessionInfo }

func (u SessionInfoUpdate) MarshalJSON() ([]byte, error) {
	type fields SessionInfoUpdate
	return marshalPatch(fields(u), map[string]bool{
		"title":     u.Title.IsSet(),
		"updatedAt": u.UpdatedAt.IsSet(),
		"_meta":     u.Meta.IsSet(),
	})
}

type PlanUpdate struct {
	Plan Plan            `json:"plan"`
	Meta json.RawMessage `json:"_meta,omitempty"`
}

func (PlanUpdate) updateType() SessionUpdateType { return UpdatePlan }

type Plan struct {
	Type    string          `json:"type"`
	PlanID  PlanID          `json:"planId"`
	Entries *[]PlanEntry    `json:"entries,omitempty"`
	Content *string         `json:"content,omitempty"`
	Path    *string         `json:"path,omitempty"`
	Meta    json.RawMessage `json:"_meta,omitempty"`
	Raw     json.RawMessage `json:"-"`
}

type PlanEntry struct {
	Content  string          `json:"content"`
	Priority string          `json:"priority"`
	Status   string          `json:"status"`
	Meta     json.RawMessage `json:"_meta,omitempty"`
}

func (p *Plan) UnmarshalJSON(data []byte) error {
	obj, err := readObject(data)
	if err != nil {
		return err
	}
	kind, err := obj.requiredString("type")
	if err != nil {
		return err
	}
	id, err := obj.requiredString("planId")
	if err != nil {
		return err
	}
	var required string
	switch kind {
	case "items":
		required = "entries"
	case "markdown":
		required = "content"
	default:
		*p = Plan{Type: kind, PlanID: PlanID(id), Meta: obj["_meta"], Raw: bytes.Clone(data)}
		return nil
	}
	if err := obj.require(required); err != nil {
		return err
	}
	type fields Plan
	var value fields
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*p = Plan(value)
	return nil
}

func (p Plan) MarshalJSON() ([]byte, error) {
	type fields Plan
	return marshalRaw(p.Raw, fields(p))
}

type PlanRemoved struct {
	PlanID PlanID          `json:"planId"`
	Meta   json.RawMessage `json:"_meta,omitempty"`
}

func (PlanRemoved) updateType() SessionUpdateType { return UpdatePlanRemoved }

type UsageUpdate struct {
	Used OptionalUint64     `json:"used"`
	Size OptionalUint64     `json:"size"`
	Cost acp.Optional[Cost] `json:"cost"`
	// CostInvalid records that a cost field was present but malformed. The
	// counts remain usable and Cost stays unset so consumers can distinguish
	// malformed cost from an omitted field.
	CostInvalid bool                          `json:"-"`
	Meta        acp.Optional[json.RawMessage] `json:"_meta"`
}

// OptionalUint64 is acp.Optional[uint64] with the same patch semantics.
type OptionalUint64 = acp.Optional[uint64]

type Cost struct {
	Amount   json.Number     `json:"amount"`
	Currency string          `json:"currency"`
	Meta     json.RawMessage `json:"_meta,omitempty"`
}

func (c Cost) Validate() error {
	if c.Currency == "" {
		return errors.New("cost: missing currency")
	}
	amount := c.Amount.String()
	if amount == "" {
		return errors.New("cost: missing amount")
	}
	matched, err := regexp.MatchString(`^[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?$`, amount)
	if err != nil || !matched {
		return errors.New("cost: invalid amount")
	}
	return nil
}

func (UsageUpdate) updateType() SessionUpdateType { return UpdateUsage }

func (u *UsageUpdate) UnmarshalJSON(data []byte) error {
	obj, err := readObject(data)
	if err != nil {
		return err
	}
	var value UsageUpdate
	if raw, ok := obj["used"]; ok {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			value.Used = acp.OptionalNull[uint64]()
		} else {
			var used uint64
			if err := json.Unmarshal(raw, &used); err != nil {
				return err
			}
			value.Used = acp.OptionalValue(used)
		}
	}
	if raw, ok := obj["size"]; ok {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			value.Size = acp.OptionalNull[uint64]()
		} else {
			var size uint64
			if err := json.Unmarshal(raw, &size); err != nil {
				return err
			}
			value.Size = acp.OptionalValue(size)
		}
	}
	if raw, ok := obj["cost"]; ok {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			value.Cost = acp.OptionalNull[Cost]()
		} else {
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.UseNumber()
			var cost Cost
			if err := decoder.Decode(&cost); err != nil || cost.Validate() != nil {
				value.CostInvalid = true
			} else {
				value.Cost = acp.OptionalValue(cost)
			}
		}
	}
	if raw, ok := obj["_meta"]; ok {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			value.Meta = acp.OptionalNull[json.RawMessage]()
		} else {
			value.Meta = acp.OptionalValue(json.RawMessage(bytes.Clone(raw)))
		}
	}
	*u = value
	return nil
}

func (u UsageUpdate) MarshalJSON() ([]byte, error) {
	obj := map[string]json.RawMessage{}
	put := func(name string, raw []byte, err error) error {
		if err != nil {
			return err
		}
		obj[name] = raw
		return nil
	}
	if u.Used.IsSet() {
		if u.Used.IsNull() {
			obj["used"] = json.RawMessage("null")
		} else if raw, err := marshalOptionalValue(u.Used); err != nil {
			return nil, err
		} else if err := put("used", raw, nil); err != nil {
			return nil, err
		}
	}
	if u.Size.IsSet() {
		if u.Size.IsNull() {
			obj["size"] = json.RawMessage("null")
		} else if raw, err := marshalOptionalValue(u.Size); err != nil {
			return nil, err
		} else if err := put("size", raw, nil); err != nil {
			return nil, err
		}
	}
	if u.Cost.IsSet() {
		if u.Cost.IsNull() {
			obj["cost"] = json.RawMessage("null")
		} else if raw, err := marshalOptionalValue(u.Cost); err != nil {
			return nil, err
		} else if err := put("cost", raw, nil); err != nil {
			return nil, err
		}
	}
	if u.Meta.IsSet() {
		if u.Meta.IsNull() {
			obj["_meta"] = json.RawMessage("null")
		} else if raw, err := marshalOptionalValue(u.Meta); err != nil {
			return nil, err
		} else if err := put("_meta", raw, nil); err != nil {
			return nil, err
		}
	}
	return json.Marshal(obj)
}

func marshalOptionalValue[T any](o acp.Optional[T]) ([]byte, error) {
	value, ok := o.Get()
	if !ok {
		return []byte("null"), nil
	}
	return json.Marshal(value)
}

type Notice struct {
	Severity    string          `json:"severity"`
	Title       string          `json:"title"`
	Description *string         `json:"description,omitempty"`
	Meta        json.RawMessage `json:"_meta,omitempty"`
}

func (Notice) updateType() SessionUpdateType { return UpdateNotice }

type CompactionUpdate struct {
	CompactionID CompactionID                  `json:"compactionId"`
	Status       acp.Optional[string]          `json:"status"`
	Summary      acp.Optional[[]ContentBlock]  `json:"summary"`
	Error        acp.Optional[string]          `json:"error"`
	Meta         acp.Optional[json.RawMessage] `json:"_meta"`
}

func (CompactionUpdate) updateType() SessionUpdateType { return UpdateCompaction }

func (u CompactionUpdate) MarshalJSON() ([]byte, error) {
	type fields CompactionUpdate
	return marshalPatch(fields(u), map[string]bool{
		"status":  u.Status.IsSet(),
		"summary": u.Summary.IsSet(),
		"error":   u.Error.IsSet(),
		"_meta":   u.Meta.IsSet(),
	})
}

type CompactionSummaryChunk struct {
	CompactionID CompactionID    `json:"compactionId"`
	Content      ContentBlock    `json:"content"`
	Meta         json.RawMessage `json:"_meta,omitempty"`
}

func (CompactionSummaryChunk) updateType() SessionUpdateType { return UpdateCompactionSummaryChunk }
