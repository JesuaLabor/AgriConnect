package models

// RotationDisclaimer is shown with every rotation answer: the planner is an aid, not an advisory.
const RotationDisclaimer = "A planning aid based on typical values, not an official advisory. Ask your agricultural technician before changing what you plant."

// RotationSuggestRequest asks for the best 12-month rotations. Goals are one to three of save_water, build_soil, lower_risk, earn_more,
// save_labor, most important first. Nothing in it identifies the farmer and nothing is stored.
type RotationSuggestRequest struct {
	Goals        []string `json:"goals"`
	StartMonth   int      `json:"startMonth"`             // calendar month 1 to 12 the plan starts in
	PreviousCrop string   `json:"previousCrop,omitempty"` // key of the crop just harvested, from GET /api/rotation-planner/crops
}

// RotationApplyRequest keeps one plan: the same start month and previous crop, and the crop keys in order. The server works out the dates.
type RotationApplyRequest struct {
	StartMonth   int      `json:"startMonth"`
	PreviousCrop string   `json:"previousCrop,omitempty"`
	Crops        []string `json:"crops"`
}

// RotationCrop is a crop the planner knows.
type RotationCrop struct {
	Key        string   `json:"key"`
	Name       string   `json:"name"`
	LocalNames []string `json:"localNames"`
}

// RotationCropsResponse lists the crops a farmer can name as the one just harvested.
type RotationCropsResponse struct {
	Crops      []RotationCrop `json:"crops"`
	Reviewed   bool           `json:"reviewed"`
	Note       string         `json:"note"`
	Disclaimer string         `json:"disclaimer"`
}

// RotationStep is one crop of a plan, planted and harvested in calendar months (1 to 12).
type RotationStep struct {
	Crop         string `json:"crop"`
	Name         string `json:"name"`
	StartIdx     int    `json:"startIdx"` // months after the plan's first month
	Months       int    `json:"months"`
	PlantMonth   int    `json:"plantMonth"`
	HarvestMonth int    `json:"harvestMonth"`
}

// RotationLevels are relative levels 1 (low) to 3 (high). For waterUse, climateRisk and labor lower is easier; for soilHealth and income higher is better.
type RotationLevels struct {
	WaterUse    int `json:"waterUse"`
	SoilHealth  int `json:"soilHealth"`
	ClimateRisk int `json:"climateRisk"`
	Labor       int `json:"labor"`
	Income      int `json:"income"`
}

// RotationOption is one ranked rotation.
type RotationOption struct {
	Steps    []RotationStep `json:"steps"`
	Levels   RotationLevels `json:"levels"`
	Score    float64        `json:"score"` // 0 to 1, only meaningful against the other options of the same answer
	Why      []string       `json:"why"`
	Families int            `json:"families"`
}

// RotationSuggestResponse is the best rotations for the request. Reviewed is false until an agronomist has signed the data off, and the
// screen must say so.
type RotationSuggestResponse struct {
	StartMonth int              `json:"startMonth"`
	StartYear  int              `json:"startYear"` // the next time StartMonth comes round (this year when it has not passed)
	Options    []RotationOption `json:"options"`
	Reviewed   bool             `json:"reviewed"`
	Note       string           `json:"note"`
	Disclaimer string           `json:"disclaimer"`
}

// RotationApplyResponse says what was added to the farmer's calendar. Skipped counts activities that were already there.
type RotationApplyResponse struct {
	Created []FarmActivity `json:"created"`
	Skipped int            `json:"skipped"`
}
