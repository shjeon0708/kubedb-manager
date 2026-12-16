package alerts

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/shjeon0708/kubedb-manager/backend/internal/apperr"
)

// Severities.
const (
	Info     = "info"
	Warning  = "warning"
	Critical = "critical"
)

var (
	severities = []string{Info, Warning, Critical}
	operators  = []string{">", ">=", "<", "<="}
)

// Rule is one condition: metric, operator and threshold that must hold for some minutes.
type Rule struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Enabled    bool    `json:"enabled"`
	Metric     string  `json:"metric"`
	Operator   string  `json:"operator"`
	Threshold  float64 `json:"threshold"`
	ForMinutes int     `json:"forMinutes"`
	Severity   string  `json:"severity"`
	// Databases limits the rule to these IDs ("namespace/name"); empty means every database.
	Databases []string `json:"databases"`
	// Notify sends messages; without it the alert only appears in the console.
	Notify bool `json:"notify"`
	// Channels limits messages to these channel IDs; empty means every enabled channel.
	Channels []string `json:"channels"`
	// RepeatMinutes sends a reminder while the alert keeps firing; 0 sends one message only.
	RepeatMinutes  int  `json:"repeatMinutes"`
	NotifyResolved bool `json:"notifyResolved"`
}

func (r *Rule) normalize() {
	r.Name = strings.TrimSpace(r.Name)
	if r.Databases == nil {
		r.Databases = []string{}
	}
	if r.Channels == nil {
		r.Channels = []string{}
	}
}

func (r *Rule) validate() error {
	f := map[string]string{}
	if r.Name == "" || len([]rune(r.Name)) > 80 {
		f["name"] = "Enter a name of up to 80 characters"
	}
	m, ok := metric(r.Metric)
	switch {
	case !ok:
		f["metric"] = "Choose a condition"
	case math.IsNaN(r.Threshold) || r.Threshold < m.Min:
		f["threshold"] = fmt.Sprintf("Must be %g or more", m.Min)
	case m.Max != nil && r.Threshold > *m.Max:
		f["threshold"] = fmt.Sprintf("Must be %g or less", *m.Max)
	}
	if !slices.Contains(operators, r.Operator) {
		f["operator"] = "Choose a comparison"
	}
	if !slices.Contains(severities, r.Severity) {
		f["severity"] = "Choose a severity"
	}
	if r.ForMinutes < 0 || r.ForMinutes > 1440 {
		f["forMinutes"] = "Must be between 0 and 1440 minutes"
	}
	if r.RepeatMinutes < 0 || r.RepeatMinutes > 10080 {
		f["repeatMinutes"] = "Must be between 0 and 10080 minutes"
	}
	return apperr.Validation(f)
}

func (r *Rule) matches(v float64) bool {
	switch r.Operator {
	case ">":
		return v > r.Threshold
	case ">=":
		return v >= r.Threshold
	case "<":
		return v < r.Threshold
	case "<=":
		return v <= r.Threshold
	}
	return false
}

func (r *Rule) covers(database string) bool {
	return len(r.Databases) == 0 || slices.Contains(r.Databases, database)
}

// Alert is a rule that currently holds for one database.
type Alert struct {
	RuleID       string    `json:"ruleId"`
	Name         string    `json:"name"`
	Severity     string    `json:"severity"`
	Database     string    `json:"database"`
	Summary      string    `json:"summary"`
	Value        float64   `json:"value"`
	State        string    `json:"state"` // pending or firing
	Since        time.Time `json:"since"`
	LastNotified time.Time `json:"lastNotified,omitzero"`
}

// Record is one entry of the history.
type Record struct {
	Time     time.Time `json:"time"`
	State    string    `json:"state"` // firing or resolved
	Name     string    `json:"name"`
	Severity string    `json:"severity"`
	Database string    `json:"database"`
	Summary  string    `json:"summary"`
}

// Document is everything the alert service persists.
type Document struct {
	Rules    []Rule    `json:"rules"`
	Channels []Channel `json:"channels"`
	Firing   []Alert   `json:"firing"`
	History  []Record  `json:"history"`
}

// Sample holds the current values of one database. A missing key means there is no data.
type Sample struct {
	Database string
	Values   map[string]float64
}

func summary(r Rule, value float64) string {
	m, _ := metric(r.Metric)
	if len(m.Options) > 0 {
		label := func(v float64) string {
			for _, o := range m.Options {
				if o.Value == v {
					return strings.TrimSuffix(o.Label, " or worse")
				}
			}
			return "OK"
		}
		return fmt.Sprintf("%s is %s", m.Label, label(value))
	}
	unit := m.Unit
	if unit != "" && unit != "%" {
		unit = " " + unit
	}
	if !r.matches(value) {
		return fmt.Sprintf("%s: %s%s, back to normal", m.Label, number(value), unit)
	}
	return fmt.Sprintf("%s: %s%s (limit: %s %s%s)", m.Label, number(value), unit, r.Operator, number(r.Threshold), unit)
}

func number(v float64) string {
	if v == math.Trunc(v) {
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.1f", v)
}
