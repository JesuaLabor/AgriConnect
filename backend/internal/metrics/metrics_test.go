package metrics

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"
)

func render(r *Registry) string {
	var b bytes.Buffer
	r.Write(&b)
	return b.String()
}

func TestHistogramIsCumulativeAndCountsMatch(t *testing.T) {
	r := New()
	for _, ms := range []int{3, 20, 20, 200, 3000, 20000} {
		r.Observe("GET", "/api/produce/listings", 200, time.Duration(ms)*time.Millisecond)
	}
	out := render(r)
	for _, want := range []string{
		`le="0.005"} 1`, `le="0.025"} 3`, `le="0.25"} 4`, `le="5"} 5`, `le="10"} 5`, `le="+Inf"} 6`,
		`_count{method="GET",route="/api/produce/listings",class="2xx"} 6`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "_sum{method=\"GET\",route=\"/api/produce/listings\",class=\"2xx\"} 23.243") {
		t.Errorf("sum is wrong:\n%s", out)
	}
}

func TestSeriesAreSplitByMethodRouteAndStatusClassOnly(t *testing.T) {
	r := New()
	r.Observe("GET", "/api/users/{id}", 200, time.Millisecond)
	r.Observe("GET", "/api/users/{id}", 404, time.Millisecond)
	r.Observe("GET", "/api/users/{id}", 404, time.Millisecond) // same class: one series
	r.Observe("POST", "/api/auth/login", 429, time.Millisecond)
	out := render(r)
	if n := strings.Count(out, "_count{"); n != 3 {
		t.Errorf("%d series, want 3:\n%s", n, out)
	}
	if !strings.Contains(out, `_count{method="GET",route="/api/users/{id}",class="4xx"} 2`) {
		t.Errorf("the two 404s were not one series:\n%s", out)
	}
}

func TestLabelValuesAreEscaped(t *testing.T) {
	r := New()
	r.Observe("GET", "/a\"b\\c\nd", 200, time.Millisecond)
	out := render(r)
	if !strings.Contains(out, `route="/a\"b\\c\nd"`) {
		t.Errorf("label not escaped:\n%s", out)
	}
	if strings.Contains(out, "c\nd\"") { // a raw newline inside a label would break the format
		t.Error("a raw newline reached the output inside a label")
	}
}

func TestInFlightGoesUpAndDown(t *testing.T) {
	r := New()
	done := r.InFlight()
	if !strings.Contains(render(r), "agriconnect_http_requests_in_flight 1") {
		t.Error("in flight not counted")
	}
	done()
	if !strings.Contains(render(r), "agriconnect_http_requests_in_flight 0") {
		t.Error("in flight not released")
	}
}

func TestSafeForConcurrentUse(t *testing.T) {
	r := New()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 500; j++ {
				r.Observe("GET", "/x", 200, time.Millisecond)
				_ = render(r)
			}
		}()
	}
	wg.Wait()
	if !strings.Contains(render(r), `_count{method="GET",route="/x",class="2xx"} 4000`) {
		t.Error("lost updates under concurrency")
	}
}

func TestRegisteredGaugeIsReadWhenWritten(t *testing.T) {
	r := New()
	n := 3.0
	r.RegisterGauge("agriconnect_event_streams", "Open streams.", func() float64 { return n })
	var b strings.Builder
	r.Write(&b)
	if !strings.Contains(b.String(), "# TYPE agriconnect_event_streams gauge\nagriconnect_event_streams 3\n") {
		t.Errorf("gauge missing:\n%s", b.String())
	}
	n = 5
	b.Reset()
	r.Write(&b)
	if !strings.Contains(b.String(), "agriconnect_event_streams 5\n") {
		t.Error("the gauge must be read at write time, not at registration")
	}
}
