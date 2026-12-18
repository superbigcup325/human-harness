package feishu

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const HistoryLimit = 30
const HistoryWindow = 30 * time.Minute

var opaqueHistoryID = regexp.MustCompile(`^[a-z0-9A-Z_-]{1,124}$`)

func historyID(id, prefix string) bool {
	suffix, ok := strings.CutPrefix(id, prefix)
	return ok && opaqueHistoryID.MatchString(suffix)
}

type HistoryExcerpt struct{ ID, Text string }

type historyItem struct {
	ID      string `json:"message_id"`
	Chat    string `json:"chat_id"`
	Thread  string `json:"thread_id"`
	Kind    string `json:"msg_type"`
	Time    string `json:"create_time"`
	Deleted bool   `json:"deleted"`
	Sender  struct {
		Kind   string `json:"sender_type"`
		Tenant string `json:"tenant_key"`
	} `json:"sender"`
	Body struct {
		Content string `json:"content"`
	} `json:"body"`
}

// DiscussionHistory performs one bounded read. The container identifiers
// come from an authenticated inbound event, never command arguments.
func (c *Client) DiscussionHistory(ctx context.Context, m Message) ([]HistoryExcerpt, error) {
	if m.TenantKey == "" || m.TenantKey != c.cfg.TenantKey || m.ChatType != "group" ||
		!historyID(m.ChatID, "oc_") || !historyID(m.MessageID, "om_") || m.OccurredAt.IsZero() ||
		c.cfg.BotOpenID == "" || !slices.Contains(m.MentionOpenIDs, c.cfg.BotOpenID) {
		return nil, errors.New("feishu: invalid discussion history source")
	}
	q := url.Values{"container_id_type": {"chat"}, "container_id": {m.ChatID},
		"sort_type": {"ByCreateTimeDesc"}, "page_size": {strconv.Itoa(HistoryLimit)}}
	end := m.OccurredAt
	start := end.Add(-HistoryWindow)
	if m.ThreadID != "" {
		if !historyID(m.ThreadID, "omt_") {
			return nil, errors.New("feishu: invalid discussion thread")
		}
		q.Set("container_id_type", "thread")
		q.Set("container_id", m.ThreadID)
	} else {
		q.Set("start_time", strconv.FormatInt(start.Unix(), 10))
		q.Set("end_time", strconv.FormatInt(end.Unix()+1, 10))
	}
	var resp struct {
		Data struct {
			Items []historyItem `json:"items"`
		} `json:"data"`
	}
	if err := c.botCall(ctx, http.MethodGet, "/open-apis/im/v1/messages?"+q.Encode(), nil, &resp); err != nil {
		return nil, err
	}
	if len(resp.Data.Items) > HistoryLimit {
		return nil, errors.New("feishu: history exceeded requested page size")
	}
	sort.SliceStable(resp.Data.Items, func(i, j int) bool {
		return eventTime(resp.Data.Items[i].Time).Before(eventTime(resp.Data.Items[j].Time))
	})
	seen := map[string]bool{}
	var out []HistoryExcerpt
	for _, item := range resp.Data.Items {
		at := eventTime(item.Time)
		if item.Chat != m.ChatID || item.Thread != m.ThreadID || item.ID == m.MessageID || seen[item.ID] ||
			!historyID(item.ID, "om_") || item.Deleted || item.Sender.Kind != "user" ||
			item.Sender.Tenant != m.TenantKey || at.IsZero() || !at.Before(end) || (m.ThreadID == "" && at.Before(start)) {
			continue
		}
		if body, ok := textContent(item.Kind, item.Body.Content); ok && strings.TrimSpace(body) != "" {
			seen[item.ID] = true
			out = append(out, HistoryExcerpt{item.ID, mentionPattern.ReplaceAllString(body, "")})
		}
	}
	return out, nil
}

// ReplyDiscussionCard keeps topic excerpts in the topic that triggered them.
func (c *Client) ReplyDiscussionCard(ctx context.Context, messageID string, card Card) error {
	if !historyID(messageID, "om_") {
		return errors.New("feishu: invalid discussion reply anchor")
	}
	body, err := json.Marshal(cardPayload(card))
	if err != nil {
		return err
	}
	return c.botCall(ctx, http.MethodPost, "/open-apis/im/v1/messages/"+url.PathEscape(messageID)+"/reply",
		map[string]any{"msg_type": "interactive", "content": string(body), "reply_in_thread": true}, nil)
}
