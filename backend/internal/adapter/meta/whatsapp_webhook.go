package meta

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The webhook's object and fields of WhatsApp (check 33).
const (
	webhookObjectWhatsApp = "whatsapp_business_account"
	fieldMessages         = "messages"
	fieldTemplateStatus   = "message_template_status_update"
	fieldQuality          = "phone_number_quality_update"
	maxTemplateReason     = 1000
)

var (
	// waIDPattern is a sender's wa_id: digits only.
	waIDPattern = regexp.MustCompile(`^[0-9]{10,15}$`)
	// templateEventPattern is a template event's shape: APPROVED, REJECTED…
	templateEventPattern = regexp.MustCompile(`^[A-Z_]{1,40}$`)
	// messageStatuses are the statuses of a message the campaigns follow.
	messageStatuses = map[string]bool{"sent": true, "delivered": true, "read": true, "failed": true}
)

type waWebhookBody struct {
	Object *string `json:"object"`
	Entry  *[]struct {
		ID      webhookID `json:"id"`
		Time    int64     `json:"time"`
		Changes []struct {
			Field string          `json:"field"`
			Value json.RawMessage `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

type waMessagesValue struct {
	Statuses []struct {
		ID        string    `json:"id"`
		Status    string    `json:"status"`
		Timestamp webhookID `json:"timestamp"`
		Errors    []struct {
			Code int `json:"code"`
		} `json:"errors"`
	} `json:"statuses"`
	Messages []struct {
		From      string    `json:"from"`
		ID        string    `json:"id"`
		Timestamp webhookID `json:"timestamp"`
		Type      string    `json:"type"`
		Text      struct {
			Body string `json:"body"`
		} `json:"text"`
		Button struct {
			Text string `json:"text"`
		} `json:"button"`
		Interactive struct {
			ButtonReply struct {
				Title string `json:"title"`
			} `json:"button_reply"`
		} `json:"interactive"`
	} `json:"messages"`
}

type waTemplateValue struct {
	Event      string    `json:"event"`
	TemplateID webhookID `json:"message_template_id"`
	Reason     *string   `json:"reason"`
}

type waQualityValue struct {
	DisplayPhoneNumber string `json:"display_phone_number"`
}

// ParseWhatsAppWebhook reads the WhatsApp changes of a Meta webhook body,
// already checked with VerifySignature (ADR 0043, phase 5). Only object
// whatsapp_business_account counts; each entry's id is the WhatsApp
// Business account, which alone chooses the store. It keeps Meta's ids and
// nothing of a person but a stop's sender:
//   - a message's status (sent, delivered, read, failed) with its error
//     code, never the recipient;
//   - an incoming text, button or quick reply only when it is a stop
//     (campaigns.IsStopWord), with the sender's number and the message id;
//     every other incoming message is dropped unread, its text never kept;
//   - a template's event with Meta's reason ("NONE" is none);
//   - a quality or limit change of the number.
//
// A change with an id of the wrong shape is dropped; another object or field
// gives no change and no error. A body that is not JSON, or has no object or
// no entry list, is an error matching shared.ErrInvalid.
func ParseWhatsAppWebhook(body []byte) ([]appcampaigns.Change, error) {
	var b waWebhookBody
	if err := json.Unmarshal(body, &b); err != nil || b.Object == nil || b.Entry == nil {
		return nil, fmt.Errorf("meta webhook: not a notification: %w", shared.ErrInvalid)
	}
	if *b.Object != webhookObjectWhatsApp {
		return nil, nil
	}
	var out []appcampaigns.Change
	for _, e := range *b.Entry {
		waba := string(e.ID)
		if !metaIDPattern.MatchString(waba) {
			continue
		}
		for _, c := range e.Changes {
			out = append(out, changesOf(waba, unixTime(e.Time), c.Field, c.Value)...)
		}
	}
	return out, nil
}

// changesOf reads one change of an account; a value that does not decode
// gives none.
func changesOf(waba string, at time.Time, field string, raw json.RawMessage) []appcampaigns.Change {
	switch field {
	case fieldMessages:
		var v waMessagesValue
		if json.Unmarshal(raw, &v) != nil {
			return nil
		}
		return append(statusChanges(waba, v), stopChanges(waba, v)...)
	case fieldTemplateStatus:
		var v waTemplateValue
		if json.Unmarshal(raw, &v) != nil {
			return nil
		}
		return templateChange(waba, at, v)
	case fieldQuality:
		var v waQualityValue
		if json.Unmarshal(raw, &v) != nil {
			return nil
		}
		ref := digitsOf(v.DisplayPhoneNumber)
		if !waIDPattern.MatchString(ref) {
			return nil
		}
		return []appcampaigns.Change{{WABAID: waba, Kind: appcampaigns.EventQuality, RefID: ref, OccurredAt: at}}
	}
	return nil
}

func statusChanges(waba string, v waMessagesValue) []appcampaigns.Change {
	var out []appcampaigns.Change
	for _, s := range v.Statuses {
		if !messageIDPattern.MatchString(s.ID) || !messageStatuses[s.Status] {
			continue
		}
		c := appcampaigns.Change{
			WABAID: waba, Kind: appcampaigns.EventMessageStatus, RefID: s.ID, Status: s.Status, OccurredAt: unixText(s.Timestamp),
		}
		if len(s.Errors) > 0 && s.Errors[0].Code > 0 {
			c.ErrorCode = s.Errors[0].Code
		}
		out = append(out, c)
	}
	return out
}

// stopChanges keeps the incoming messages that are a stop, and reads no
// other: Encomendo is not an inbox.
func stopChanges(waba string, v waMessagesValue) []appcampaigns.Change {
	var out []appcampaigns.Change
	for _, m := range v.Messages {
		var text string
		switch m.Type {
		case "text":
			text = m.Text.Body
		case "button":
			text = m.Button.Text
		case "interactive":
			text = m.Interactive.ButtonReply.Title
		default:
			continue
		}
		if !campaigns.IsStopWord(text) || !messageIDPattern.MatchString(m.ID) || !waIDPattern.MatchString(m.From) {
			continue
		}
		out = append(out, appcampaigns.Change{
			WABAID: waba, Kind: appcampaigns.EventStop, RefID: m.ID, From: m.From, OccurredAt: unixText(m.Timestamp),
		})
	}
	return out
}

func templateChange(waba string, at time.Time, v waTemplateValue) []appcampaigns.Change {
	id := string(v.TemplateID)
	if !metaIDPattern.MatchString(id) || !templateEventPattern.MatchString(v.Event) {
		return nil
	}
	c := appcampaigns.Change{WABAID: waba, Kind: appcampaigns.EventTemplateStatus, RefID: id, Status: v.Event, OccurredAt: at}
	if v.Reason != nil {
		reason := strings.TrimSpace(*v.Reason)
		if reason != noReason && utf8.ValidString(reason) {
			if utf8.RuneCountInString(reason) > maxTemplateReason {
				reason = string([]rune(reason)[:maxTemplateReason])
			}
			c.Reason = reason
		}
	}
	return []appcampaigns.Change{c}
}

// unixText reads Unix seconds written as text or a number; zero for none.
func unixText(id webhookID) time.Time {
	secs, err := strconv.ParseInt(string(id), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return unixTime(secs)
}

func unixTime(secs int64) time.Time {
	if secs <= 0 {
		return time.Time{}
	}
	return time.Unix(secs, 0).UTC()
}
