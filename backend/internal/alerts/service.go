package alerts

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/shjeon0708/kubedb-manager/backend/internal/apperr"
)

// Interval is how often the rules are checked.
const Interval = 30 * time.Second

const maxHistory = 200

// Source returns the current values of every database. The second result explains missing metrics.
type Source func(ctx context.Context) (samples []Sample, warning string, err error)

// Delivery is the outcome of the last message sent to a channel.
type Delivery struct {
	Time  time.Time `json:"time"`
	Error string    `json:"error,omitempty"`
}

// Service owns the rules, the channels and the state of the alerts.
type Service struct {
	store  Store
	source Source
	send   func(context.Context, Channel, Message) error
	log    *slog.Logger
	now    func() time.Time

	mu         sync.Mutex
	doc        *Document // nil until loaded
	pending    map[string]Alert
	deliveries map[string]Delivery
	checked    time.Time
	problem    string
	wg         sync.WaitGroup
}

// NewService builds the service. Call Run to start checking.
func NewService(store Store, source Source, log *slog.Logger) *Service {
	return &Service{store: store, source: source, send: NewSender().Send, log: log, now: time.Now,
		pending: map[string]Alert{}, deliveries: map[string]Delivery{}}
}

// Run checks the rules until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(Interval)
	defer t.Stop()
	for {
		s.Check(ctx)
		select {
		case <-ctx.Done():
			s.wg.Wait()
			return
		case <-t.C:
		}
	}
}

// load reads the document once. The caller holds mu.
func (s *Service) load(ctx context.Context) error {
	if s.doc != nil {
		return nil
	}
	d, err := s.store.Load(ctx)
	if err != nil {
		return apperr.Wrap(apperr.Upstream, err, "Cannot read the alert settings")
	}
	if d == nil {
		d = &Document{Rules: defaultRules()}
	}
	if d.Rules == nil {
		d.Rules = []Rule{}
	}
	s.doc = d
	return nil
}

// change applies fn to a copy and keeps it only when it was saved. The caller holds mu.
func (s *Service) change(ctx context.Context, fn func(*Document) error) error {
	if err := s.load(ctx); err != nil {
		return err
	}
	raw, err := json.Marshal(s.doc)
	if err != nil {
		return err
	}
	var next Document
	if err := json.Unmarshal(raw, &next); err != nil {
		return err
	}
	if err := fn(&next); err != nil {
		return err
	}
	if err := s.store.Save(ctx, &next); err != nil {
		return apperr.Wrap(apperr.Upstream, err, "Cannot save the alert settings")
	}
	s.doc = &next
	return nil
}

func key(rule, database string) string { return rule + "|" + database }

// outgoing is a message that is ready to be sent.
type outgoing struct {
	rule Rule
	msg  Message
}

// Check compares every rule with the current values once.
func (s *Service) Check(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	samples, warning, err := s.source(ctx)
	now := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.checked, s.problem = now, warning
	if err == nil {
		err = s.load(ctx)
	}
	if err != nil {
		// Without values nothing is known: keep every alert as it is.
		s.problem = "The last check failed: " + apperr.As(err).Message
		s.log.Error("alert check failed", "err", err)
		return
	}

	firing := map[string]Alert{}
	for _, a := range s.doc.Firing {
		firing[key(a.RuleID, a.Database)] = a
	}
	next, pending := []Alert{}, map[string]Alert{}
	var records []Record
	var out []outgoing
	changed := false

	for _, r := range s.doc.Rules {
		if !r.Enabled {
			continue
		}
		for _, sm := range samples {
			if !r.covers(sm.Database) {
				continue
			}
			k := key(r.ID, sm.Database)
			old, wasFiring := firing[k]
			v, known := sm.Values[r.Metric]
			if !known {
				// No data is not recovery: an alert stays open until a value proves otherwise.
				if wasFiring {
					next = append(next, old)
				}
				continue
			}
			a := Alert{RuleID: r.ID, Name: r.Name, Severity: r.Severity, Database: sm.Database, Value: v, Summary: summary(r, v), State: "firing"}
			msg := Message{Name: r.Name, Severity: r.Severity, Database: sm.Database, Summary: a.Summary, Time: now}
			switch holds := r.matches(v); {
			case holds && wasFiring:
				a.Since, a.LastNotified = old.Since, old.LastNotified
				if r.RepeatMinutes > 0 && now.Sub(old.LastNotified) >= time.Duration(r.RepeatMinutes)*time.Minute {
					a.LastNotified, changed = now, true
					msg.State, msg.Since = "firing", a.Since
					out = append(out, outgoing{r, msg})
				}
				next = append(next, a)
			case holds:
				a.Since = now
				if p, ok := s.pending[k]; ok {
					a.Since = p.Since
				}
				if now.Sub(a.Since) < time.Duration(r.ForMinutes)*time.Minute {
					a.State = "pending"
					pending[k] = a
					continue
				}
				a.LastNotified, changed = now, true
				next = append(next, a)
				records = append(records, Record{now, "firing", r.Name, r.Severity, sm.Database, a.Summary})
				msg.State, msg.Since = "firing", a.Since
				out = append(out, outgoing{r, msg})
			case wasFiring:
				changed = true
				records = append(records, Record{now, "resolved", r.Name, r.Severity, sm.Database, a.Summary})
				if r.NotifyResolved {
					msg.State, msg.Since = "resolved", old.Since
					out = append(out, outgoing{r, msg})
				}
			}
		}
	}
	s.pending = pending
	// Alerts of deleted databases and of removed or disabled rules end without a message.
	if !changed && len(next) == len(s.doc.Firing) {
		s.doc.Firing = next
		return
	}
	err = s.change(ctx, func(d *Document) error {
		d.Firing = next
		d.History = append(records, d.History...)
		d.History = d.History[:min(len(d.History), maxHistory)]
		return nil
	})
	if err != nil {
		s.log.Error("save alert state", "err", err)
		s.problem = "The alert state could not be saved"
		// Still remember it here, so the same message is not sent again every 30 seconds.
		s.doc.Firing = next
	}
	for _, o := range out {
		s.notify(o)
	}
}

// notify sends a message in the background. The caller holds mu.
func (s *Service) notify(o outgoing) {
	if !o.rule.Notify {
		return
	}
	for _, c := range s.doc.Channels {
		if !c.Enabled || (len(o.rule.Channels) > 0 && !slices.Contains(o.rule.Channels, c.ID)) {
			continue
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			var err error
			for attempt := range 3 {
				ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
				err = s.send(ctx, c, o.msg)
				cancel()
				if err == nil {
					break
				}
				time.Sleep(time.Duration(attempt) * 2 * time.Second)
			}
			s.delivered(c, err)
		}()
	}
}

func (s *Service) delivered(c Channel, err error) {
	d := Delivery{Time: s.now()}
	if err != nil {
		d.Error = err.Error()
		s.log.Warn("alert message not delivered", "channel", c.Name, "type", c.Type, "err", err)
	}
	s.mu.Lock()
	s.deliveries[c.ID] = d
	s.mu.Unlock()
}

// ChannelView is a channel with its secrets hidden and the result of its last message.
type ChannelView struct {
	Channel
	LastDelivery *Delivery `json:"lastDelivery,omitempty"`
}

// View is the response of GET /api/v1/alerts.
type View struct {
	Active       []Alert       `json:"active"`
	Rules        []Rule        `json:"rules"`
	Channels     []ChannelView `json:"channels"`
	History      []Record      `json:"history"`
	Metrics      []Metric      `json:"metrics"`
	ChannelTypes []ChannelType `json:"channelTypes"`
	LastCheck    time.Time     `json:"lastCheck,omitzero"`
	Problem      string        `json:"problem,omitempty"`
}

// View returns everything the Alerts page shows.
func (s *Service) View(ctx context.Context) (*View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(ctx); err != nil {
		return nil, err
	}
	v := &View{Active: []Alert{}, Rules: slices.Clone(s.doc.Rules), Channels: []ChannelView{}, History: append([]Record{}, s.doc.History...),
		Metrics: Metrics, ChannelTypes: ChannelTypes, LastCheck: s.checked, Problem: s.problem}
	v.Active = append(v.Active, s.doc.Firing...)
	for _, a := range s.pending {
		v.Active = append(v.Active, a)
	}
	rank := map[string]int{Critical: 0, Warning: 1, Info: 2}
	sort.Slice(v.Active, func(i, j int) bool {
		a, b := v.Active[i], v.Active[j]
		if a.State != b.State {
			return a.State == "firing"
		}
		if a.Severity != b.Severity {
			return rank[a.Severity] < rank[b.Severity]
		}
		if !a.Since.Equal(b.Since) {
			return a.Since.After(b.Since)
		}
		return key(a.RuleID, a.Database) < key(b.RuleID, b.Database)
	})
	for _, c := range s.doc.Channels {
		cv := ChannelView{Channel: c.masked()}
		if d, ok := s.deliveries[c.ID]; ok {
			cv.LastDelivery = &d
		}
		v.Channels = append(v.Channels, cv)
	}
	return v, nil
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // never fails since Go 1.24
	return hex.EncodeToString(b)
}

// SaveRule creates a rule, or replaces the one with the given ID.
func (s *Service) SaveRule(ctx context.Context, id string, r Rule) (*Rule, error) {
	r.normalize()
	if err := r.validate(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.change(ctx, func(d *Document) error {
		for _, c := range r.Channels {
			if !slices.ContainsFunc(d.Channels, func(x Channel) bool { return x.ID == c }) {
				return apperr.Validation(map[string]string{"channels": "A selected channel no longer exists"})
			}
		}
		if id == "" {
			if len(d.Rules) >= 200 {
				return apperr.New(apperr.BadRequest, "There can be at most 200 rules")
			}
			r.ID = newID()
			d.Rules = append(d.Rules, r)
			return nil
		}
		i := slices.IndexFunc(d.Rules, func(x Rule) bool { return x.ID == id })
		if i < 0 {
			return apperr.New(apperr.NotFound, "Rule not found")
		}
		r.ID = id
		d.Rules[i] = r
		return nil
	})
	return &r, err
}

// DeleteRule removes a rule and its open alerts.
func (s *Service) DeleteRule(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.change(ctx, func(d *Document) error {
		n := len(d.Rules)
		d.Rules = slices.DeleteFunc(d.Rules, func(x Rule) bool { return x.ID == id })
		if len(d.Rules) == n {
			return apperr.New(apperr.NotFound, "Rule not found")
		}
		d.Firing = slices.DeleteFunc(d.Firing, func(x Alert) bool { return x.RuleID == id })
		return nil
	})
}

// SaveChannel creates a channel, or replaces the one with the given ID.
func (s *Service) SaveChannel(ctx context.Context, id string, c Channel) (*Channel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.change(ctx, func(d *Document) error {
		i := slices.IndexFunc(d.Channels, func(x Channel) bool { return x.ID == id })
		if id != "" && i < 0 {
			return apperr.New(apperr.NotFound, "Channel not found")
		}
		var old *Channel
		if id != "" {
			old = &d.Channels[i]
		}
		c.merge(old)
		if err := c.validate(); err != nil {
			return err
		}
		if old != nil {
			c.ID = id
			d.Channels[i] = c
			return nil
		}
		if len(d.Channels) >= 50 {
			return apperr.New(apperr.BadRequest, "There can be at most 50 channels")
		}
		c.ID = newID()
		d.Channels = append(d.Channels, c)
		return nil
	})
	if err != nil {
		return nil, err
	}
	m := c.masked()
	return &m, nil
}

// DeleteChannel removes a channel that no rule names explicitly. Emptying such a rule's list
// instead would silently turn it into "every channel".
func (s *Service) DeleteChannel(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.change(ctx, func(d *Document) error {
		for _, r := range d.Rules {
			if slices.Contains(r.Channels, id) {
				return apperr.New(apperr.Conflict, "The rule %q sends to this channel. Change the rule first.", r.Name)
			}
		}
		n := len(d.Channels)
		d.Channels = slices.DeleteFunc(d.Channels, func(x Channel) bool { return x.ID == id })
		if len(d.Channels) == n {
			return apperr.New(apperr.NotFound, "Channel not found")
		}
		return nil
	})
}

// TestChannel sends a test message and reports the result.
func (s *Service) TestChannel(ctx context.Context, id string) error {
	s.mu.Lock()
	if err := s.load(ctx); err != nil {
		s.mu.Unlock()
		return err
	}
	i := slices.IndexFunc(s.doc.Channels, func(x Channel) bool { return x.ID == id })
	if i < 0 {
		s.mu.Unlock()
		return apperr.New(apperr.NotFound, "Channel not found")
	}
	c := s.doc.Channels[i]
	s.mu.Unlock()

	now := s.now()
	err := s.send(ctx, c, Message{State: "test", Name: "Test", Severity: Info, Summary: "If you can read this, alerts will arrive here.", Since: now, Time: now})
	s.delivered(c, err)
	if err != nil {
		return apperr.Wrap(apperr.Upstream, err, "The message was not delivered: %s", err.Error())
	}
	return nil
}
