package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/agriconnect/backend/internal/fieldreport"
	"github.com/agriconnect/backend/internal/models"
)

// ErrFieldReportNotReady is returned for an outline that passed every check, until the satellite reading is built.
var ErrFieldReportNotReady = errors.New("the satellite reading is not available yet")

// FieldReportService is a farmer's field report. The outline is checked and used in memory only.
type FieldReportService struct{}

func NewFieldReportService() *FieldReportService { return &FieldReportService{} }

// Field checks the request's outline. A refusal wraps fieldreport.ErrInvalid and never contains a coordinate.
func (s *FieldReportService) Field(req models.FieldReportRequest) (*fieldreport.Field, error) {
	ring := make([]fieldreport.Point, len(req.Polygon))
	for i, c := range req.Polygon {
		if len(c) != 2 {
			return nil, fmt.Errorf("%w: corner %d must be a longitude and a latitude", fieldreport.ErrInvalid, i+1)
		}
		ring[i] = fieldreport.Point{c[0], c[1]}
	}
	return fieldreport.NewField(ring)
}

// Analyze will read a year of satellite photos of the field (Phase 2). For now a valid outline is answered "not ready".
func (s *FieldReportService) Analyze(ctx context.Context, farmerID string, req models.FieldReportRequest) error {
	if _, err := s.Field(req); err != nil {
		return err
	}
	return ErrFieldReportNotReady
}
