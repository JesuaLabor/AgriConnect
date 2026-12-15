package fieldreport

import (
	"math"
	"testing"
	"time"
)

// box makes a rectangle west..east, south..north in metres east/north of (125.13, 8.15).
func box(w, s, e, n float64) *Field {
	const mLon, mLat = 1 / 110200.0, 1 / 110600.0
	p := func(x, y float64) Point { return Point{125.13 + x*mLon, 8.15 + y*mLat} }
	f, err := NewField([]Point{p(w, s), p(e, s), p(e, n), p(w, n)})
	if err != nil {
		panic(err)
	}
	return f
}

func TestOverlapShareIsTheShareOfTheFirstFieldInsideTheSecond(t *testing.T) {
	a := box(0, 0, 100, 100)
	for _, c := range []struct {
		name string
		b    *Field
		want float64
	}{
		{"identical", box(0, 0, 100, 100), 1},
		{"covers it", box(-50, -50, 150, 150), 1},
		{"half", box(50, 0, 150, 100), 0.5},
		{"a quarter", box(50, 50, 150, 150), 0.25},
		{"apart", box(200, 200, 300, 300), 0},
		{"touching edge only", box(100, 0, 200, 100), 0},
	} {
		if got := OverlapShare(a, c.b); math.Abs(got-c.want) > 0.05 {
			t.Errorf("%s: %.3f, want %.2f", c.name, got, c.want)
		}
	}
	// the first field is the denominator: a small field inside a big one is wholly overlapped, the big one only a little
	small, big := box(40, 40, 80, 80), box(0, 0, 200, 200)
	if OverlapShare(small, big) < 0.95 || OverlapShare(big, small) > 0.05 {
		t.Errorf("small in big %.2f, big in small %.2f", OverlapShare(small, big), OverlapShare(big, small))
	}
}

func TestOverlapShareStaysBoundedForTheBiggestFields(t *testing.T) {
	a, b := box(0, 0, 690, 690), box(345, 0, 1035, 690) // about 48 ha each, the biggest allowed
	if got := OverlapShare(a, b); math.Abs(got-0.5) > 0.05 {
		t.Errorf("%.3f", got)
	}
}

func TestCompactness(t *testing.T) {
	if c := box(0, 0, 100, 100).Compactness(); math.Abs(c-math.Pi/4) > 0.02 {
		t.Errorf("square %.3f", c)
	}
	if c := box(0, 0, 1000, 10).Compactness(); c > 0.05 {
		t.Errorf("strip %.3f", c)
	}
}

// The biggest farm against the most candidates the check ever compares must stay quick (a submit waits for it).
func TestTheWorstCaseOverlapCheckIsFast(t *testing.T) {
	a := box(0, 0, 690, 690)
	peers := make([]*Field, 200)
	for i := range peers {
		peers[i] = box(float64(i)*3, 0, float64(i)*3+690, 690)
	}
	start := time.Now()
	worst := 0.0
	for _, p := range peers {
		if s := OverlapShare(a, p); s > worst {
			worst = s
		}
	}
	if took := time.Since(start); took > 2*time.Second || worst < 0.9 {
		t.Errorf("200 comparisons of the biggest farm took %v (worst share %.2f)", took, worst)
	}
}
