package alerts

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/shjeon0708/kubedb-manager/backend/internal/apperr"
)

type harness struct {
	*Service
	clock   time.Time
	values  map[string]float64
	fail    error
	sent    chan Message
	sendErr error
}

func newHarness(t *testing.T, store Store) *harness {
	t.Helper()
	h := &harness{clock: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), sent: make(chan Message, 50)}
	h.Service = NewService(store, func(context.Context) ([]Sample, string, error) {
		return []Sample{{Database: "db/orders", Values: h.values}}, "", h.fail
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.now = func() time.Time { return h.clock }
	h.send = func(_ context.Context, _ Channel, m Message) error { h.sent <- m; return h.sendErr }
	return h
}

// tick advances the clock, checks once and returns the states of the messages sent.
func (h *harness) tick(d time.Duration, v map[string]float64) string {
	h.clock, h.values = h.clock.Add(d), v
	h.Check(context.Background())
	h.wg.Wait()
	var states []string
	for len(h.sent) > 0 {
		states = append(states, (<-h.sent).State)
	}
	return strings.Join(states, ",")
}

func diskRule() Rule {
	return Rule{Name: "Disk", Enabled: true, Metric: StoragePercent, Operator: ">", Threshold: 80, ForMinutes: 5,
		Severity: Critical, Notify: true, RepeatMinutes: 60, NotifyResolved: true}
}

func TestAlertLifecycle(t *testing.T) {
	ctx := context.Background()
	store := &MemoryStore{}
	if err := store.Save(ctx, &Document{}); err != nil { // no default rules
		t.Fatal(err)
	}
	h := newHarness(t, store)
	if _, err := h.SaveChannel(ctx, "", Channel{Name: "ops", Type: "webhook", Enabled: true, Config: map[string]string{"url": "http://example.test"}}); err != nil {
		t.Fatal(err)
	}
	r, err := h.SaveRule(ctx, "", diskRule())
	if err != nil {
		t.Fatal(err)
	}
	high, low := map[string]float64{StoragePercent: 91}, map[string]float64{StoragePercent: 40}
	step := func(h *harness, d time.Duration, v map[string]float64, want string) {
		t.Helper()
		if got := h.tick(d, v); got != want {
			t.Fatalf("at %s: sent %q, want %q", h.clock.Format("15:04"), got, want)
		}
	}
	step(h, time.Minute, high, "")         // pending
	step(h, time.Minute, low, "")          // a short spike never fires
	step(h, time.Minute, high, "")         // pending again
	step(h, 4*time.Minute, high, "")       // not five minutes yet
	step(h, time.Minute, high, "firing")   // now it is
	step(h, 59*time.Minute, high, "")      // quiet until the reminder
	step(h, time.Minute, high, "firing")   // reminder
	step(h, time.Minute, nil, "")          // no data is not recovery
	h.fail = errors.New("API server down") // nor is a failed check
	step(h, time.Minute, low, "")
	h.fail = nil

	// A restart keeps the open alert instead of announcing it again.
	h2 := newHarness(t, store)
	h2.clock = h.clock
	step(h2, time.Minute, high, "")
	step(h2, time.Minute, low, "resolved")
	v, _ := h2.View(ctx)
	if len(v.Active) != 0 || len(v.History) != 2 || v.History[0].State != "resolved" {
		t.Fatalf("unexpected view: %+v", v)
	}

	// Disabling a rule closes its alert silently.
	step(h2, time.Minute, high, "")
	step(h2, 5*time.Minute, high, "firing")
	off := diskRule()
	off.Enabled = false
	if _, err := h2.SaveRule(ctx, r.ID, off); err != nil {
		t.Fatal(err)
	}
	step(h2, time.Minute, high, "")
	if v, _ := h2.View(ctx); len(v.Active) != 0 {
		t.Fatalf("disabled rule still active: %+v", v.Active)
	}
}

func TestRuleSelectsDatabasesAndChannels(t *testing.T) {
	ctx := context.Background()
	store := &MemoryStore{}
	_ = store.Save(ctx, &Document{})
	h := newHarness(t, store)
	hook := func(name string, on bool) string {
		c, err := h.SaveChannel(ctx, "", Channel{Name: name, Type: "webhook", Enabled: on, Config: map[string]string{"url": "https://example.test"}})
		if err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	a := hook("a", true)
	hook("b", true)
	hook("off", false)

	r := diskRule()
	r.ForMinutes = 0
	saved, _ := h.SaveRule(ctx, "", r)
	high, low := map[string]float64{StoragePercent: 91}, map[string]float64{StoragePercent: 1}
	if got := h.tick(time.Minute, high); got != "firing,firing" {
		t.Fatalf("empty channel list must reach both enabled channels, got %q", got)
	}
	h.tick(time.Minute, low)
	r.Channels = []string{a}
	_, _ = h.SaveRule(ctx, saved.ID, r)
	if got := h.tick(time.Minute, high); got != "firing" {
		t.Fatalf("want one channel, got %q", got)
	}
	if err := h.DeleteChannel(ctx, a); apperr.As(err).Kind != apperr.Conflict {
		t.Fatalf("a channel in use must not be deleted, got %v", err)
	}
	h.tick(time.Minute, low)
	r.Databases = []string{"db/other"}
	_, _ = h.SaveRule(ctx, saved.ID, r)
	if got := h.tick(time.Minute, high); got != "" {
		t.Fatalf("rule for another database fired: %q", got)
	}
}

func TestValidation(t *testing.T) {
	for _, m := range Metrics {
		r := Rule{Name: m.Label, Metric: m.Key, Operator: m.Operator, Threshold: m.Threshold, ForMinutes: m.ForMinutes, Severity: Warning}
		if err := r.validate(); err != nil {
			t.Errorf("suggested values of %s are invalid: %v", m.Key, apperr.As(err).Fields)
		}
	}
	r := Rule{Name: " ", Metric: StoragePercent, Operator: "=", Threshold: 120, ForMinutes: -1, Severity: "x", RepeatMinutes: -1}
	r.normalize()
	f := apperr.As(r.validate()).Fields
	for _, k := range []string{"name", "operator", "threshold", "forMinutes", "severity", "repeatMinutes"} {
		if f[k] == "" {
			t.Errorf("no error on %s", k)
		}
	}
	for _, c := range []Channel{
		{Name: "x", Type: "slack", Config: map[string]string{"url": "http://hooks.slack.com/x"}},
		{Name: "x", Type: "discord", Config: map[string]string{"url": "https://evil.test/api/webhooks/1"}},
		{Name: "x", Type: "telegram", Config: map[string]string{"token": "1/../x", "chatId": "1"}},
		{Name: "x", Type: "email", Config: map[string]string{"to": "nope", "host": "h", "port": "587", "from": "a@b.c"}},
		{Name: "x", Type: "webhook", Config: map[string]string{}},
		{Name: "x", Type: "fax"},
	} {
		if c.validate() == nil {
			t.Errorf("accepted %+v", c)
		}
	}
}

func TestChannelSecretsAreHiddenAndKept(t *testing.T) {
	ctx := context.Background()
	sec := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "alerts", Namespace: "kdm"}}
	store := &SecretStore{Client: fake.NewSimpleClientset(sec), Namespace: "kdm", Name: "alerts"}
	h := newHarness(t, store)
	c, err := h.SaveChannel(ctx, "", Channel{Name: "tg", Type: "telegram", Enabled: true, Config: map[string]string{"token": "123:abc", "chatId": "7"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SaveChannel(ctx, c.ID, Channel{Name: "tg2", Type: "telegram", Config: map[string]string{"token": Masked, "chatId": "8"}}); err != nil {
		t.Fatal(err)
	}
	v, _ := h.View(ctx)
	if b, _ := json.Marshal(v); strings.Contains(string(b), "123:abc") {
		t.Fatal("the token leaked into the API response")
	}
	d, err := store.Load(ctx)
	if err != nil || d.Channels[0].Config["token"] != "123:abc" || d.Channels[0].Config["chatId"] != "8" || d.Channels[0].Name != "tg2" {
		t.Fatalf("stored channel: %v %+v", err, d)
	}
	if len(d.Rules) == 0 {
		t.Fatal("default rules were not stored")
	}
}

func TestSendFormats(t *testing.T) {
	var path, auth string
	var body map[string]any
	code := 200
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth, body = r.URL.Path, r.Header.Get("Authorization"), nil
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(code)
	}))
	defer ts.Close()
	s := NewSender()
	s.TelegramURL = ts.URL
	m := Message{State: "firing", Name: "Disk <full>", Severity: Critical, Database: "db/orders", Summary: "Disk usage is 91% (condition: > 80%)"}
	send := func(typ string, cfg map[string]string) error {
		return s.Send(context.Background(), Channel{Type: typ, Config: cfg}, m)
	}
	if err := send("slack", map[string]string{"url": ts.URL}); err != nil || !strings.Contains(body["text"].(string), "Disk &lt;full&gt; — db/orders") {
		t.Fatalf("slack: %v %v", err, body)
	}
	if err := send("discord", map[string]string{"url": ts.URL}); err != nil || !strings.Contains(body["content"].(string), "Disk <full>") {
		t.Fatalf("discord: %v %v", err, body)
	}
	if err := send("telegram", map[string]string{"token": "1:a", "chatId": "7"}); err != nil || path != "/bot1:a/sendMessage" || body["chat_id"] != "7" {
		t.Fatalf("telegram: %v %s %v", err, path, body)
	}
	if err := send("teams", map[string]string{"url": ts.URL}); err != nil || body["type"] != "message" {
		t.Fatalf("teams: %v %v", err, body)
	}
	if err := send("webhook", map[string]string{"url": ts.URL, "bearer": "tok"}); err != nil || auth != "Bearer tok" || body["state"] != "firing" {
		t.Fatalf("webhook: %v %s %v", err, auth, body)
	}
	code = 404
	if err := send("slack", map[string]string{"url": ts.URL + "/secret"}); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("bad status: %v", err)
	}
	ts.Close()
	if err := send("telegram", map[string]string{"token": "1:topsecret", "chatId": "7"}); err == nil || strings.Contains(err.Error(), "topsecret") {
		t.Fatalf("connection error must hide the token: %v", err)
	}
}

func TestSendMail(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		rd := bufio.NewReader(conn)
		say := func(s string) { _, _ = io.WriteString(conn, s+"\r\n") }
		var all strings.Builder
		say("220 test")
		data := false
		for {
			line, err := rd.ReadString('\n')
			if err != nil {
				break
			}
			all.WriteString(line)
			switch {
			case data && line == ".\r\n":
				data = false
				say("250 ok")
			case data:
			case strings.HasPrefix(line, "DATA"):
				data = true
				say("354 go")
			case strings.HasPrefix(line, "QUIT"):
				say("221 bye")
				got <- all.String()
				return
			default:
				say("250 ok")
			}
		}
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	cfg := map[string]string{"host": host, "port": port, "from": "kdm@example.test", "to": "a@example.test, b@example.test"}
	m := Message{State: "firing", Name: "x\r\nBcc: evil@example.test", Severity: Critical, Database: "db/orders", Summary: "s", Time: time.Now()}
	if err := NewSender().Send(context.Background(), Channel{Type: "email", Config: cfg}, m); err != nil {
		t.Fatal(err)
	}
	mail := <-got
	header, _, _ := strings.Cut(mail, "\r\n\r\n")
	if strings.Contains(header, "\r\nBcc:") || !strings.Contains(mail, "RCPT TO:<b@example.test>") || !strings.Contains(header, "Subject: =?utf-8?q?") {
		t.Fatalf("unexpected mail:\n%s", mail)
	}
}
