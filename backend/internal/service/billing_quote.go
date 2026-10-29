package service

import (
	"errors"
	"fmt"
	"strings"

	"github.com/agriconnect/backend/internal/models"
)

// QuoteOptions are the inputs of a price breakdown besides the plan.
type QuoteOptions struct {
	Cycle           string
	Seats           int    // staff seats the tenant uses
	PriceOverride   *int64 // negotiated base price for this tenant (centavos), replaces the plan's
	DiscountPercent int    // 0 to 100, applied to base plus extra seats
	DiscountNote    string
	TaxBps          int // 1200 = 12 %; 0 = prices include tax and no tax line is shown
}

// roundDiv returns a*b/d rounded half up, for non-negative values.
func roundDiv(a, b, d int64) int64 { return (a*b + d/2) / d }

func money(c int64) string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	whole := fmt.Sprint(c / 100)
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	return fmt.Sprintf("%sPHP %s.%02d", sign, whole, c%100)
}

// Quote is the single price calculation: the quote screens, the invoices and the revenue tiles all call it, so they
// cannot disagree. All amounts are integer centavos.
func Quote(plan *models.Plan, o QuoteOptions) (models.Breakdown, error) {
	b := models.Breakdown{PlanCode: plan.Code, PlanName: plan.Name, Cycle: o.Cycle, Seats: o.Seats, TaxBps: o.TaxBps, Pilot: plan.Pilot, Lines: []models.QuoteLine{}}
	if o.Cycle != models.CycleMonthly && o.Cycle != models.CycleAnnual {
		return b, errors.New("billing cycle must be monthly or annual")
	}
	if o.Seats < 0 {
		return b, errors.New("seats cannot be negative")
	}
	if o.PriceOverride != nil && *o.PriceOverride < 0 {
		return b, errors.New("price override cannot be negative")
	}
	if o.DiscountPercent < 0 || o.DiscountPercent > 100 {
		return b, errors.New("discount must be between 0 and 100 percent")
	}
	if o.TaxBps < 0 || o.TaxBps > 10000 {
		return b, errors.New("tax must be between 0 and 100 percent")
	}
	cycleWord := map[string]string{models.CycleMonthly: "monthly", models.CycleAnnual: "annual"}[o.Cycle]

	if plan.Pilot { // free, unlimited seats, nothing to adjust
		b.Lines = append(b.Lines, models.QuoteLine{Code: "base", Description: plan.Name + " (free pilot)", Quantity: 1})
		return b, nil
	}

	base, desc := plan.MonthlyCentavos, plan.Name+" subscription ("+cycleWord+")"
	if o.Cycle == models.CycleAnnual {
		base = plan.AnnualCentavos
	}
	if o.PriceOverride != nil {
		base, desc = *o.PriceOverride, plan.Name+" subscription ("+cycleWord+", negotiated price)"
	}
	b.Lines = append(b.Lines, models.QuoteLine{Code: "base", Description: desc, Quantity: 1, UnitCentavos: base, AmountCentavos: base})
	sum := base

	if extra := o.Seats - plan.SeatsIncluded; plan.SeatsIncluded > 0 && extra > 0 && plan.ExtraSeatMonthlyCents > 0 {
		months := int64(1)
		if o.Cycle == models.CycleAnnual {
			months = int64(plan.AnnualMonths)
			if months <= 0 {
				months = 12
			}
		}
		unit := plan.ExtraSeatMonthlyCents * months
		amt := unit * int64(extra)
		b.Lines = append(b.Lines, models.QuoteLine{Code: "seats", Description: fmt.Sprintf("Extra staff seats (%d beyond the %d included)", extra, plan.SeatsIncluded), Quantity: extra, UnitCentavos: unit, AmountCentavos: amt})
		sum += amt
	}

	if o.DiscountPercent > 0 && sum > 0 {
		d := roundDiv(sum, int64(o.DiscountPercent), 100)
		text := fmt.Sprintf("Discount %d%%", o.DiscountPercent)
		if n := strings.TrimSpace(o.DiscountNote); n != "" {
			text += ": " + n
		}
		b.Lines = append(b.Lines, models.QuoteLine{Code: "discount", Description: text, Quantity: 1, UnitCentavos: -d, AmountCentavos: -d})
		sum -= d
	}

	b.Subtotal = sum
	b.Tax = roundDiv(sum, int64(o.TaxBps), 10000)
	b.Total = b.Subtotal + b.Tax
	b.MonthlyEquiv = b.Total
	if o.Cycle == models.CycleAnnual {
		b.MonthlyEquiv = roundDiv(b.Total, 1, 12)
	}
	return b, nil
}
