// Package metrics counts requests and times them, and writes the numbers in the Prometheus text format, so a dashboard or a load test can see
// request rate, errors and latency per route. Labels are the HTTP method, the ROUTE PATTERN (never the real address, which carries ids and
// one-time tokens) and the status class, so the number of series stays small and nothing personal can leak into it.
package metrics

import (
	"fmt"
	"io"
	"runtime"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// buckets are the upper bounds of the latency histogram, in seconds.
var buckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

type key struct{ method, route, class string }

type series struct {
	count   uint64
	sum     float64
	buckets []uint64 // cumulative counts are made when writing; these are per bucket
}

// Registry holds the counters. The zero value is not usable: use New.
type Registry struct {
	mu       sync.Mutex
	series   map[key]*series
	inflight atomic.Int64
	started  time.Time
	gauges   []gauge
	counters []*counter
}

// counter is a count by ONE label whose values are fixed in advance, so no id or text can ever become a series.
type counter struct {
	name, help, label string
	values            []string
	n                 []atomic.Uint64
}

type gauge struct {
	name, help string
	value      func() float64
}

// RegisterGauge adds a gauge whose value is read each time the metrics are written (for example the number of open event streams).
// name must be a plain metric name (letters, digits and underscores); it carries no labels, so it can never hold an address or an id.
func (r *Registry) RegisterGauge(name, help string, value func() float64) {
	r.mu.Lock()
	r.gauges = append(r.gauges, gauge{name: name, help: help, value: value})
	r.mu.Unlock()
}

// RegisterCounter adds a counter split by one label with a fixed list of values and returns the function that counts one event. A value
// that is not in the list is ignored, so the label can never carry an address, an id or text.
func (r *Registry) RegisterCounter(name, help, label string, values ...string) func(value string) {
	c := &counter{name: name, help: help, label: label, values: values, n: make([]atomic.Uint64, len(values))}
	r.mu.Lock()
	r.counters = append(r.counters, c)
	r.mu.Unlock()
	return func(value string) {
		for i, v := range c.values {
			if v == value {
				c.n[i].Add(1)
				return
			}
		}
	}
}

// Default is the registry the server uses.
var Default = New()

// New creates an empty registry.
func New() *Registry { return &Registry{series: map[key]*series{}, started: time.Now()} }

// class turns a status code into "2xx", "3xx", "4xx", "5xx".
func class(status int) string {
	if status < 100 || status > 599 {
		return "other"
	}
	return strconv.Itoa(status/100) + "xx"
}

// InFlight counts a request that has started; the returned function ends it.
func (r *Registry) InFlight() func() {
	r.inflight.Add(1)
	return func() { r.inflight.Add(-1) }
}

// Observe records one finished request.
func (r *Registry) Observe(method, route string, status int, d time.Duration) {
	k := key{method, route, class(status)}
	secs := d.Seconds()
	r.mu.Lock()
	s := r.series[k]
	if s == nil {
		s = &series{buckets: make([]uint64, len(buckets))}
		r.series[k] = s
	}
	s.count++
	s.sum += secs
	for i, b := range buckets {
		if secs <= b {
			s.buckets[i]++
			break
		}
	}
	r.mu.Unlock()
}

// escape makes a label value safe inside quotes.
func escape(v string) string {
	out := make([]byte, 0, len(v))
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '\\':
			out = append(out, '\\', '\\')
		case '"':
			out = append(out, '\\', '"')
		case '\n':
			out = append(out, '\\', 'n')
		default:
			out = append(out, v[i])
		}
	}
	return string(out)
}

// Write writes every metric in the Prometheus text format.
func (r *Registry) Write(w io.Writer) {
	r.mu.Lock()
	keys := make([]key, 0, len(r.series))
	snap := make(map[key]series, len(r.series))
	for k, s := range r.series {
		keys = append(keys, k)
		snap[k] = series{count: s.count, sum: s.sum, buckets: append([]uint64(nil), s.buckets...)}
	}
	r.mu.Unlock()
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.route != b.route {
			return a.route < b.route
		}
		if a.method != b.method {
			return a.method < b.method
		}
		return a.class < b.class
	})

	fmt.Fprintln(w, "# HELP agriconnect_http_request_duration_seconds Time to answer a request, by method, route pattern and status class.")
	fmt.Fprintln(w, "# TYPE agriconnect_http_request_duration_seconds histogram")
	for _, k := range keys {
		s := snap[k]
		labels := fmt.Sprintf(`method="%s",route="%s",class="%s"`, escape(k.method), escape(k.route), k.class)
		var cum uint64
		for i, b := range buckets {
			cum += s.buckets[i]
			fmt.Fprintf(w, "agriconnect_http_request_duration_seconds_bucket{%s,le=\"%s\"} %d\n", labels, strconv.FormatFloat(b, 'f', -1, 64), cum)
		}
		fmt.Fprintf(w, "agriconnect_http_request_duration_seconds_bucket{%s,le=\"+Inf\"} %d\n", labels, s.count)
		fmt.Fprintf(w, "agriconnect_http_request_duration_seconds_sum{%s} %s\n", labels, strconv.FormatFloat(s.sum, 'f', -1, 64))
		fmt.Fprintf(w, "agriconnect_http_request_duration_seconds_count{%s} %d\n", labels, s.count)
	}

	fmt.Fprintln(w, "# HELP agriconnect_http_requests_in_flight Requests being served now.")
	fmt.Fprintln(w, "# TYPE agriconnect_http_requests_in_flight gauge")
	fmt.Fprintf(w, "agriconnect_http_requests_in_flight %d\n", r.inflight.Load())

	r.mu.Lock()
	gauges := append([]gauge(nil), r.gauges...)
	r.mu.Unlock()
	for _, g := range gauges {
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s gauge\n%s %s\n", g.name, g.help, g.name, g.name, strconv.FormatFloat(g.value(), 'f', -1, 64))
	}

	r.mu.Lock()
	counters := append([]*counter(nil), r.counters...)
	r.mu.Unlock()
	for _, c := range counters {
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s counter\n", c.name, c.help, c.name)
		for i, v := range c.values {
			fmt.Fprintf(w, "%s{%s=\"%s\"} %d\n", c.name, c.label, escape(v), c.n[i].Load())
		}
	}

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	fmt.Fprintln(w, "# HELP agriconnect_go_goroutines Goroutines now.")
	fmt.Fprintln(w, "# TYPE agriconnect_go_goroutines gauge")
	fmt.Fprintf(w, "agriconnect_go_goroutines %d\n", runtime.NumGoroutine())
	fmt.Fprintln(w, "# HELP agriconnect_go_heap_alloc_bytes Heap memory in use.")
	fmt.Fprintln(w, "# TYPE agriconnect_go_heap_alloc_bytes gauge")
	fmt.Fprintf(w, "agriconnect_go_heap_alloc_bytes %d\n", ms.HeapAlloc)
	fmt.Fprintln(w, "# HELP agriconnect_go_gc_pause_seconds_total Time spent paused by garbage collection.")
	fmt.Fprintln(w, "# TYPE agriconnect_go_gc_pause_seconds_total counter")
	fmt.Fprintf(w, "agriconnect_go_gc_pause_seconds_total %s\n", strconv.FormatFloat(float64(ms.PauseTotalNs)/1e9, 'f', -1, 64))
	fmt.Fprintln(w, "# HELP agriconnect_uptime_seconds Seconds since the server started.")
	fmt.Fprintln(w, "# TYPE agriconnect_uptime_seconds gauge")
	fmt.Fprintf(w, "agriconnect_uptime_seconds %s\n", strconv.FormatFloat(time.Since(r.started).Seconds(), 'f', 0, 64))
}
