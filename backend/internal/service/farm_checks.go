package service

import (
	"context"
	"fmt"

	"github.com/agriconnect/backend/internal/fieldreport"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
)

// The thresholds of the automatic checks. They only decide what the municipality's team is told to look at; a check never rejects or
// verifies a farm.
const (
	farmOverlapFlag   = 0.20 // share of this farm that lies inside one other farm
	farmSizeRatio     = 0.5  // declared and drawn size differ by more than half...
	farmSizeMinGapHa  = 0.5  // ...and by more than this many hectares
	farmLargeHa       = 20.0
	farmThinCompact   = 0.08
	farmCheckMaxPeers = 200
)

// runChecks measures a farm against what the municipality already holds and what the farmer declared. Messages never contain a coordinate,
// the name or id of another farm, or the other farmer: a farmer reading "overlaps another farm" must not learn whose land is nearby.
func (s *FarmService) runChecks(ctx context.Context, farm *models.Farm, f *fieldreport.Field) []models.FarmCheck {
	out := []models.FarmCheck{{Key: "valid_shape", Result: "ok"}}

	// overlap with the municipality's other submitted or verified farms (the farmer's own other farms count too)
	overlap := models.FarmCheck{Key: "overlap", Result: "ok"}
	peers, err := s.repo.OverlapCandidates(ctx, repository.TenantScope(farm.TenantID), farm.BBox, farm.ID)
	if err != nil {
		overlap = models.FarmCheck{Key: "overlap", Result: "unavailable", Message: "the comparison with other farms could not be run"}
	} else {
		worst := 0.0
		for i := range peers {
			if i >= farmCheckMaxPeers {
				break
			}
			pf, perr := fieldOf(peers[i].Ring)
			if perr != nil {
				continue
			}
			if share := fieldreport.OverlapShare(f, pf); share > worst {
				worst = share
			}
		}
		if worst > farmOverlapFlag {
			overlap = models.FarmCheck{Key: "overlap", Result: "flag", Message: fmt.Sprintf("about %d%% of this farm lies inside another farm already sent or verified", int(worst*100+0.5))}
		}
	}
	out = append(out, overlap)

	// declared size on the farmer's latest application
	size := models.FarmCheck{Key: "size", Result: "unavailable", Message: "the farmer has not declared a farm size on an application"}
	if s.progs != nil {
		if apps, aerr := s.progs.ListApplicationsByFarmer(ctx, farm.FarmerID); aerr == nil {
			for _, a := range apps {
				if a.FarmSizeHectares <= 0 {
					continue
				}
				gap := f.AreaHa - a.FarmSizeHectares
				if gap < 0 {
					gap = -gap
				}
				if gap > farmSizeMinGapHa && gap > farmSizeRatio*a.FarmSizeHectares {
					size = models.FarmCheck{Key: "size", Result: "flag", Message: fmt.Sprintf("the outline is %.2f ha; the farmer declared %.2f ha on an application", f.AreaHa, a.FarmSizeHectares)}
				} else {
					size = models.FarmCheck{Key: "size", Result: "ok", Message: fmt.Sprintf("the outline is %.2f ha; the farmer declared %.2f ha on an application", f.AreaHa, a.FarmSizeHectares)}
				}
				break // the latest one
			}
		}
	}
	out = append(out, size)

	shape := models.FarmCheck{Key: "shape", Result: "ok"}
	switch {
	case f.AreaHa > farmLargeHa:
		shape = models.FarmCheck{Key: "shape", Result: "flag", Message: fmt.Sprintf("a very large farm (%.1f ha)", f.AreaHa)}
	case f.Compactness() < farmThinCompact:
		shape = models.FarmCheck{Key: "shape", Result: "flag", Message: "a long and thin outline: it may follow a road, a river or a boundary"}
	}
	out = append(out, shape)

	out = append(out, models.FarmCheck{Key: "boundary", Result: "unavailable", Message: "the municipal boundary is not on file: check that the farm is in the farmer's barangay"})
	return out
}
