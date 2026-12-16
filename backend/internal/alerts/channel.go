package alerts

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shjeon0708/kubedb-manager/backend/internal/apperr"
)

// Channel is a place alerts are sent to.
type Channel struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Type    string            `json:"type"`
	Enabled bool              `json:"enabled"`
	Config  map[string]string `json:"config"`
}

// Masked replaces stored secrets in API responses. Sending it back keeps the stored value.
const Masked = "********"

// ChannelField is one input of the channel form.
type ChannelField struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Placeholder string `json:"placeholder,omitempty"`
	Hint        string `json:"hint,omitempty"`
	Required    bool   `json:"required"`
	Secret      bool   `json:"secret"`
}

// ChannelType describes a kind of channel for the UI.
type ChannelType struct {
	Type   string         `json:"type"`
	Label  string         `json:"label"`
	Help   string         `json:"help"`
	Fields []ChannelField `json:"fields"`
}

// ChannelTypes is the list offered in the UI.
var ChannelTypes = []ChannelType{
	{"slack", "Slack", "In Slack, add the Incoming Webhooks app to a channel and copy its webhook URL. Mattermost uses the same format.",
		[]ChannelField{{Key: "url", Label: "Webhook URL", Placeholder: "https://hooks.slack.com/services/…", Required: true, Secret: true}}},
	{"discord", "Discord", "Channel settings → Integrations → Webhooks → New Webhook → Copy Webhook URL.",
		[]ChannelField{{Key: "url", Label: "Webhook URL", Placeholder: "https://discord.com/api/webhooks/…", Required: true, Secret: true}}},
	{"telegram", "Telegram", "Create a bot with @BotFather to get a token, then send the bot a message so that it may write to you.",
		[]ChannelField{{Key: "token", Label: "Bot token", Placeholder: "123456:ABC…", Required: true, Secret: true},
			{Key: "chatId", Label: "Chat ID", Placeholder: "123456789", Hint: "Ask @userinfobot for your ID; group IDs start with -", Required: true}}},
	{"teams", "Microsoft Teams", "In the channel, open Workflows and choose “Post to a channel when a webhook request is received”.",
		[]ChannelField{{Key: "url", Label: "Workflow URL", Placeholder: "https://…", Required: true, Secret: true}}},
	{"email", "Email", "Uses your mail provider's SMTP server. Gmail needs an app password instead of your account password.",
		[]ChannelField{{Key: "to", Label: "Send to", Placeholder: "me@example.com, team@example.com", Hint: "Separate addresses with commas", Required: true},
			{Key: "host", Label: "SMTP server", Placeholder: "smtp.gmail.com", Required: true},
			{Key: "port", Label: "Port", Placeholder: "587", Hint: "587 (STARTTLS) or 465 (TLS)", Required: true},
			{Key: "from", Label: "From address", Placeholder: "alerts@example.com", Required: true},
			{Key: "username", Label: "User name"},
			{Key: "password", Label: "Password", Secret: true}}},
	{"webhook", "Webhook", "Sends a JSON POST request, for connecting your own systems.",
		[]ChannelField{{Key: "url", Label: "URL", Placeholder: "https://example.com/alerts", Required: true, Secret: true},
			{Key: "bearer", Label: "Bearer token", Hint: "Optional; sent in the Authorization header", Secret: true}}},
}

func channelType(t string) (ChannelType, bool) {
	for _, c := range ChannelTypes {
		if c.Type == t {
			return c, true
		}
	}
	return ChannelType{}, false
}

// masked returns a copy that is safe to show.
func (c Channel) masked() Channel {
	t, _ := channelType(c.Type)
	cfg := map[string]string{}
	for _, f := range t.Fields {
		v := c.Config[f.Key]
		if f.Secret && v != "" {
			v = Masked
		}
		cfg[f.Key] = v
	}
	c.Config = cfg
	return c
}

// merge keeps the secrets of old that the caller sent back masked, and drops unknown keys.
func (c *Channel) merge(old *Channel) {
	t, _ := channelType(c.Type)
	cfg := map[string]string{}
	for _, f := range t.Fields {
		v := strings.TrimSpace(c.Config[f.Key])
		if v == Masked {
			v = ""
			if old != nil && old.Type == c.Type {
				v = old.Config[f.Key]
			}
		}
		cfg[f.Key] = v
	}
	c.Name, c.Config = strings.TrimSpace(c.Name), cfg
}

func (c *Channel) validate() error {
	f := map[string]string{}
	if c.Name == "" || len([]rune(c.Name)) > 80 {
		f["name"] = "Enter a name of up to 80 characters"
	}
	t, ok := channelType(c.Type)
	if !ok {
		f["type"] = "Choose where to send alerts"
		return apperr.Validation(f)
	}
	for _, fd := range t.Fields {
		if fd.Required && c.Config[fd.Key] == "" {
			f["config."+fd.Key] = "Required"
		}
	}
	if raw := c.Config["url"]; raw != "" {
		u, err := url.Parse(raw)
		switch {
		case err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http"):
			f["config.url"] = "Enter a full URL starting with https://"
		case u.Scheme == "http" && c.Type != "webhook":
			f["config.url"] = "The URL must start with https://"
		case c.Type == "discord" && u.Host != "discord.com" && u.Host != "discordapp.com":
			f["config.url"] = "This is not a Discord webhook URL"
		}
	}
	if c.Type == "email" {
		if _, err := mail.ParseAddressList(c.Config["to"]); err != nil && f["config.to"] == "" {
			f["config.to"] = "Enter email addresses separated by commas"
		}
		if _, err := mail.ParseAddress(c.Config["from"]); err != nil && f["config.from"] == "" {
			f["config.from"] = "Enter an email address"
		}
		if p, err := strconv.Atoi(c.Config["port"]); f["config.port"] == "" && (err != nil || p < 1 || p > 65535) {
			f["config.port"] = "Enter a port number"
		}
	}
	if c.Type == "telegram" && strings.ContainsAny(c.Config["token"], "/?# ") {
		f["config.token"] = "This is not a bot token"
	}
	return apperr.Validation(f)
}

// Message is one notification.
type Message struct {
	State    string    `json:"state"` // firing, resolved or test
	Name     string    `json:"name"`
	Severity string    `json:"severity"`
	Database string    `json:"database"`
	Summary  string    `json:"summary"`
	Since    time.Time `json:"since"`
	Time     time.Time `json:"time"`
}

func (m Message) title() string {
	switch m.State {
	case "resolved":
		return fmt.Sprintf("✅ Resolved: %s — %s", m.Name, m.Database)
	case "test":
		return "🔔 Test message from KubeDB Manager"
	}
	icon := map[string]string{Critical: "🔴", Warning: "🟠", Info: "🔵"}[m.Severity]
	return fmt.Sprintf("%s %s: %s — %s", icon, strings.ToUpper(m.Severity), m.Name, m.Database)
}

func (m Message) body() string {
	return m.Summary + "\nSince " + m.Since.UTC().Format("2006-01-02 15:04 UTC")
}

// Sender delivers messages.
type Sender struct {
	Client      *http.Client
	TelegramURL string
}

// NewSender returns the production sender.
func NewSender() *Sender {
	return &Sender{TelegramURL: "https://api.telegram.org", Client: &http.Client{
		Timeout: 10 * time.Second,
		// A webhook never needs a redirect, and following one could leak the payload elsewhere.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Send delivers one message. Errors never contain the channel's secrets.
func (s *Sender) Send(ctx context.Context, c Channel, m Message) error {
	text := m.title() + "\n" + m.body()
	switch c.Type {
	case "slack":
		// Slack treats &, < and > as markup.
		text = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
		return s.post(ctx, c.Config["url"], "", map[string]any{"text": text})
	case "discord":
		return s.post(ctx, c.Config["url"], "", map[string]any{"content": text, "allowed_mentions": map[string]any{"parse": []string{}}})
	case "telegram":
		return s.post(ctx, s.TelegramURL+"/bot"+c.Config["token"]+"/sendMessage", "", map[string]any{"chat_id": c.Config["chatId"], "text": text})
	case "teams":
		return s.post(ctx, c.Config["url"], "", map[string]any{"type": "message", "attachments": []any{map[string]any{
			"contentType": "application/vnd.microsoft.card.adaptive",
			"content": map[string]any{
				"$schema": "http://adaptivecards.io/schemas/adaptive-card.json", "type": "AdaptiveCard", "version": "1.4",
				"body": []any{
					map[string]any{"type": "TextBlock", "text": m.title(), "weight": "Bolder", "wrap": true},
					map[string]any{"type": "TextBlock", "text": m.body(), "wrap": true},
				},
			},
		}}})
	case "webhook":
		return s.post(ctx, c.Config["url"], c.Config["bearer"], m)
	case "email":
		return sendMail(ctx, c.Config, m)
	}
	return fmt.Errorf("unknown channel type %q", c.Type)
}

func (s *Sender) post(ctx context.Context, target, bearer string, body any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(b))
	if err != nil {
		return errors.New("the URL is not valid")
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		// url.Error repeats the full URL, which holds the secret; keep only the cause.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("could not connect: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("the service answered HTTP %d", resp.StatusCode)
	}
	return nil
}

func sendMail(ctx context.Context, cfg map[string]string, m Message) error {
	from, err := mail.ParseAddress(cfg["from"])
	if err != nil {
		return errors.New("the From address is not valid")
	}
	to, err := mail.ParseAddressList(cfg["to"])
	if err != nil {
		return errors.New("the recipient address is not valid")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(cfg["host"], cfg["port"]))
	if err != nil {
		return fmt.Errorf("could not connect: %w", err)
	}
	defer func() { _ = conn.Close() }()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	tlsCfg := &tls.Config{ServerName: cfg["host"], MinVersion: tls.VersionTLS12}
	if cfg["port"] == "465" {
		conn = tls.Client(conn, tlsCfg)
	}
	c, err := smtp.NewClient(conn, cfg["host"])
	if err != nil {
		return fmt.Errorf("the mail server did not respond: %w", err)
	}
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(tlsCfg); err != nil {
			return fmt.Errorf("TLS failed: %w", err)
		}
	}
	if cfg["username"] != "" {
		// PlainAuth refuses to send the password over an unencrypted connection.
		if err := c.Auth(smtp.PlainAuth("", cfg["username"], cfg["password"], cfg["host"])); err != nil {
			return fmt.Errorf("sign-in failed: %w", err)
		}
	}
	if err := c.Mail(from.Address); err != nil {
		return fmt.Errorf("the mail server refused the sender: %w", err)
	}
	list := make([]string, 0, len(to))
	for _, a := range to {
		if err := c.Rcpt(a.Address); err != nil {
			return fmt.Errorf("the mail server refused a recipient: %w", err)
		}
		list = append(list, a.String())
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nDate: %s\r\n", from.String(), strings.Join(list, ", "), m.Time.Format(time.RFC1123Z))
	// Q-encoding also removes any line break, so a rule name cannot add headers.
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", strings.Join(strings.Fields(m.title()), " ")))
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n")
	b.WriteString(strings.ReplaceAll(m.title()+"\n\n"+m.body(), "\n", "\r\n") + "\r\n")
	if _, err := io.WriteString(w, b.String()); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("the mail server refused the message: %w", err)
	}
	_ = c.Quit()
	return nil
}
