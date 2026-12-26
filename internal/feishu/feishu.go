// Package feishu adapts the Feishu Open Platform to the workbench.
// Project authorization and OAuth state/session handling belong to the caller.
package feishu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	officialAPI       = "https://open.feishu.cn"
	officialAuthorize = "https://accounts.feishu.cn"
)

type Config struct {
	AppID, AppSecret string
	TenantKey        string
	BotOpenID        string
	APIBase          string // Defaults to the official Feishu Open Platform API.
	AuthorizeBase    string // Defaults to the official Feishu accounts host.
	RedirectURI      string
	HTTPClient       *http.Client
}

type Client struct {
	cfg  Config
	http *http.Client
	mu   sync.Mutex
	tok  string
	exp  time.Time
}

type Identity struct {
	OpenID, TenantKey, Name string
}

type Message struct {
	OccurredAt                                                                                       time.Time
	EventID, MessageID, ChatID, ChatType, SenderOpenID, TenantKey, Text, ReplyToID, RootID, ThreadID string
	MentionOpenIDs                                                                                   []string
}

type Reaction struct {
	OccurredAt                                                   time.Time
	EventID, MessageID, ChatID, OperatorOpenID, TenantKey, Emoji string
}

type CardAction struct {
	OccurredAt                                            time.Time
	EventID, MessageID, ChatID, OperatorOpenID, TenantKey string
	Value                                                 map[string]string
}

type Handlers struct {
	Message  func(context.Context, Message) error
	Reaction func(context.Context, Reaction) error
	Card     func(context.Context, CardAction) (toast string, err error)
}

type Card struct {
	Title, Text string
	Buttons     []Button
}

type Button struct {
	Text  string
	Value map[string]string
}

// APIError excludes response bodies and URLs, which can contain private data.
type APIError struct {
	HTTPStatus int
	Code       int
}

func (e *APIError) Error() string {
	return fmt.Sprintf("feishu: API rejected request (HTTP %d, code %d)", e.HTTPStatus, e.Code)
}

func New(cfg Config) (*Client, error) {
	if cfg.AppID == "" || cfg.AppSecret == "" {
		return nil, errors.New("feishu: app ID and secret are required")
	}
	if cfg.APIBase == "" {
		cfg.APIBase = officialAPI
	}
	if cfg.AuthorizeBase == "" {
		cfg.AuthorizeBase = officialAuthorize
	}
	for _, value := range []string{cfg.APIBase, cfg.AuthorizeBase} {
		u, err := url.Parse(value)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
			(u.Scheme != "https" && (u.Scheme != "http" || !loopback(u.Hostname()))) ||
			(u.Path != "" && u.Path != "/") {
			return nil, errors.New("feishu: invalid API or authorization base URL")
		}
	}
	cfg.APIBase = strings.TrimRight(cfg.APIBase, "/")
	cfg.AuthorizeBase = strings.TrimRight(cfg.AuthorizeBase, "/")
	if cfg.RedirectURI != "" {
		u, err := url.Parse(cfg.RedirectURI)
		if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" ||
			(u.Scheme != "https" && (u.Scheme != "http" || !loopback(u.Hostname()))) {
			return nil, errors.New("feishu: invalid OAuth redirect URL")
		}
	}
	hc := http.Client{}
	if cfg.HTTPClient != nil {
		hc = *cfg.HTTPClient
	}
	if hc.Timeout <= 0 {
		hc.Timeout = 12 * time.Second
	}
	// Never forward app credentials, OAuth codes, or tokens across a redirect.
	hc.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &Client{cfg: cfg, http: &hc}, nil
}

func loopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// AuthorizeURL constructs the third-party website OAuth URL. The caller must
// generate and verify a session-bound, one-time state value and PKCE verifier.
func (c *Client) AuthorizeURL(state, challenge string) (string, error) {
	if c.cfg.RedirectURI == "" || state == "" {
		return "", errors.New("feishu: OAuth redirect and state are required")
	}
	q := url.Values{
		"client_id":     {c.cfg.AppID},
		"redirect_uri":  {c.cfg.RedirectURI},
		"response_type": {"code"},
		"state":         {state},
	}
	if challenge != "" {
		q.Set("code_challenge", challenge)
		q.Set("code_challenge_method", "S256")
	}
	return c.cfg.AuthorizeBase + "/open-apis/authen/v1/authorize?" + q.Encode(), nil
}

// Exchange exchanges a caller-validated callback code and reads its authenticated
// open_id and tenant. The user access token is not returned or persisted.
func (c *Client) Exchange(ctx context.Context, code, verifier string) (Identity, error) {
	if c.cfg.RedirectURI == "" || code == "" {
		return Identity{}, errors.New("feishu: missing OAuth code or redirect URI")
	}
	body := map[string]string{
		"grant_type": "authorization_code", "client_id": c.cfg.AppID,
		"client_secret": c.cfg.AppSecret, "code": code, "redirect_uri": c.cfg.RedirectURI,
	}
	if verifier != "" {
		body["code_verifier"] = verifier
	}
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := c.call(ctx, http.MethodPost, "/open-apis/authen/v2/oauth/token", "", body, &token); err != nil {
		return Identity{}, err
	}
	if token.AccessToken == "" {
		return Identity{}, errors.New("feishu: OAuth response missing access token")
	}
	var resp struct {
		Data struct {
			OpenID    string `json:"open_id"`
			TenantKey string `json:"tenant_key"`
			Name      string `json:"name"`
		} `json:"data"`
	}
	if err := c.call(ctx, http.MethodGet, "/open-apis/authen/v1/user_info", token.AccessToken, nil, &resp); err != nil {
		return Identity{}, err
	}
	if resp.Data.OpenID == "" || resp.Data.TenantKey == "" ||
		(c.cfg.TenantKey != "" && c.cfg.TenantKey != resp.Data.TenantKey) {
		return Identity{}, errors.New("feishu: OAuth identity is missing or outside the configured tenant")
	}
	return Identity{
		OpenID: resp.Data.OpenID, TenantKey: resp.Data.TenantKey, Name: resp.Data.Name,
	}, nil
}

func (c *Client) call(ctx context.Context, method, path, token string, input, output any) error {
	var body io.Reader
	if input != nil {
		b, err := json.Marshal(input)
		if err != nil {
			return errors.New("feishu: could not encode API request")
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.APIBase+path, body)
	if err != nil {
		return errors.New("feishu: could not construct API request")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("feishu: transport request failed")
	}
	defer resp.Body.Close()
	const maxResponse = 2 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse {
		return &APIError{HTTPStatus: resp.StatusCode}
	}
	var envelope struct {
		Code *int `json:"code"`
	}
	err = json.Unmarshal(data, &envelope)
	if resp.StatusCode/100 != 2 || err != nil || envelope.Code == nil || *envelope.Code != 0 {
		apiErr := &APIError{HTTPStatus: resp.StatusCode}
		if envelope.Code != nil {
			apiErr.Code = *envelope.Code
		}
		return apiErr
	}
	if output != nil && json.Unmarshal(data, output) != nil {
		return errors.New("feishu: malformed API response")
	}
	return nil
}

// BotOpenID resolves the current application's bot identity without reading people or chats.
func (c *Client) BotOpenID(ctx context.Context) (string, error) {
	token, err := c.tenantToken(ctx)
	if err != nil {
		return "", err
	}
	var response struct {
		Bot struct {
			OpenID string `json:"open_id"`
		} `json:"bot"`
	}
	if err = c.call(ctx, http.MethodGet, "/open-apis/bot/v3/info", token, nil, &response); err != nil {
		return "", err
	}
	if !strings.HasPrefix(response.Bot.OpenID, "ou_") {
		return "", errors.New("feishu: bot identity not available")
	}
	return response.Bot.OpenID, nil
}

func (c *Client) tenantToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tok != "" && time.Now().Before(c.exp) {
		return c.tok, nil
	}
	var resp struct {
		Token  string `json:"tenant_access_token"`
		Expire int64  `json:"expire"`
	}
	err := c.call(ctx, http.MethodPost,
		"/open-apis/auth/v3/tenant_access_token/internal", "",
		map[string]string{"app_id": c.cfg.AppID, "app_secret": c.cfg.AppSecret}, &resp,
	)
	if err != nil {
		return "", err
	}
	if resp.Token == "" || resp.Expire <= 0 {
		return "", errors.New("feishu: missing tenant token or expiry")
	}
	if resp.Expire > 30 && resp.Expire <= 86400 {
		c.tok = resp.Token
		c.exp = time.Now().Add(time.Duration(resp.Expire-30) * time.Second)
	}
	return resp.Token, nil
}

func (c *Client) botCall(ctx context.Context, method, path string, in, out any) error {
	token, err := c.tenantToken(ctx)
	if err != nil {
		return err
	}
	err = c.call(ctx, method, path, token, in, out)
	var apiErr *APIError
	if errors.As(err, &apiErr) && (apiErr.HTTPStatus == 401 || apiErr.Code == 99991663 || apiErr.Code == 99991664 || apiErr.Code == 99991665) {
		c.mu.Lock()
		if c.tok == token {
			c.tok = ""
		}
		c.mu.Unlock()
		// Do not automatically retry writes; callers decide how to handle retries.
	}
	return err
}

func (c *Client) SendText(ctx context.Context, chatID, text string) error {
	return c.send(ctx, chatID, "text", map[string]string{"text": text})
}

func cardPayload(card Card) map[string]any {
	elements := []any{
		map[string]any{"tag": "div", "text": map[string]string{"tag": "plain_text", "content": card.Text}},
	}
	if len(card.Buttons) > 0 {
		actions := make([]any, 0, len(card.Buttons))
		for _, b := range card.Buttons {
			actions = append(actions, map[string]any{
				"tag": "button", "type": "default",
				"text":  map[string]string{"tag": "plain_text", "content": b.Text},
				"value": b.Value,
			})
		}
		elements = append(elements, map[string]any{"tag": "action", "actions": actions})
	}
	payload := map[string]any{"elements": elements}
	if card.Title != "" {
		payload["header"] = map[string]any{
			"title": map[string]string{"tag": "plain_text", "content": card.Title},
		}
	}
	return payload
}

func (c *Client) SendCard(ctx context.Context, chatID string, card Card) error {
	return c.send(ctx, chatID, "interactive", cardPayload(card))
}

func (c *Client) send(ctx context.Context, chatID, typ string, content any) error {
	if chatID == "" {
		return errors.New("feishu: missing chat ID")
	}
	b, err := json.Marshal(content)
	if err != nil {
		return errors.New("feishu: could not encode message")
	}
	return c.botCall(ctx, http.MethodPost, "/open-apis/im/v1/messages?receive_id_type=chat_id",
		map[string]string{"receive_id": chatID, "msg_type": typ, "content": string(b)}, nil)
}

// IsChatMember uses the group member listing rather than is_in_chat, which
// checks the caller represented by the tenant token (the bot), not the user.
func (c *Client) IsChatMember(ctx context.Context, chatID, openID string) (bool, error) {
	if chatID == "" || openID == "" {
		return false, errors.New("feishu: missing chat or member ID")
	}
	q := url.Values{"member_id_type": {"open_id"}, "page_size": {"100"}}
	seen := map[string]bool{}
	for page := 0; page < 100; page++ {
		var resp struct {
			Data struct {
				Items []struct {
					MemberID  string `json:"member_id"`
					TenantKey string `json:"tenant_key"`
				} `json:"items"`
				SecurityLimited bool   `json:"trigger_security_conf_limit"`
				HasMore         bool   `json:"has_more"`
				PageToken       string `json:"page_token"`
			} `json:"data"`
		}
		path := "/open-apis/im/v1/chats/" + url.PathEscape(chatID) + "/members?" + q.Encode()
		if err := c.botCall(ctx, http.MethodGet, path, nil, &resp); err != nil {
			return false, err
		}
		for _, member := range resp.Data.Items {
			if member.MemberID == openID &&
				(c.cfg.TenantKey == "" || c.cfg.TenantKey == member.TenantKey) {
				return true, nil
			}
		}
		if resp.Data.SecurityLimited {
			return false, errors.New("feishu: group member roster restricted by tenant security policy")
		}
		if !resp.Data.HasMore {
			return false, nil
		}
		pageToken := resp.Data.PageToken
		if pageToken == "" || seen[pageToken] {
			return false, errors.New("feishu: invalid group member pagination")
		}
		seen[pageToken] = true
		q.Set("page_token", pageToken)
	}
	return false, errors.New("feishu: group member pagination limit reached")
}

func textContent(msgType, content string) (string, bool) {
	if msgType == "post" {
		return readPost(content)
	}
	if msgType != "text" {
		return "", false
	}
	var data struct {
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(content), &data) != nil {
		return "", false
	}
	return strings.TrimSpace(data.Text), true
}

// GetMessage looks up exactly one message after the caller has authorized the
// trusted event. The Feishu API may omit chat_type; callers must not infer p2p.
func (c *Client) GetMessage(ctx context.Context, messageID string) (Message, error) {
	if messageID == "" {
		return Message{}, errors.New("feishu: missing message ID")
	}
	var resp struct {
		Data struct {
			Items []struct {
				MessageID  string `json:"message_id"`
				ChatID     string `json:"chat_id"`
				ChatType   string `json:"chat_type"`
				MsgType    string `json:"msg_type"`
				RootID     string `json:"root_id"`
				ParentID   string `json:"parent_id"`
				CreateTime string `json:"create_time"`
				Deleted    bool   `json:"deleted"`
				Sender     struct {
					ID         string `json:"id"`
					IDType     string `json:"id_type"`
					SenderType string `json:"sender_type"`
					TenantKey  string `json:"tenant_key"`
				} `json:"sender"`
				Body struct {
					Content string `json:"content"`
				} `json:"body"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := c.botCall(ctx, http.MethodGet, "/open-apis/im/v1/messages/"+url.PathEscape(messageID)+"?user_id_type=open_id", nil, &resp); err != nil {
		return Message{}, err
	}
	for _, item := range resp.Data.Items {
		if item.MessageID != messageID || item.ChatID == "" || item.Deleted ||
			item.Sender.IDType != "open_id" || item.Sender.SenderType != "user" ||
			item.Sender.ID == "" || item.Sender.TenantKey == "" ||
			(c.cfg.TenantKey != "" && c.cfg.TenantKey != item.Sender.TenantKey) {
			continue
		}
		if body, ok := textContent(item.MsgType, item.Body.Content); ok && body != "" {
			return Message{MessageID: messageID, ChatID: item.ChatID, ChatType: item.ChatType, OccurredAt: eventTime(item.CreateTime),
				TenantKey: item.Sender.TenantKey, SenderOpenID: item.Sender.ID,
				ReplyToID: item.ParentID, RootID: item.RootID, Text: body}, nil
		}
	}
	return Message{}, errors.New("feishu: message unavailable or unsupported")
}
