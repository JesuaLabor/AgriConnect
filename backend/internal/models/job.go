package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// JobRun is the record of one run of a scheduled job.
type JobRun struct {
	ID         bson.ObjectID  `bson:"_id,omitempty" json:"id"`
	Name       string         `bson:"name"          json:"name"`
	StartedAt  time.Time      `bson:"started_at"    json:"startedAt"`
	FinishedAt time.Time      `bson:"finished_at"   json:"finishedAt"`
	Counts     map[string]int `bson:"counts,omitempty" json:"counts,omitempty"`
	Error      string         `bson:"error,omitempty"  json:"error,omitempty"`
}

// JobsOverview is the "did the scheduler run?" tile of the Platform overview.
type JobsOverview struct {
	LastRunAt *time.Time `json:"lastRunAt,omitempty"`
	LastError string     `json:"lastError,omitempty"`
}

// BillingOverview is the revenue tile of the Platform overview. Amounts are centavos and exclude tax.
type BillingOverview struct {
	MRRCentavos         int64 `json:"mrrCentavos"`         // monthly recurring revenue of active paying tenants
	OutstandingCentavos int64 `json:"outstandingCentavos"` // issued, unpaid
	OverdueCentavos     int64 `json:"overdueCentavos"`
	OverdueCount        int   `json:"overdueCount"`
	Pilots              int   `json:"pilots"`      // tenants on the free pilot
	Paying              int   `json:"paying"`      // active tenants on a paid plan
	WithoutPlan         int   `json:"withoutPlan"` // active or trial tenants with no plan assigned
}
