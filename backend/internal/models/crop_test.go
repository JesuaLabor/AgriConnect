package models

import (
	"reflect"
	"testing"
)

func TestNormalizeCropKey(t *testing.T) {
	for in, want := range map[string]string{
		"  Sweet   POTATO ": "sweet potato",
		"Cámote!":           "camote",
		"Palay (Paddy)":     "palay paddy",
		"":                  "",
		"---":               "",
	} {
		if got := NormalizeCropKey(in); got != want {
			t.Errorf("NormalizeCropKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLegacyNameCandidates(t *testing.T) {
	got := LegacyNameCandidates("Yellow Corn (Mais)")
	if want := []string{"yellow corn mais", "yellow corn", "mais"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := LegacyNameCandidates("Tomato"); !reflect.DeepEqual(got, []string{"tomato"}) {
		t.Errorf("plain name: %v", got)
	}
}

func TestCropKeysAreDeduplicated(t *testing.T) {
	if got := CropKeys("Corn", []string{"corn", "Mais"}); !reflect.DeepEqual(got, []string{"corn", "mais"}) {
		t.Errorf("got %v", got)
	}
}
