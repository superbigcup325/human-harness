package agenttools

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

const PreviewCardTool = "preview_card"

var (
	ErrTool          = errors.New("unknown tool")
	ErrToolArguments = errors.New("invalid tool arguments")
)

// Tool describes only a pure, caller-local tool. The registry never generates
// confirmation references or returns destination, platform or sender data.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type Registry struct{}

// Tools returns a fresh schema so callers cannot mutate the registry.
func (Registry) Tools() []Tool {
	return []Tool{{
		Name:        PreviewCardTool,
		Description: "Validate and format a draft card preview without sending it or changing any records.",
		InputSchema: json.RawMessage(`{"type":"object","required":["title","body"],"additionalProperties":false,"properties":{"title":{"type":"string","minLength":1,"maxLength":100},"body":{"type":"string","minLength":1,"maxLength":3000}}}`),
	}}
}

// Invoke handles untrusted model input. It only normalizes title/body locally;
// no rendered payload returned here may authorize sending or confirmation.
func (Registry) Invoke(name string, input json.RawMessage) (Preview, error) {
	if name != PreviewCardTool {
		return Preview{}, ErrTool
	}
	if len(input) > 32<<10 || !utf8.Valid(input) {
		return Preview{}, ErrToolArguments
	}
	decoder := json.NewDecoder(bytes.NewReader(input))
	tok, err := decoder.Token()
	if err != nil || tok != json.Delim('{') {
		return Preview{}, ErrToolArguments
	}
	var p Preview
	seen := map[string]bool{}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return Preview{}, ErrToolArguments
		}
		s, ok := key.(string)
		if !ok || seen[s] {
			return Preview{}, ErrToolArguments
		}
		seen[s] = true
		switch s {
		case "title":
			err = decoder.Decode(&p.Title)
		case "body":
			err = decoder.Decode(&p.Body)
		default:
			return Preview{}, ErrToolArguments
		}
		if err != nil {
			return Preview{}, ErrToolArguments
		}
	}
	tok, err = decoder.Token()
	if err != nil || tok != json.Delim('}') {
		return Preview{}, ErrToolArguments
	}
	if _, err := decoder.Token(); err != io.EOF {
		return Preview{}, ErrToolArguments
	}
	p, err = normalizedPreview(p)
	if err != nil {
		return Preview{}, fmt.Errorf("%w: %v", ErrToolArguments, err)
	}
	return p, nil
}
