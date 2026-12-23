package feishu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/pkg/errors"
	"go.uber.org/multierr"

	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/webhook"
)

// appCredentials returns the platform's app from the AppIMSetting.
func (p *Platform) appCredentials(setting *storepb.AppIMSetting) (id, secret string, ok bool) {
	for _, s := range setting.GetSettings() {
		if s.Type != p.webhookType {
			continue
		}
		if p.webhookType == storepb.WebhookType_LARK {
			return s.GetLark().GetAppId(), s.GetLark().GetAppSecret(), s.GetLark() != nil
		}
		return s.GetFeishu().GetAppId(), s.GetFeishu().GetAppSecret(), s.GetFeishu() != nil
	}
	return "", "", false
}

// WebhookResponse is the API message for Feishu and Lark webhook response.
type WebhookResponse struct {
	Code    int    `json:"code"`
	Message string `json:"msg"`
}

// WebhookCardConfig is the API message for Feishu and Lark webhook card config.
type WebhookCardConfig struct {
	WideScreenMode bool `json:"wide_screen_mode,omitempty"`
	EnableForward  bool `json:"enable_forward,omitempty"`
}

// WebhookMarkdownSection is the API message for Feishu and Lark webhook card i18n content markdown.
type WebhookMarkdownSection struct {
	Tag     string `json:"tag,omitempty"`
	Content string `json:"content,omitempty"`
}

// WebhookCardI18nElements is the API message for Feishu and Lark webhook card i18n content.
type WebhookCardI18nElements struct {
	English []WebhookMarkdownSection `json:"en_us"`
}

// WebhookCardHeaderTitle is the API message for Feishu and Lark webhook card header title.
type WebhookCardHeaderTitle struct {
	Content string `json:"content"`
	Tag     string `json:"tag"`
}

// WebhookCardHeader is the API message for Feishu and Lark webhook card header.
type WebhookCardHeader struct {
	Title WebhookCardHeaderTitle `json:"title"`
}

// WebhookCard is the API message for Feishu and Lark webhook card.
type WebhookCard struct {
	Config       WebhookCardConfig       `json:"config"`
	Header       WebhookCardHeader       `json:"header"`
	I18nElements WebhookCardI18nElements `json:"i18n_elements"`
}

// Webhook is the API message for Feishu and Lark webhooks.
type Webhook struct {
	MessageType string       `json:"msg_type"`
	Card        *WebhookCard `json:"card,omitempty"`
}

func init() {
	webhook.Register(storepb.WebhookType_FEISHU, Feishu)
	webhook.Register(storepb.WebhookType_LARK, Lark)
}

// Post implements webhook.Receiver.
func (p *Platform) Post(context webhook.Context) error {
	if context.DirectMessage && len(context.MentionEndUsers) > 0 {
		if p.postDirectMessage(context) {
			return nil
		}
	}
	return postMessage(context)
}

func (p *Platform) postDirectMessage(webhookCtx webhook.Context) bool {
	id, secret, ok := p.appCredentials(webhookCtx.IMSetting)
	if !ok {
		return false
	}
	provider := p.newProvider(id, secret)

	ctx := context.Background()

	sent := map[string]bool{}

	if err := webhook.Retry(ctx, func() error {
		var errs error

		var emails []string
		for _, u := range webhookCtx.MentionEndUsers {
			if sent[u.Email] {
				continue
			}
			emails = append(emails, u.Email)
		}

		idByEmail, err := provider.getIDByEmail(ctx, emails)
		if err != nil {
			return errors.Wrapf(err, "failed to get id by email")
		}

		for _, u := range webhookCtx.MentionEndUsers {
			if sent[u.Email] {
				continue
			}
			id, ok := idByEmail[u.Email]
			if !ok {
				continue
			}
			err := provider.sendMessage(ctx, id, getMessageCard(webhookCtx))
			if err != nil {
				err = errors.Wrapf(err, "failed to send message")
				multierr.AppendInto(&errs, err)
			}
			sent[u.Email] = true
		}
		return errs
	}); err != nil {
		slog.Warn("failed to send direct message to "+strings.ToLower(p.webhookType.String())+" user", log.BBError(err))
		return false
	}

	return true
}

func postMessage(context webhook.Context) error {
	post := Webhook{
		MessageType: "interactive",
		Card:        getMessageCard(context),
	}
	body, err := json.Marshal(post)
	if err != nil {
		return errors.Wrapf(err, "failed to marshal webhook POST request to %s", context.URL)
	}
	req, err := http.NewRequest("POST",
		context.URL, bytes.NewBuffer(body))
	if err != nil {
		return errors.Wrapf(err, "failed to construct webhook POST request to %s", context.URL)
	}

	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{
		Timeout: webhook.Timeout,
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.Wrapf(err, "failed to POST webhook to %s", context.URL)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return errors.Wrapf(err, "failed to read POST webhook response from %s", context.URL)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return errors.Errorf("failed to POST webhook %s, status code: %d, response body: %s", context.URL, resp.StatusCode, b)
	}

	webhookResponse := &WebhookResponse{}
	if err := json.Unmarshal(b, webhookResponse); err != nil {
		return errors.Wrapf(err, "malformed webhook response from %s", context.URL)
	}

	if webhookResponse.Code != 0 {
		return errors.Errorf("%s", webhookResponse.Message)
	}

	return nil
}

func getMessageCard(context webhook.Context) *WebhookCard {
	var markdownBuf strings.Builder

	if context.Description != "" {
		_, _ = fmt.Fprintf(&markdownBuf, "%s\n", context.Description)
	}

	for _, meta := range context.GetMetaList() {
		_, _ = fmt.Fprintf(&markdownBuf, "**%s**: %s\n", meta.Name, meta.Value)
	}

	if context.ActorName != "" {
		_, _ = fmt.Fprintf(&markdownBuf, "**Actor**: %s (%s)\n", context.ActorName, context.ActorEmail)
	}
	_, _ = fmt.Fprintf(&markdownBuf, "[View in Bytebase](%s)", context.Link)

	return &WebhookCard{
		Config: WebhookCardConfig{
			WideScreenMode: true,
			EnableForward:  true,
		},
		Header: WebhookCardHeader{
			Title: WebhookCardHeaderTitle{
				Content: context.Title,
				Tag:     "plain_text",
			},
		},
		I18nElements: WebhookCardI18nElements{
			English: []WebhookMarkdownSection{
				{
					Tag:     "markdown",
					Content: markdownBuf.String(),
				},
			},
		},
	}
}
