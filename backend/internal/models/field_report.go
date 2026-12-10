package models

// FieldReportRequest carries the outline a farmer drew: corners as [longitude, latitude] pairs. It is the farmer's
// location, so it is read, used in memory and forgotten: never stored, logged or audited.
type FieldReportRequest struct {
	Polygon [][]float64 `json:"polygon"`
}
