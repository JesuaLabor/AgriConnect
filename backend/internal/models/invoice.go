package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Invoice statuses. draft -> issued -> paid; a draft or an issued invoice may be voided; nothing is ever deleted.
const (
	InvoiceDraft  = "draft"
	InvoiceIssued = "issued"
	InvoicePaid   = "paid"
	InvoiceVoid   = "void"
)

// InvoiceSeller is who the billing statement is from, frozen when it is issued.
type InvoiceSeller struct {
	Name                string `bson:"name"                 json:"name"`
	Address             string `bson:"address,omitempty"    json:"address,omitempty"`
	TIN                 string `bson:"tin,omitempty"        json:"tin,omitempty"`
	PaymentInstructions string `bson:"payment_instructions,omitempty" json:"paymentInstructions,omitempty"`
}

// InvoicePayment records how an invoice was paid.
type InvoicePayment struct {
	Method         string        `bson:"method"                   json:"method"`
	Reference      string        `bson:"reference,omitempty"      json:"reference,omitempty"`
	Note           string        `bson:"note,omitempty"           json:"note,omitempty"`
	RecordedBy     bson.ObjectID `bson:"recorded_by,omitempty"    json:"-"`
	RecordedByName string        `bson:"recorded_by_name,omitempty" json:"recordedByName,omitempty"`
}

// Invoice is a billing statement for one tenant and period. Amounts are frozen at creation: editing the plan later
// never changes an invoice. It is not an official receipt or a BIR invoice.
type Invoice struct {
	ID          bson.ObjectID   `bson:"_id,omitempty" json:"id"`
	Number      string          `bson:"number,omitempty" json:"number,omitempty"` // INV-2026-0001, assigned when issued
	Seq         int             `bson:"seq,omitempty"    json:"-"`
	TenantID    bson.ObjectID   `bson:"tenant_id"     json:"tenantId"`
	TenantName  string          `bson:"tenant_name"   json:"tenantName"`
	PlanCode    string          `bson:"plan_code"     json:"planCode"`
	PlanName    string          `bson:"plan_name"     json:"planName"`
	Cycle       string          `bson:"cycle"         json:"cycle"`
	Seats       int             `bson:"seats"         json:"seats"`
	PeriodStart time.Time       `bson:"period_start"  json:"periodStart"`
	PeriodEnd   time.Time       `bson:"period_end"    json:"periodEnd"`
	Lines       []QuoteLine     `bson:"lines"         json:"lines"`
	Subtotal    int64           `bson:"subtotal"      json:"subtotalCentavos"`
	TaxBps      int             `bson:"tax_bps"       json:"taxBps"`
	Tax         int64           `bson:"tax"           json:"taxCentavos"`
	Total       int64           `bson:"total"         json:"totalCentavos"`
	Currency    string          `bson:"currency"      json:"currency"`
	PONumber    string          `bson:"po_number,omitempty" json:"poNumber,omitempty"`
	Note        string          `bson:"note,omitempty"      json:"note,omitempty"`
	Status      string          `bson:"status"        json:"status"`
	Seller      InvoiceSeller   `bson:"seller"        json:"seller"`
	IssuedAt    *time.Time      `bson:"issued_at,omitempty" json:"issuedAt,omitempty"`
	DueAt       *time.Time      `bson:"due_at,omitempty"    json:"dueAt,omitempty"`
	PaidAt      *time.Time      `bson:"paid_at,omitempty"   json:"paidAt,omitempty"`
	Payment     *InvoicePayment `bson:"payment,omitempty" json:"payment,omitempty"`
	VoidReason  string          `bson:"void_reason,omitempty" json:"voidReason,omitempty"`
	VoidedAt    *time.Time      `bson:"voided_at,omitempty"   json:"voidedAt,omitempty"`
	// RemindersSent records the overdue reminders already sent, so a job run twice sends once.
	RemindersSent map[string]time.Time `bson:"reminders_sent,omitempty" json:"-"`
	CreatedBy     bson.ObjectID        `bson:"created_by,omitempty" json:"-"`
	CreatedAt     time.Time            `bson:"created_at"    json:"createdAt"`
	UpdatedAt     time.Time            `bson:"updated_at"    json:"updatedAt"`
	// Overdue is computed on read: issued and past its due date.
	Overdue bool `bson:"-" json:"overdue"`
}

// InvoiceRequest is the JSON body for POST /api/platform/tenants/{id}/invoices. Everything is optional: the plan,
// cycle, discount and override come from the tenant's subscription, the seats from its staff count.
type InvoiceRequest struct {
	Seats    *int   `json:"seats,omitempty"`
	PONumber string `json:"poNumber,omitempty"`
	Note     string `json:"note,omitempty"`
}

// PayInvoiceRequest is the JSON body for POST /api/platform/invoices/{id}/pay.
type PayInvoiceRequest struct {
	Method    string `json:"method"`
	Reference string `json:"reference"`
	Note      string `json:"note"`
}

// VoidInvoiceRequest is the JSON body for POST /api/platform/invoices/{id}/void.
type VoidInvoiceRequest struct {
	Reason string `json:"reason"`
}

// TenantBilling is what a Municipal/City Admin sees about their own subscription (GET /api/billing).
type TenantBilling struct {
	PlanCode         string     `json:"planCode"`
	PlanName         string     `json:"planName"`
	Pilot            bool       `json:"pilot"`
	Cycle            string     `json:"billingCycle,omitempty"`
	Status           string     `json:"status"`
	SeatsUsed        int64      `json:"seatsUsed"`
	SeatLimit        int        `json:"seatLimit"`
	CurrentPeriodEnd *time.Time `json:"currentPeriodEnd,omitempty"`
	TrialEndsAt      *time.Time `json:"trialEndsAt,omitempty"`
	// Quote is the current price; for a pilot it is the intended plan's price (nil when none is chosen).
	Quote               *Breakdown    `json:"quote,omitempty"`
	QuoteIsPilotPreview bool          `json:"quoteIsPilotPreview"`
	Invoices            []Invoice     `json:"invoices"`
	Seller              InvoiceSeller `json:"seller"`
}
