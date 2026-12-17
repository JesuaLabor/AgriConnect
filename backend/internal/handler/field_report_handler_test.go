package handler

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/fieldreport"
	"github.com/agriconnect/backend/internal/service"
)

type stubSeries struct {
	series *fieldreport.Series
	err    error
	calls  int
}

func (s *stubSeries) Series(ctx context.Context, f *fieldreport.Field) (*fieldreport.Series, error) {
	s.calls++
	return s.series, s.err
}

func okSeries() *fieldreport.Series {
	return &fieldreport.Series{From: "2025-12-10", To: "2026-12-10", ScenesFound: 40, ScenesRead: 24, Skipped: 3, Level: 1,
		Observations: []fieldreport.Observation{{Date: "2026-03-05", Cloud: 12, ClearPct: 100, NDVI: 0.71, Pixels: 25}}}
}

func analyzeWith(t *testing.T, src *stubSeries, enabled bool, body string) *httptest.ResponseRecorder {
	t.Helper()
	svc := service.NewFieldReportService(src, service.FieldReportOptions{Enabled: enabled, MaxConcurrent: 2, Timeout: time.Second})
	req := httptest.NewRequest(http.MethodPost, "/api/field-report/analyze", strings.NewReader(body))
	rec := httptest.NewRecorder()
	NewFieldReportHandler(svc).Analyze(rec, req)
	return rec
}

const goodOutline = `{"polygon":[[125.0800,7.9000],[125.0809,7.9000],[125.0809,7.9009],[125.0800,7.9009]]}`

func TestAValidFieldGetsTheSeriesWithThePilotNotice(t *testing.T) {
	src := &stubSeries{series: okSeries()}
	rec := analyzeWith(t, src, true, goodOutline)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	for _, want := range []string{`"areaHa":1`, `"pixelMeters":20`, `"scenesUsed":1`, `"scenesCloudy":3`, `"ndvi":0.71`, `"analysis":{"outline":{"status":"ok","pixels":25},"crop":{"crop":"unclear"`, "at least 8", `"reviewed":false`, "pilot estimate", "not an official advisory"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("answer lacks %q: %s", want, rec.Body)
		}
	}
	// the answer is about the photos: the outline is not sent back
	for _, c := range []string{"125.08", "7.900", "polygon"} {
		if strings.Contains(rec.Body.String(), c) {
			t.Errorf("the answer echoes the outline (%s)", c)
		}
	}
}

func TestTheFieldReportIsOffUntilTheOperatorSwitchesItOn(t *testing.T) {
	src := &stubSeries{series: okSeries()}
	if rec := analyzeWith(t, src, false, goodOutline); rec.Code != http.StatusServiceUnavailable || src.calls != 0 {
		t.Fatalf("%d, imagery read %d times", rec.Code, src.calls)
	}
}

func TestARefusedOutlineIs400WithTheReasonAndNoCoordinate(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"two corners":     {`{"polygon":[[125.0800,7.9000],[125.0809,7.9000]]}`, "at least 3 corners"},
		"crossing":        {`{"polygon":[[125.0800,7.9000],[125.0809,7.9009],[125.0809,7.9000],[125.0800,7.9009]]}`, "crosses itself"},
		"outside":         {`{"polygon":[[100.0000,7.9000],[100.0009,7.9000],[100.0009,7.9009]]}`, "outside the Philippines"},
		"a corner of one": {`{"polygon":[[125.0800],[125.0809,7.9000],[125.0809,7.9009]]}`, "longitude and a latitude"},
		"no polygon":      {`{}`, "at least 3 corners"},
	} {
		src := &stubSeries{series: okSeries()}
		rec := analyzeWith(t, src, true, c.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: %d %s, want 400 with %q", name, rec.Code, rec.Body, c.want)
		}
		if src.calls != 0 {
			t.Errorf("%s: the imagery was read for a refused outline", name)
		}
		for _, secret := range []string{"125.08", "7.900", "100.0"} {
			if strings.Contains(rec.Body.String(), secret) {
				t.Errorf("%s: the answer echoes a coordinate (%s): %s", name, secret, rec.Body)
			}
		}
	}
}

func TestImageryTroubleIs503AndTheFarmerIsToldToTryLater(t *testing.T) {
	src := &stubSeries{err: errors.Join(fieldreport.ErrImagery, errors.New("search answered 500"))}
	rec := analyzeWith(t, src, true, goodOutline)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	if strings.Contains(rec.Body.String(), "500") {
		t.Errorf("the answer leaks the upstream detail: %s", rec.Body)
	}
	if rec := analyzeWith(t, &stubSeries{err: errors.New("boom")}, true, goodOutline); rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "boom") {
		t.Errorf("an unknown fault: %d %s", rec.Code, rec.Body)
	}
}

// The outline is the farmer's location: nothing about it may reach the server log, even for an unknown field or a bad body.
func TestTheOutlineNeverReachesTheLog(t *testing.T) {
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)
	src := &stubSeries{series: okSeries()}
	analyzeWith(t, src, true, goodOutline)
	analyzeWith(t, &stubSeries{err: errors.New("could not read 125.0800 7.9000")}, true, goodOutline)
	analyzeWith(t, src, true, `{"polygon":[[125.0800,7.9000],[125.0809,7.9000],[125.0809,7.9009]],"extra":1}`)
	analyzeWith(t, src, true, `{"polygon":[[125.0800,7.9000],`)
	if strings.Contains(buf.String(), "125.08") || strings.Contains(buf.String(), "7.900") {
		t.Fatalf("the log carries a coordinate: %s", buf.String())
	}
}

type gateSeries struct{ started, release chan struct{} }

func (g gateSeries) Series(ctx context.Context, f *fieldreport.Field) (*fieldreport.Series, error) {
	g.started <- struct{}{}
	<-g.release
	return okSeries(), nil
}

// A second analysis from the same farmer while one runs is 429 with a wait hint, and the first still finishes.
func TestASecondAnalysisWhileOneRunsIs429(t *testing.T) {
	g := gateSeries{started: make(chan struct{}, 1), release: make(chan struct{})}
	svc := service.NewFieldReportService(g, service.FieldReportOptions{Enabled: true, MaxConcurrent: 2, Timeout: 5 * time.Second})
	h := NewFieldReportHandler(svc)
	call := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.Analyze(rec, httptest.NewRequest(http.MethodPost, "/api/field-report/analyze", strings.NewReader(goodOutline)))
		return rec
	}
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- call() }()
	<-g.started
	if rec := call(); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("%d %v", rec.Code, rec.Header())
	}
	close(g.release)
	if rec := <-first; rec.Code != http.StatusOK {
		t.Errorf("the first analysis: %d", rec.Code)
	}
}

type countsEverything struct{}

func (countsEverything) Fail(context.Context, string, time.Duration, time.Time) (int, error) {
	return 99, nil
}

func TestAFarmerOverTheHourlyAllowanceIs429WithALongWait(t *testing.T) {
	src := &stubSeries{series: okSeries()}
	svc := service.NewFieldReportService(src, service.FieldReportOptions{Enabled: true, MaxConcurrent: 2, Timeout: time.Second})
	svc.SetLimit(countsEverything{}, 6)
	rec := httptest.NewRecorder()
	NewFieldReportHandler(svc).Analyze(rec, httptest.NewRequest(http.MethodPost, "/api/field-report/analyze", strings.NewReader(goodOutline)))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "3600" || src.calls != 0 {
		t.Errorf("%d %v calls=%d", rec.Code, rec.Header(), src.calls)
	}
}
