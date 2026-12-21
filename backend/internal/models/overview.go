package models

import "time"

// PlatformOverview is what the Platform Admin sees at a glance: is anyone using the platform?
type PlatformOverview struct {
	GeneratedAt time.Time        `json:"generatedAt"`
	Tenants     TenantOverview   `json:"tenants"`
	People      PeopleOverview   `json:"people"`
	Prices      PriceOverview    `json:"prices"`
	Adoption    []TenantAdoption `json:"adoption"`
	Queues      QueueOverview    `json:"queues"`
	Billing     BillingOverview  `json:"billing"`
	Jobs        JobsOverview     `json:"jobs"`
	AI          AIOverview       `json:"ai"`
	Market      MarketOverview   `json:"market"`
}

// MarketOverview counts what happened in the (platform-wide) marketplace in the last 30 days: numbers only, never who or what was said.
type MarketOverview struct {
	Listings     int64 `json:"listings30d"`     // crop listings posted
	CropOrders   int64 `json:"cropOrders30d"`   // crop orders placed
	SupplyOrders int64 `json:"supplyOrders30d"` // supply orders placed
	Messages     int64 `json:"messages30d"`     // chat messages sent
}

// TenantOverview counts tenants by the status that is enforced (an ended trial counts as suspended).
type TenantOverview struct {
	Total            int            `json:"total"`
	ByStatus         map[string]int `json:"byStatus"`
	TrialsEndingSoon int            `json:"trialsEndingSoon"` // trials that end within 7 days
	NoAdminYet       int            `json:"noAdminYet"`       // no admin has accepted the invitation
	AtSeatLimit      int            `json:"atSeatLimit"`
}

// PeopleOverview counts staff and members. Active staff signed in during the last 30 days; sign-in times are only
// recorded since this was introduced, so older accounts count as inactive until their next sign-in.
type PeopleOverview struct {
	Staff       int64            `json:"staff"`
	ActiveStaff int64            `json:"activeStaff30d"`
	Members     map[string]int64 `json:"members"` // approved farmers, buyers, suppliers
	NewMembers  int64            `json:"newMembers30d"`
	// ActiveMembers counts approved farmers, buyers and suppliers who signed in during the last 7 days (a number only, never who).
	ActiveMembers int64 `json:"activeMembers7d"`
}

// DayCount is a number of events on one Philippine calendar day.
type DayCount struct {
	Date  string `json:"date"` // YYYY-MM-DD
	Count int64  `json:"count"`
}

// PriceOverview counts price records by the day they were entered, for the last 30 days (days with none included).
type PriceOverview struct {
	PerDay []DayCount `json:"perDay"`
	Total  int64      `json:"total30d"`
	Today  int64      `json:"today"`
}

// TenantAdoption is one row of the adoption table: which municipalities are using the platform.
type TenantAdoption struct {
	TenantID       string      `json:"tenantId"`
	Name           string      `json:"name"`
	Status         string      `json:"status"`
	Staff          int64       `json:"staff"`
	SeatLimit      int         `json:"seatLimit"`
	ActiveStaff    int64       `json:"activeStaff30d"`
	Prices7d       int64       `json:"prices7d"`
	LastActivityAt *time.Time  `json:"lastActivityAt,omitempty"`
	Farms          *FarmFunnel `json:"farms,omitempty"` // counts only
	Quiet          bool        `json:"quiet"`           // no activity for 14 days (or never, for a tenant older than 14 days)
}

// QueueOverview is work waiting for the Platform Admin.
type QueueOverview struct {
	CropRequests        int64 `json:"cropRequests"`
	PendingApprovals    int64 `json:"pendingApprovals"`
	UnmatchedPriceNames int   `json:"unmatchedPriceNames"`
	OpenReports         int64 `json:"openReports"` // member reports waiting for the Platform Admin
}
