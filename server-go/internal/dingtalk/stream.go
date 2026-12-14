package dingtalk

// stream.go is Stream mode: the robot asks the gateway for an endpoint and
// a ticket, dials it, and takes the robot's messages as CALLBACK frames,
// each answered with an ack; SYSTEM frames are the gateway's ping (echoed
// back) and its disconnect notice (dial again).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// TopicBotMessage is the robot's message callback.
const TopicBotMessage = "/v1.0/im/bot/messages/get"

// Frame is one Stream mode frame.
type Frame struct {
	SpecVersion string            `json:"specVersion,omitempty"`
	Type        string            `json:"type"`
	Headers     map[string]string `json:"headers"`
	Data        string            `json:"data"`
}

type ack struct {
	Code    int               `json:"code"`
	Headers map[string]string `json:"headers"`
	Message string            `json:"message"`
	Data    string            `json:"data"`
}

// Stream is one robot's Stream mode connection, dialled again whenever it
// drops.
type Stream struct {
	API *API
	// OnMessage gets each robot message; the ack goes back at once, before
	// it returns, so a long turn never makes the gateway send it again.
	OnMessage func(*Message)
	// OnState says when the connection comes up (nil) or goes down (err).
	OnState func(err error)
	// Backoff is the wait before dialling again (0: 2 s, doubling to 60 s).
	Backoff time.Duration
	// Keepalive is how often a WebSocket ping proves the link (0: 30 s); one
	// unanswered that long drops it.
	Keepalive time.Duration
	Sleep     func(ctx context.Context, d time.Duration)
}

func (s *Stream) sleep(ctx context.Context, d time.Duration) {
	if s.Sleep != nil {
		s.Sleep(ctx, d)
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// Run keeps the connection up until ctx ends.
func (s *Stream) Run(ctx context.Context) {
	wait := s.Backoff
	if wait <= 0 {
		wait = 2 * time.Second
	}
	delay := wait
	for ctx.Err() == nil {
		up, err := s.once(ctx)
		if ctx.Err() != nil {
			return
		}
		if s.OnState != nil {
			if err == nil {
				err = errors.New("DingTalk: the stream closed")
			}
			s.OnState(err)
		}
		if up {
			delay = wait
		}
		s.sleep(ctx, delay)
		delay = min(delay*2, 60*time.Second)
	}
}

// Open asks the gateway for an endpoint: it also proves the Client ID and
// secret.
func (s *Stream) Open(ctx context.Context) (string, error) {
	var out struct {
		Endpoint string `json:"endpoint"`
		Ticket   string `json:"ticket"`
	}
	a := s.API
	err := a.call(ctx, "POST", base(a.APIBase, DefaultAPIBase)+"/v1.0/gateway/connections/open", "", map[string]any{
		"clientId":     a.ClientID,
		"clientSecret": a.ClientSecret,
		"subscriptions": []map[string]string{
			{"type": "CALLBACK", "topic": TopicBotMessage},
		},
		"ua": "alma-go/1.0",
	}, &out)
	if err != nil {
		return "", err
	}
	if out.Endpoint == "" || out.Ticket == "" {
		return "", errors.New("DingTalk: the gateway gave no endpoint")
	}
	sep := "?"
	if strings.Contains(out.Endpoint, "?") {
		sep = "&"
	}
	return out.Endpoint + sep + "ticket=" + url.QueryEscape(out.Ticket), nil
}

// once is one connection: up says it opened.
func (s *Stream) once(ctx context.Context) (up bool, err error) {
	octx, cancel := context.WithTimeout(ctx, 20*time.Second)
	u, err := s.Open(octx)
	if err != nil {
		cancel()
		return false, err
	}
	conn, _, err := websocket.Dial(octx, u, &websocket.DialOptions{HTTPClient: s.API.HTTP})
	cancel()
	if err != nil {
		return false, err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(8 << 20)
	if s.OnState != nil {
		s.OnState(nil)
	}
	// An idle gateway sends nothing for minutes, so a quiet Read is no
	// sign of a dead link (a 90 s read deadline here dropped every idle
	// connection on the dot, Discord: Jason): a ping answered in time is.
	every := s.Keepalive
	if every <= 0 {
		every = 30 * time.Second
	}
	pctx, stop := context.WithCancel(ctx)
	defer stop()
	var dead atomic.Pointer[error]
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-pctx.Done():
				return
			case <-t.C:
			}
			c, cancel := context.WithTimeout(pctx, every)
			err := conn.Ping(c)
			cancel()
			if err != nil && pctx.Err() == nil {
				dead.Store(&err)
				conn.CloseNow()
				return
			}
		}
	}()
	for {
		_, raw, err := conn.Read(ctx)
		if err != nil {
			if e := dead.Load(); e != nil {
				return true, fmt.Errorf("DingTalk: no answer to a ping: %w", *e)
			}
			return true, err
		}
		var f Frame
		if json.Unmarshal(raw, &f) != nil {
			continue
		}
		reply, closing := s.handle(&f)
		if reply != nil {
			wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Write(wctx, websocket.MessageText, reply)
			cancel()
			if err != nil {
				return true, err
			}
		}
		if closing {
			conn.Close(websocket.StatusNormalClosure, "")
			return true, errors.New("DingTalk: the gateway asked to reconnect")
		}
	}
}

// handle answers a frame; closing says the gateway is about to drop the
// connection.
func (s *Stream) handle(f *Frame) (reply []byte, closing bool) {
	topic := f.Headers["topic"]
	id := f.Headers["messageId"]
	switch f.Type {
	case "SYSTEM":
		switch topic {
		case "ping":
			reply, _ = json.Marshal(ack{Code: 200, Headers: f.Headers, Message: "OK", Data: f.Data})
		case "disconnect":
			closing = true
		}
		return reply, closing
	case "CALLBACK":
		reply, _ = json.Marshal(ack{Code: 200, Headers: map[string]string{"contentType": "application/json", "messageId": id}, Message: "OK", Data: `{"response":null}`})
		if topic == TopicBotMessage && s.OnMessage != nil {
			if m, err := ParseMessage(f.Data); err == nil {
				s.OnMessage(m)
			}
		}
		return reply, false
	case "EVENT":
		reply, _ = json.Marshal(ack{Code: 200, Headers: map[string]string{"contentType": "application/json", "messageId": id}, Message: "OK", Data: `{"status":"SUCCESS","message":"success"}`})
		return reply, false
	}
	return nil, false
}

// Message is a robot message (the callback's data).
type Message struct {
	MsgID            string `json:"msgId"`
	MsgType          string `json:"msgtype"`
	ConversationID   string `json:"conversationId"`
	ConversationType string `json:"conversationType"` // "1" one-to-one, "2" group
	ConversationName string `json:"conversationTitle"`
	SenderID         string `json:"senderId"`
	SenderStaffID    string `json:"senderStaffId"`
	SenderNick       string `json:"senderNick"`
	RobotCode        string `json:"robotCode"`
	ChatbotUserID    string `json:"chatbotUserId"`
	SessionWebhook   string `json:"sessionWebhook"`
	WebhookExpiresMS int64  `json:"sessionWebhookExpiredTime"`
	CreateAtMS       int64  `json:"createAt"`
	IsInAtList       bool   `json:"isInAtList"`
	Text             struct {
		Content string `json:"content"`
	} `json:"text"`
	Content json.RawMessage `json:"content"`
}

// ParseMessage reads a callback's data.
func ParseMessage(data string) (*Message, error) {
	var m Message
	if err := json.Unmarshal([]byte(data), &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// IsGroup says whether it came from a group.
func (m *Message) IsGroup() bool { return m.ConversationType == "2" }

// UserID is who sent it: the staff id, which the robot's one-to-one send
// takes, else the sender id.
func (m *Message) UserID() string {
	if m.SenderStaffID != "" {
		return m.SenderStaffID
	}
	return m.SenderID
}

// ChatID is the chat it belongs to: a group's conversation id, or the
// sender for a one-to-one chat (a chat id the sends can use as is).
func (m *Message) ChatID() string {
	if m.IsGroup() {
		return m.ConversationID
	}
	return m.UserID()
}

// Target is where its answer goes.
func (m *Message) Target() Target {
	t := Target{Webhook: m.SessionWebhook}
	if m.WebhookExpiresMS > 0 {
		t.WebhookExpires = time.UnixMilli(m.WebhookExpiresMS)
	}
	if m.IsGroup() {
		t.ConversationID = m.ConversationID
	} else {
		t.UserID = m.UserID()
	}
	return t
}

// Attachment is a picture, file, voice or video a user sent.
type Attachment struct {
	Kind         string // picture, file, audio, video
	DownloadCode string
	FileName     string
}

// Body is the message's text and its attachments. A voice message's text
// is DingTalk's own recognition of it.
func (m *Message) Body() (string, []Attachment) {
	var c struct {
		DownloadCode        string `json:"downloadCode"`
		PictureDownloadCode string `json:"pictureDownloadCode"`
		FileName            string `json:"fileName"`
		Recognition         string `json:"recognition"`
		RichText            []struct {
			Text                string `json:"text"`
			Type                string `json:"type"`
			DownloadCode        string `json:"downloadCode"`
			PictureDownloadCode string `json:"pictureDownloadCode"`
		} `json:"richText"`
	}
	if len(m.Content) > 0 {
		_ = json.Unmarshal(m.Content, &c)
	}
	code := c.DownloadCode
	if code == "" {
		code = c.PictureDownloadCode
	}
	switch m.MsgType {
	case "text":
		return strings.TrimSpace(m.Text.Content), nil
	case "richText":
		var b strings.Builder
		var atts []Attachment
		for _, r := range c.RichText {
			if r.Text != "" {
				b.WriteString(r.Text)
			}
			dc := r.DownloadCode
			if dc == "" {
				dc = r.PictureDownloadCode
			}
			if dc != "" && (r.Type == "picture" || r.Type == "") {
				atts = append(atts, Attachment{Kind: "picture", DownloadCode: dc})
			}
		}
		return strings.TrimSpace(b.String()), atts
	case "picture":
		return "", []Attachment{{Kind: "picture", DownloadCode: code}}
	case "audio":
		return strings.TrimSpace(c.Recognition), nil
	case "file":
		return "", []Attachment{{Kind: "file", DownloadCode: code, FileName: c.FileName}}
	case "video":
		return "", []Attachment{{Kind: "video", DownloadCode: code, FileName: c.FileName}}
	}
	return strings.TrimSpace(m.Text.Content), nil
}
