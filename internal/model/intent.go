package model

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	intentrouting "team-workbench-bot/skills/intent-routing"
)

type Intent string

const (
	IntentSummarize    Intent = "summarize"
	IntentDraft        Intent = "draft"
	IntentProjects     Intent = "projects"
	IntentAssignedWork Intent = "assigned_work"
	IntentClarify      Intent = "clarify"
	IntentUnsupported  Intent = "unsupported"
)

type IntentClassifier interface {
	ClassifyIntent(context.Context, string) (Intent, error)
}

var errIntent = errors.New("model did not return a valid intent")

func decodeIntent(raw string) (Intent, error) {
	d := json.NewDecoder(strings.NewReader(raw))
	begin, err := d.Token()
	if err != nil || begin != json.Delim('{') || !d.More() {
		return "", errIntent
	}
	key, err := d.Token()
	if err != nil || key != "intent" {
		return "", errIntent
	}
	var v Intent
	if d.Decode(&v) != nil || d.More() {
		return "", errIntent
	}
	if close, e := d.Token(); e != nil || close != json.Delim('}') {
		return "", errIntent
	}
	if _, e := d.Token(); e != io.EOF {
		return "", errIntent
	}
	switch v {
	case IntentSummarize, IntentDraft, IntentProjects, IntentAssignedWork, IntentClarify, IntentUnsupported:
		return v, nil
	}
	return "", errIntent
}

func intentInput(s string, redact func(string) string) (string, error) {
	if strings.TrimSpace(s) == "" || len(s) > 4000 || Suspicious(s) {
		return "", errIntent
	}
	p, _ := json.Marshal(map[string]string{"request": redact(s)})
	return string(p), nil
}

func (a *OpenAICompatible) ClassifyIntent(ctx context.Context, s string) (Intent, error) {
	input, e := intentInput(s, a.redactDiscussion)
	if e != nil {
		return "", e
	}
	raw, e := a.jsonReply(ctx, intentrouting.Prompt, input, 96)
	if e != nil {
		return "", e
	}
	return decodeIntent(raw)
}

func (c Claude) ClassifyIntent(ctx context.Context, s string) (Intent, error) {
	input, e := intentInput(s, c.redactDiscussion)
	if e != nil {
		return "", e
	}
	schema := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"intent"},
		"properties": map[string]any{"intent": map[string]any{"type": "string", "enum": []Intent{IntentSummarize, IntentDraft, IntentProjects, IntentAssignedWork, IntentClarify, IntentUnsupported}}}}
	raw, e := c.structuredReply(ctx, intentrouting.Prompt, input, schema, 96)
	if e != nil {
		return "", e
	}
	return decodeIntent(raw)
}
