package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"team-workbench-bot/internal/core"
)

// OpenAICompatible uses an operator-configured Chat Completions endpoint. The endpoint is fixed by
// operator configuration; chat and model output never control where requests go.
type OpenAICompatible struct {
	endpoint, token, model string
	client                 *http.Client
	extra                  []*regexp.Regexp
}

func NewOpenAICompatible(base, token, model string, extra []*regexp.Regexp) (*OpenAICompatible, error) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" ||
		(u.Path != "/v1" && u.Path != "/v1/") || u.RawPath != "" {
		return nil, errors.New("model API requires a valid base URL ending in /v1")
	}
	if u.Scheme != "https" {
		ip, parseErr := netip.ParseAddr(u.Hostname())
		if u.Scheme != "http" || parseErr != nil || !ip.IsLoopback() || ip.Zone() != "" {
			return nil, errors.New("model API requires HTTPS or a numeric loopback HTTP address")
		}
	}
	if token == "" || strings.TrimSpace(model) == "" {
		return nil, errors.New("未配置兼容模型 API 的令牌或模型")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &OpenAICompatible{
		endpoint: strings.TrimSuffix(base, "/") + "/chat/completions",
		token:    token, model: model, extra: extra,
		client: &http.Client{Transport: transport, Timeout: 24 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

func (a *OpenAICompatible) Extract(ctx context.Context, input string, previous core.Fields) (Decision, error) {
	if Suspicious(input) || len(input) > 12000 {
		return Decision{}, errors.New("该内容不能自动处理，请用网页手动建单")
	}
	previous.Title = Redact(previous.Title, a.extra)
	previous.Description = Redact(previous.Description, a.extra)
	previous.Acceptance = Redact(previous.Acceptance, a.extra)
	previous.Priority = Redact(previous.Priority, a.extra)
	previous.Due = Redact(previous.Due, a.extra)
	raw, _ := json.Marshal(map[string]any{"message": Redact(input, a.extra), "draft": previous})
	system := draftInstruction + " 严格返回一个 JSON 对象，且仅包含 is_request（布尔值）、fields（对象，固定包含 title、description、priority、due、acceptance，均为字符串）。"
	content, err := a.jsonReply(ctx, system, string(raw), 1800)
	if err != nil {
		return Decision{}, err
	}
	var decoded struct {
		IsRequest *bool        `json:"is_request"`
		Fields    *core.Fields `json:"fields"`
	}
	d := json.NewDecoder(strings.NewReader(content))
	d.DisallowUnknownFields()
	var extra any
	if d.Decode(&decoded) != nil || decoded.IsRequest == nil || decoded.Fields == nil || d.Decode(&extra) != io.EOF {
		return Decision{}, errors.New("模型 API 返回的草稿格式不符")
	}
	return Decision{IsRequest: *decoded.IsRequest, Fields: *decoded.Fields}, nil
}

// jsonReply shares the same fixed destination and response limits
// across typed operations. Neither request contains a model-controlled tool.
func (a *OpenAICompatible) jsonReply(ctx context.Context, system, input string, maxTokens int) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"model": a.model, "max_tokens": maxTokens, "stream": false,
		"messages":        []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": input}},
		"response_format": map[string]string{"type": "json_object"},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", errors.New("模型 API 请求无效")
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		return "", errors.New("模型 API 连接失败")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("模型 API 请求失败（%d）", res.StatusCode)
	}
	const limit = 128 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return "", errors.New("模型 API 响应不可读或超限")
	}
	var response struct {
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Content string
				Refusal string
			}
		}
	}
	if json.Unmarshal(data, &response) != nil || len(response.Choices) != 1 || response.Choices[0].Finish != "stop" || response.Choices[0].Message.Refusal != "" {
		return "", errors.New("模型 API 未返回完整结果")
	}
	return response.Choices[0].Message.Content, nil
}
