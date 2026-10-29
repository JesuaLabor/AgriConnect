package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Billing cycles.
const (
	CycleMonthly = "monthly"
	CycleAnnual  = "annual"
)

// Codes of plans the system itself refers to.
const (
	PlanPilot  = "pilot"
	PlanLegacy = "legacy"
)

// Plan is one subscription offer. Prices are integer centavos (PHP); never floats. The Platform Admin edits plans, so a
// price change never needs a deploy and never changes an invoice that was already issued.
type Plan struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	Code        string        `bson:"code"          json:"code"`
	Name        string        `bson:"name"          json:"name"`
	Description string        `bson:"description,omitempty" json:"description,omitempty"`
	AppliesTo   string        `bson:"applies_to"    json:"appliesTo"` // any, municipality or city
	// Monthly and Annual are the base prices for the cycle. SeatsIncluded 0 means unlimited seats.
	MonthlyCentavos       int64 `bson:"monthly_centavos"        json:"monthlyCentavos"`
	AnnualCentavos        int64 `bson:"annual_centavos"         json:"annualCentavos"`
	SeatsIncluded         int   `bson:"seats_included"          json:"seatsIncluded"`
	ExtraSeatMonthlyCents int64 `bson:"extra_seat_monthly_centavos" json:"extraSeatMonthlyCentavos"`
	// AnnualMonths is how many months of extra seats an annual invoice charges (10 = two months free).
	AnnualMonths int `bson:"annual_months" json:"annualMonths"`
	// Pilot plans are free, have no end date, are assigned only by the Platform Admin and never produce invoices.
	Pilot bool `bson:"pilot" json:"pilot"`
	// DisabledFeatures lists the features this plan does not include. Empty means every feature, so older plans, the pilot
	// and tenants with no plan need no migration.
	DisabledFeatures []string `bson:"disabled_features,omitempty" json:"disabledFeatures"`
	// AIDecided marks a plan whose AI setting was chosen on purpose (seeded, or set by the Platform Admin). Plans without it get
	// the assistant excluded once, by the startup migration.
	AIDecided bool      `bson:"ai_decided,omitempty" json:"-"`
	Active    bool      `bson:"active"     json:"active"`
	Sort      int       `bson:"sort"       json:"sort"`
	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

// PlanRequest is the JSON body for POST /api/platform/plans and PUT /api/platform/plans/{code} (nil = unchanged on PUT).
type PlanRequest struct {
	Code                  string  `json:"code,omitempty"`
	Name                  *string `json:"name,omitempty"`
	Description           *string `json:"description,omitempty"`
	AppliesTo             *string `json:"appliesTo,omitempty"`
	MonthlyCentavos       *int64  `json:"monthlyCentavos,omitempty"`
	AnnualCentavos        *int64  `json:"annualCentavos,omitempty"`
	SeatsIncluded         *int    `json:"seatsIncluded,omitempty"`
	ExtraSeatMonthlyCents *int64  `json:"extraSeatMonthlyCentavos,omitempty"`
	AnnualMonths          *int    `json:"annualMonths,omitempty"`
	Pilot                 *bool   `json:"pilot,omitempty"`
	AIAssistant           *bool   `json:"aiAssistant,omitempty"` // false switches the AI assistant off for tenants on this plan
	Active                *bool   `json:"active,omitempty"`
	Sort                  *int    `json:"sort,omitempty"`
}

// Allows reports whether the plan includes a feature.
func (p *Plan) Allows(feature string) bool {
	for _, f := range p.DisabledFeatures {
		if f == feature {
			return false
		}
	}
	return true
}

// QuoteLine is one row of a price breakdown.
type QuoteLine struct {
	Code           string `bson:"code"            json:"code"` // base, seats, discount
	Description    string `bson:"description"     json:"description"`
	Quantity       int    `bson:"quantity"        json:"quantity"`
	UnitCentavos   int64  `bson:"unit_centavos"   json:"unitCentavos"`
	AmountCentavos int64  `bson:"amount_centavos" json:"amountCentavos"` // negative for a discount
}

// Breakdown is what a tenant would pay for a plan, cycle and seat count.
type Breakdown struct {
	PlanCode     string      `json:"planCode"`
	PlanName     string      `json:"planName"`
	Cycle        string      `json:"cycle"`
	Seats        int         `json:"seats"`
	Lines        []QuoteLine `json:"lines"`
	Subtotal     int64       `json:"subtotalCentavos"`
	TaxBps       int         `json:"taxBps"` // 1200 = 12 %; 0 = no tax line (prices include tax)
	Tax          int64       `json:"taxCentavos"`
	Total        int64       `json:"totalCentavos"`
	Pilot        bool        `json:"pilot"`
	MonthlyEquiv int64       `json:"monthlyEquivalentCentavos"`
}

// SubscriptionRequest is the JSON body for PUT /api/platform/tenants/{id}/subscription. Nil fields are unchanged.
type SubscriptionRequest struct {
	PlanCode           *string `json:"planCode,omitempty"`
	BillingCycle       *string `json:"billingCycle,omitempty"`
	BillingEmail       *string `json:"billingEmail,omitempty"`
	PaymentTermsDays   *int    `json:"paymentTermsDays,omitempty"`
	PriceOverride      *int64  `json:"priceOverrideCentavos,omitempty"`
	ClearPriceOverride bool    `json:"clearPriceOverride,omitempty"`
	DiscountPercent    *int    `json:"discountPercent,omitempty"`
	DiscountNote       *string `json:"discountNote,omitempty"`
	IntendedPlanCode   *string `json:"intendedPlanCode,omitempty"` // "" clears it
}

// ConvertPilotRequest is the JSON body for POST /api/platform/tenants/{id}/convert-pilot.
type ConvertPilotRequest struct {
	PlanCode string `json:"planCode"`
	Cycle    string `json:"cycle"`
}
