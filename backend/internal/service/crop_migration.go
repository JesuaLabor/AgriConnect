package service

import (
	"context"
	"log"

	"github.com/agriconnect/backend/internal/models"
)

type seedCrop struct {
	name     string
	local    []string
	category models.CropCategory
	emoji    string
}

// seedCrops are the crops the platform used before the catalog existed (the old hard-coded presets).
var seedCrops = []seedCrop{
	{"Yellow Corn", []string{"Mais"}, models.CropGrains, "🌽"},
	{"White Corn", []string{"Mais Puti"}, models.CropGrains, "🌽"},
	{"Palay", []string{"Paddy Rice"}, models.CropGrains, "🌾"},
	{"Milled Rice", []string{"Bigas"}, models.CropGrains, "🍚"},
	{"Red Onion", []string{"Sibuyas"}, models.CropVegetable, "🧅"},
	{"Garlic", []string{"Bawang"}, models.CropSpice, "🧄"},
	{"Tomato", []string{"Kamatis"}, models.CropVegetable, "🍅"},
	{"Eggplant", []string{"Talong"}, models.CropVegetable, "🍆"},
	{"Cabbage", []string{"Repolyo"}, models.CropVegetable, "🥬"},
	{"Banana", []string{"Lakatan", "Saging"}, models.CropFruit, "🍌"},
	{"Cassava", []string{"Kamoteng Kahoy"}, models.CropRoot, "🥔"},
	{"Sweet Potato", []string{"Camote"}, models.CropRoot, "🍠"},
}

// CropMigrationReport says what MigrateCropCatalog did.
type CropMigrationReport struct{ Seeded, Linked, Unmatched int }

// MigrateCropCatalog seeds the catalog with the crops used so far and links old price records to them by name.
// It is idempotent. Names that match no crop, or more than one, stay unlinked for the Platform Admin to assign.
func (s *CropService) MigrateCropCatalog(ctx context.Context) (CropMigrationReport, error) {
	var rep CropMigrationReport
	for _, sc := range seedCrops {
		keys := models.CropKeys(sc.name, sc.local)
		if existing, err := s.crops.FindByKeys(ctx, keys); err != nil {
			return rep, err
		} else if len(existing) > 0 {
			continue
		}
		unit := "kg"
		if _, err := s.createCrop(ctx, nil, &cropFields{name: sc.name, local: sc.local, category: sc.category, defaultUnit: unit, units: []string{"kg", "sack", "ton"}, emoji: sc.emoji}); err != nil {
			return rep, err
		}
		rep.Seeded++
	}

	names, err := s.prices.UnmatchedNames(ctx)
	if err != nil {
		return rep, err
	}
	for _, n := range names {
		matches, err := s.crops.FindByKeys(ctx, models.LegacyNameCandidates(n.Name))
		if err != nil {
			return rep, err
		}
		if len(matches) != 1 || !matches[0].Active {
			rep.Unmatched++ // none, or ambiguous
			continue
		}
		linked, err := s.prices.AssignCrop(ctx, n.Name, &matches[0])
		if err != nil {
			return rep, err
		}
		rep.Linked += int(linked)
	}
	if rep.Seeded+rep.Linked+rep.Unmatched > 0 {
		log.Printf("crop catalog migration: seeded %d crops, linked %d price records, %d names need manual assignment", rep.Seeded, rep.Linked, rep.Unmatched)
	}
	return rep, nil
}
