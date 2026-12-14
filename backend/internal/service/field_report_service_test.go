package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/fieldreport"
	"github.com/agriconnect/backend/internal/models"
)

type gateSeries struct {
	started chan struct{}
	release chan struct{}
}

func (g *gateSeries) Series(ctx context.Context, f *fieldreport.Field) (*fieldreport.Series, error) {
	g.started <- struct{}{}
	select {
	case <-g.release:
		return &fieldreport.Series{}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

var fieldReq = models.FieldReportRequest{Polygon: [][]float64{{125.0800, 7.9000}, {125.0809, 7.9000}, {125.0809, 7.9009}, {125.0800, 7.9009}}}

func TestOneAnalysisAtATimePerFarmerAndAFixedNumberPerServer(t *testing.T) {
	g := &gateSeries{started: make(chan struct{}, 8), release: make(chan struct{})}
	s := NewFieldReportService(g, FieldReportOptions{Enabled: true, MaxConcurrent: 2, Timeout: 5 * time.Second})
	var wg sync.WaitGroup
	run := func(id string) {
		wg.Add(1)
		go func() { defer wg.Done(); s.Analyze(context.Background(), id, fieldReq) }()
	}
	run("a")
	run("b")
	<-g.started
	<-g.started
	if _, err := s.Analyze(context.Background(), "a", fieldReq); !errors.Is(err, ErrFieldReportBusy) {
		t.Errorf("the same farmer twice: %v", err)
	}
	if _, err := s.Analyze(context.Background(), "c", fieldReq); !errors.Is(err, ErrFieldReportOverloaded) {
		t.Errorf("a third farmer with two slots: %v", err)
	}
	close(g.release)
	wg.Wait()
	// the slots and the farmer's lock are given back
	g2 := &gateSeries{started: make(chan struct{}, 8), release: make(chan struct{})}
	close(g2.release)
	s.src = g2
	if _, err := s.Analyze(context.Background(), "a", fieldReq); err != nil {
		t.Errorf("after finishing: %v", err)
	}
	if _, err := s.Analyze(context.Background(), "c", fieldReq); err != nil {
		t.Errorf("after finishing: %v", err)
	}
}

func TestAFailedAnalysisGivesTheSlotBack(t *testing.T) {
	s := NewFieldReportService(failing{}, FieldReportOptions{Enabled: true, MaxConcurrent: 1})
	for i := 0; i < 3; i++ {
		if _, err := s.Analyze(context.Background(), "a", fieldReq); errors.Is(err, ErrFieldReportBusy) || errors.Is(err, ErrFieldReportOverloaded) {
			t.Fatalf("try %d: %v", i, err)
		}
	}
}

type failing struct{}

func (failing) Series(context.Context, *fieldreport.Field) (*fieldreport.Series, error) {
	return nil, errors.New("down")
}

func TestARefusedOutlineTakesNoSlot(t *testing.T) {
	g := &gateSeries{started: make(chan struct{}, 1), release: make(chan struct{})}
	s := NewFieldReportService(g, FieldReportOptions{Enabled: true, MaxConcurrent: 1})
	bad := models.FieldReportRequest{Polygon: [][]float64{{125.08, 7.9}}}
	for i := 0; i < 3; i++ {
		if _, err := s.Analyze(context.Background(), "a", bad); !errors.Is(err, fieldreport.ErrInvalid) {
			t.Fatalf("%v", err)
		}
	}
	if len(s.slots) != 0 || len(s.running) != 0 {
		t.Errorf("slots %d running %d", len(s.slots), len(s.running))
	}
}

func TestAnAnalysisThatTakesTooLongIsStoppedAndReportedAsImageryTrouble(t *testing.T) {
	g := &gateSeries{started: make(chan struct{}, 1), release: make(chan struct{})}
	s := NewFieldReportService(g, FieldReportOptions{Enabled: true, MaxConcurrent: 1, Timeout: 50 * time.Millisecond})
	_, err := s.Analyze(context.Background(), "a", fieldReq)
	if !errors.Is(err, fieldreport.ErrImagery) {
		t.Fatalf("%v", err)
	}
	if strings.Contains(err.Error(), "125.08") {
		t.Errorf("%v", err)
	}
	if len(s.slots) != 0 {
		t.Error("the slot was not given back")
	}
}

func TestSwitchedOffNeverTouchesTheImagery(t *testing.T) {
	g := &gateSeries{started: make(chan struct{}, 1), release: make(chan struct{})}
	s := NewFieldReportService(g, FieldReportOptions{Enabled: false})
	if _, err := s.Analyze(context.Background(), "a", fieldReq); !errors.Is(err, ErrFieldReportOff) || len(g.started) != 0 {
		t.Fatalf("%v", err)
	}
}

type tallyCounter struct {
	mu   sync.Mutex
	n    map[string]int
	fail bool
}

func (c *tallyCounter) Fail(_ context.Context, key string, _ time.Duration, _ time.Time) (int, error) {
	if c.fail {
		return 0, errors.New("store down")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n[key]++
	return c.n[key], nil
}

type okSeries struct{}

func (okSeries) Series(context.Context, *fieldreport.Field) (*fieldreport.Series, error) {
	return &fieldreport.Series{}, nil
}

func TestEachFarmerHasAnHourlyAllowanceCountedPerPerson(t *testing.T) {
	svc := NewFieldReportService(okSeries{}, FieldReportOptions{Enabled: true})
	c := &tallyCounter{n: map[string]int{}}
	svc.SetLimit(c, 3)
	for i := 0; i < 3; i++ {
		if _, err := svc.Analyze(context.Background(), "farmer-a", fieldReq); err != nil {
			t.Fatalf("reading %d: %v", i+1, err)
		}
	}
	if _, err := svc.Analyze(context.Background(), "farmer-a", fieldReq); !errors.Is(err, ErrFieldReportTooMany) {
		t.Fatalf("a fourth reading: %v", err)
	}
	if _, err := svc.Analyze(context.Background(), "farmer-b", fieldReq); err != nil {
		t.Fatalf("another farmer shares nothing: %v", err)
	}
}

func TestRefusedOutlinesAndBusyFarmersDoNotSpendTheAllowance(t *testing.T) {
	g := &gateSeries{started: make(chan struct{}, 1), release: make(chan struct{})}
	svc := NewFieldReportService(g, FieldReportOptions{Enabled: true})
	c := &tallyCounter{n: map[string]int{}}
	svc.SetLimit(c, 5)
	if _, err := svc.Analyze(context.Background(), "f", models.FieldReportRequest{Polygon: [][]float64{{125.08, 7.9}}}); !errors.Is(err, fieldreport.ErrInvalid) {
		t.Fatal(err)
	}
	if c.n["fieldreport:f"] != 0 {
		t.Fatalf("a bad outline was counted: %v", c.n)
	}
	done := make(chan struct{})
	go func() { _, _ = svc.Analyze(context.Background(), "f", fieldReq); close(done) }()
	<-g.started
	if _, err := svc.Analyze(context.Background(), "f", fieldReq); !errors.Is(err, ErrFieldReportBusy) {
		t.Fatal(err)
	}
	close(g.release)
	<-done
	if c.n["fieldreport:f"] != 1 {
		t.Fatalf("only the running reading counts: %v", c.n)
	}
}

func TestAFailingCounterNeverStopsAFarmer(t *testing.T) {
	svc := NewFieldReportService(okSeries{}, FieldReportOptions{Enabled: true})
	svc.SetLimit(&tallyCounter{n: map[string]int{}, fail: true}, 1)
	for i := 0; i < 3; i++ {
		if _, err := svc.Analyze(context.Background(), "f", fieldReq); err != nil {
			t.Fatal(err)
		}
	}
}
