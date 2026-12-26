// Package agenttools prepares presentation data only. It has no sender,
// callback handler, storage, credentials, or ticket mutation capability.
package agenttools

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"team-workbench-bot/internal/richtext"
)

type Platform string

const (
	Feishu   Platform = "feishu"
	Telegram Platform = "telegram"
	Text     Platform = "text"
)

var (
	ErrInvalidPreview = errors.New("invalid card preview")
	ErrInvalidAction  = errors.New("invalid confirmation action")
	ErrPlatform       = errors.New("unsupported presentation platform")
)

// Preview is untrusted presentation data. The host must supply an already
// authorized, appropriately redacted summary for the current conversation.
type Preview struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Action contains an opaque reference minted by trusted host code. It is an
// identifier, never proof that the person clicking can approve the action.
type Action struct {
	Label string
	Ref   string
}

// Rendered is for a trusted delivery adapter. Destinations are deliberately
// absent; they must be resolved and authorized separately by the host.
type Rendered struct {
	Fallback string        `json:"fallback"`
	Feishu   *FeishuCard   `json:"feishu,omitempty"`
	Telegram *TelegramCard `json:"telegram,omitempty"`
}

type FeishuCard struct {
	Title   string         `json:"title"`
	Text    string         `json:"text"`
	Buttons []FeishuButton `json:"buttons,omitempty"`
}

type FeishuButton struct {
	Text  string            `json:"text"`
	Value map[string]string `json:"value"`
}

type TelegramEntity struct {
	Type   string `json:"type"`
	Offset int    `json:"offset"`
	Length int    `json:"length"`
}

func TelegramMessage(m richtext.Message) TelegramCard {
	card := TelegramCard{Text: m.String()}
	offset := 0
	for i, line := range m {
		if i > 0 {
			offset++
		}
		for _, span := range line {
			length := units(span.Text)
			if span.Bold && length > 0 {
				card.Entities = append(card.Entities, TelegramEntity{Type: "bold", Offset: offset, Length: length})
			}
			offset += length
		}
	}
	return card
}

type TelegramCard struct {
	Entities    []TelegramEntity        `json:"entities,omitempty"`
	Text        string                  `json:"text"`
	ReplyMarkup *TelegramKeyboardMarkup `json:"reply_markup,omitempty"`
	// parse_mode is deliberately omitted. No user-controlled markup is parsed.
}

type TelegramKeyboardMarkup struct {
	InlineKeyboard [][]TelegramButton `json:"inline_keyboard"`
}

type TelegramButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data"`
}

const (
	maxTitleUnits  = 100
	maxBodyUnits   = 3000
	maxLabelUnits  = 64
	maxActions     = 4
	fallbackNotice = "此处仅展示预览。请返回原工单草稿进行确认。"
)

// 24–60 base64url characters leave room for a distinct callback namespace;
// prefixed Telegram callback data stays within its official 1–64 byte limit.
var refPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{24,60}$`)

func units(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r > '\uFFFF' {
			n++
		}
	}
	return n
}

func clean(s string, max int, multiline bool) (string, bool) {
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) || s == "" || units(s) > max {
		return "", false
	}
	for _, r := range s {
		// Decline direction overrides, zero-width format controls and
		// other formatting used to make a plain-text preview misleading.
		if (unicode.IsControl(r) && !(multiline && r == '\n')) ||
			unicode.Is(unicode.Cf, r) || (!multiline && (r == '\u2028' || r == '\u2029')) {
			return "", false
		}
	}
	return s, true
}

func normalizedPreview(p Preview) (Preview, error) {
	title, okTitle := clean(p.Title, maxTitleUnits, false)
	body, okBody := clean(p.Body, maxBodyUnits, true)
	if !okTitle || !okBody {
		return Preview{}, ErrInvalidPreview
	}
	return Preview{Title: title, Body: body}, nil
}

// Render renders a previously authorized preview. Only trusted host code may
// attach actions; this function is intentionally not in the model registry.
func Render(platform Platform, p Preview, actions []Action) (Rendered, error) {
	p, err := normalizedPreview(p)
	if err != nil {
		return Rendered{}, err
	}
	if platform != Feishu && platform != Telegram && platform != Text {
		return Rendered{}, ErrPlatform
	}
	if len(actions) > maxActions {
		return Rendered{}, ErrInvalidAction
	}
	buttons := make([]Action, 0, len(actions))
	seen := map[string]bool{}
	for _, action := range actions {
		label, ok := clean(action.Label, maxLabelUnits, false)
		if !ok || !refPattern.MatchString(action.Ref) || seen[action.Ref] {
			return Rendered{}, ErrInvalidAction
		}
		seen[action.Ref] = true
		buttons = append(buttons, Action{Label: label, Ref: action.Ref})
	}

	message := p.Title + "\n\n" + p.Body
	out := Rendered{Fallback: message + "\n\n" + fallbackNotice}
	switch platform {
	case Feishu:
		out.Feishu = &FeishuCard{Title: p.Title, Text: p.Body}
		for _, b := range buttons {
			out.Feishu.Buttons = append(out.Feishu.Buttons, FeishuButton{
				Text: b.Label, Value: map[string]string{"agent_card_ref": b.Ref},
			})
		}
	case Telegram:
		card := TelegramMessage(richtext.Headed(message))
		out.Telegram = &card
		if len(buttons) != 0 {
			out.Telegram.ReplyMarkup = &TelegramKeyboardMarkup{}
			for _, b := range buttons {
				out.Telegram.ReplyMarkup.InlineKeyboard = append(out.Telegram.ReplyMarkup.InlineKeyboard, []TelegramButton{{Text: b.Label, CallbackData: "wb1:" + b.Ref}})
			}
		}
	}
	return out, nil
}

// ParseTelegramReference validates only the namespace and syntax. The caller
// must bind the reference to the actor, origin, draft revision and one-time
// authorization before handing it to the canonical confirmation service.
func ParseTelegramReference(data string) (string, error) {
	ref, ok := strings.CutPrefix(data, "wb1:")
	if !ok || !refPattern.MatchString(ref) {
		return "", fmt.Errorf("%w: telegram reference", ErrInvalidAction)
	}
	return ref, nil
}
