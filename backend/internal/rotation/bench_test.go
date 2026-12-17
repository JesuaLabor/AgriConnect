package rotation

import "testing"

func BenchmarkSuggest(b *testing.B) {
	d, _ := Default()
	req := Request{Goals: []Goal{GoalWater, GoalSoil, GoalIncome}, StartMonth: 6}
	for i := 0; i < b.N; i++ {
		if _, err := d.Suggest(req, 5); err != nil {
			b.Fatal(err)
		}
	}
}
