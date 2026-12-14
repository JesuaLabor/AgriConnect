package models

import "github.com/agriconnect/backend/internal/fieldreport"

// FieldReportRequest carries the outline a farmer drew: corners as [longitude, latitude] pairs. It is the farmer's
// location, so it is read, used in memory and forgotten: never stored, logged or audited.
type FieldReportRequest struct {
	Polygon [][]float64 `json:"polygon"`
}

// FieldReportDisclaimer is shown with every field report: a pilot estimate, not an advisory.
const FieldReportDisclaimer = "A pilot estimate read from satellite photos, not an official advisory. It has not been checked against real fields yet: confirm it with your agricultural technician before you act on it."

// FieldObservation is what one clear satellite photo says about the field.
type FieldObservation struct {
	Date     string  `json:"date"`
	Cloud    float64 `json:"cloud"`
	ClearPct float64 `json:"clearPct"`
	NDVI     float64 `json:"ndvi"`
	WaterPct float64 `json:"waterPct"`
	BarePct  float64 `json:"barePct"`
	Pixels   int     `json:"pixels"`
	Spread   float64 `json:"spread"`
	EdgeOnly bool    `json:"edgeOnly,omitempty"`
}

// FieldReportResponse is the answer for one outline. It carries no coordinate: the farmer already has the outline.
type FieldReportResponse struct {
	AreaHa       float64               `json:"areaHa"`
	From         string                `json:"from"`
	To           string                `json:"to"`
	PixelMeters  int                   `json:"pixelMeters"`
	ScenesFound  int                   `json:"scenesFound"`  // photos over the field in the period
	ScenesRead   int                   `json:"scenesRead"`   // photos looked at (spread over the year)
	ScenesUsed   int                   `json:"scenesUsed"`   // clear enough to count
	ScenesCloudy int                   `json:"scenesCloudy"` // looked at but too cloudy over the field
	ScenesFailed int                   `json:"scenesFailed"` // could not be read
	Observations []FieldObservation    `json:"observations"`
	Analysis     *fieldreport.Analysis `json:"analysis"` // crop, health, rice stages, 30-day watch, harvest window, planner link
	Reviewed     bool                  `json:"reviewed"`
	Note         string                `json:"note"`
	Disclaimer   string                `json:"disclaimer"`
}
