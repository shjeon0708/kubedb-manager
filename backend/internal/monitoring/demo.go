package monitoring

import (
	"context"
	"hash/fnv"
	"math"
	"time"
)

// Demo generates deterministic, realistic-looking series for demo mode.
// A database named "production" shows a replication-lag incident.
type Demo struct{ Now func() time.Time }

func (Demo) Name() string { return "demo" }

// Range builds one series per metric over the window.
func (d Demo) Range(_ context.Context, t Target, r Range) (*Series, error) {
	out := &Series{Start: r.Start, End: r.End, Step: int64(r.Step.Seconds()), Series: map[string][]Point{}, Current: map[string]float64{}, Source: d.Name()}
	for _, key := range AllMetrics {
		pts := []Point{}
		for ts := r.Start.Truncate(r.Step); !ts.After(r.End); ts = ts.Add(r.Step) {
			pts = append(pts, Point{T: ts.Unix(), V: demoValue(t, key, ts)})
		}
		out.Series[key] = pts
		out.Current[key] = pts[len(pts)-1].V
	}
	return out, nil
}

// Current returns the value at the present instant.
func (d Demo) Current(_ context.Context, t Target) (map[string]float64, error) {
	now := d.Now()
	out := map[string]float64{}
	for _, key := range AllMetrics {
		out[key] = demoValue(t, key, now)
	}
	return out, nil
}

func demoValue(t Target, key string, ts time.Time) float64 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(t.Namespace + "/" + t.Name + "/" + key))
	seed := float64(h.Sum32()%1000) / 1000
	n := float64(max(t.Instances, 1))
	x := float64(ts.Unix())
	// A daily cycle plus a faster wobble and deterministic noise.
	day := 0.5 + 0.5*math.Sin(2*math.Pi*(x/86400+seed))
	wob := 0.5 + 0.5*math.Sin(x/900+seed*10)
	noise := math.Mod(math.Abs(math.Sin(x*12.9898+seed*78.233))*43758.5453, 1)
	load := 0.6*day + 0.33*wob + 0.07*noise
	// Each database runs at its own typical utilization, kept below its limits.
	util := 0.2 + 0.45*seed
	scale := 1.0
	switch t.Name {
	case "production":
		scale = 3
	case "development":
		scale = 0.25
	}

	switch key {
	case CPU:
		if t.CPULimit > 0 {
			return round(t.CPULimit * util * (0.5 + 0.6*load))
		}
		return round(0.15*n + 1.4*scale*load)
	case Memory:
		if t.MemoryLimit > 0 {
			// Memory is mostly shared_buffers and page cache: high and steady.
			return round(t.MemoryLimit * (0.45 + 0.25*seed + 0.1*load))
		}
		return round((600 + 900*load*scale) * 1024 * 1024 * n)
	case Storage:
		grow := math.Mod(x/86400, 30) / 30
		if t.StorageSize > 0 {
			return round(t.StorageSize * (0.1 + 0.5*seed + 0.05*grow))
		}
		return round((4 + 6*scale + seed*3 + grow) * 1024 * 1024 * 1024)
	case Connections:
		return math.Round(5 + 60*scale*load)
	case TPS:
		return round(20 + 450*scale*load)
	case CacheHitRatio:
		return round(0.985 - 0.03*noise*load)
	case ReplicationLag:
		if t.Instances < 2 {
			return 0
		}
		lag := 0.05 + 0.4*noise*load
		// The production demo database is lagging badly over the last 20 minutes.
		if t.Name == "production" {
			ago := time.Since(ts)
			if ago < 20*time.Minute {
				lag = 12.5 - 4*ago.Minutes()/20 + 1.5*noise
			}
		}
		return round(lag)
	case WALRate:
		return round((200 + 2400*scale*load) * 1024)
	}
	return 0
}

func round(v float64) float64 { return math.Round(v*1000) / 1000 }

// ReplicationLag returns the current demo lag of each target.
func (d Demo) ReplicationLag(_ context.Context, targets []Target) (map[string]float64, error) {
	out := map[string]float64{}
	now := d.Now()
	for _, t := range targets {
		out[t.Namespace+"/"+t.Name] = demoValue(t, ReplicationLag, now)
	}
	return out, nil
}

// Health adds quiet values for the conditions the demo does not simulate.
func (d Demo) Health(ctx context.Context, t Target) (map[string]float64, error) {
	out, err := d.Current(ctx, t)
	if err != nil {
		return nil, err
	}
	out[ConnectionRatio] = out[Connections] / 100 / float64(max(t.Instances, 1))
	out[LongTransaction], out[LockWaits], out[WALPending] = 2, 0, 0
	out[Uptime], out[XIDAge] = 9*86400, 42e6
	if t.MySQL {
		delete(out, LongTransaction)
		delete(out, WALPending)
		delete(out, XIDAge)
	}
	return out, nil
}
