package fieldreport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// DefaultSTACURL is the public Element84 Earth Search API; DefaultAssetBase is where its Sentinel-2 files live.
	DefaultSTACURL   = "https://earth-search.aws.element84.com/v1"
	DefaultAssetBase = "https://sentinel-cogs.s3.us-west-2.amazonaws.com/sentinel-s2-l2a-cogs/"
	maxSTACBody      = 16 << 20
	searchLimit      = 300
)

// ErrImagery means the satellite photos could not be reached or read; a later try may work.
var ErrImagery = errors.New("the satellite photos are not reachable right now")

// asset is one band file of a scene.
type asset struct {
	Href      string
	Transform [6]float64 // GDAL order: pixel width, 0, west edge, 0, -pixel height, north edge
	Scale     float64
	Offset    float64
}

// Scene is one satellite pass over the field.
type Scene struct {
	ID            string
	Day           string // YYYY-MM-DD
	Cloud         float64
	Zone          int // UTM zone (north) of the scene's files
	OffsetApplied bool
	Red, NIR, SCL asset
}

type stacResponse struct {
	Features []struct {
		ID         string `json:"id"`
		Properties struct {
			Datetime      string  `json:"datetime"`
			Cloud         float64 `json:"eo:cloud_cover"`
			EPSG          int     `json:"proj:epsg"`
			OffsetApplied bool    `json:"earthsearch:boa_offset_applied"`
		} `json:"properties"`
		Assets map[string]struct {
			Href      string    `json:"href"`
			Transform []float64 `json:"proj:transform"`
			Bands     []struct {
				Scale  float64 `json:"scale"`
				Offset float64 `json:"offset"`
			} `json:"raster:bands"`
		} `json:"assets"`
	} `json:"features"`
}

// checkAsset is the guard against a search answer that points the server somewhere else: an address is fetched only when it is
// on the allowed host, under the allowed path, with no credentials, query or fragment.
func checkAsset(base *url.URL, href string) error {
	u, err := url.Parse(href)
	if err != nil {
		return errors.New("bad address")
	}
	if u.Scheme != base.Scheme || u.Host != base.Host || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		!strings.HasPrefix(u.Path, base.Path) || strings.Contains(u.Path, "..") || strings.Contains(u.Path, "//") {
		return errors.New("address is not on the imagery host")
	}
	return nil
}

func toAsset(a struct {
	Href      string    `json:"href"`
	Transform []float64 `json:"proj:transform"`
	Bands     []struct {
		Scale  float64 `json:"scale"`
		Offset float64 `json:"offset"`
	} `json:"raster:bands"`
}) (asset, error) {
	if len(a.Transform) < 6 || a.Transform[0] <= 0 || a.Transform[4] >= 0 || a.Transform[1] != 0 || a.Transform[3] != 0 {
		return asset{}, errors.New("unsupported grid")
	}
	out := asset{Href: a.Href, Scale: 1}
	copy(out.Transform[:], a.Transform[:6])
	if len(a.Bands) > 0 && a.Bands[0].Scale > 0 {
		out.Scale, out.Offset = a.Bands[0].Scale, a.Bands[0].Offset
	}
	return out, nil
}

// search lists the Sentinel-2 L2A scenes over the box between two days. Scenes whose files are not on the imagery host, are not
// in a Philippine UTM zone or lack a band are left out, and counted in rejected.
func (s *Source) search(ctx context.Context, bbox [4]float64, from, to time.Time) (scenes []Scene, rejected int, err error) {
	base, err := url.Parse(s.AssetBase)
	if err != nil || base.Host == "" {
		return nil, 0, errors.New("the imagery address is not configured")
	}
	body, _ := json.Marshal(map[string]any{
		"collections": []string{"sentinel-2-l2a"},
		"bbox":        bbox,
		"datetime":    from.UTC().Format("2006-01-02T15:04:05Z") + "/" + to.UTC().Format("2006-01-02T15:04:05Z"),
		"limit":       searchLimit,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.STACURL, "/")+"/search", bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %v", ErrImagery, scrub(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("%w: search answered %d", ErrImagery, resp.StatusCode)
	}
	var sr stacResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxSTACBody)).Decode(&sr); err != nil {
		return nil, 0, fmt.Errorf("%w: unreadable search answer", ErrImagery)
	}
	for _, f := range sr.Features {
		if len(f.Properties.Datetime) < 10 || f.Properties.EPSG < 32650 || f.Properties.EPSG > 32652 {
			rejected++
			continue
		}
		sc := Scene{ID: f.ID, Day: f.Properties.Datetime[:10], Cloud: f.Properties.Cloud, Zone: f.Properties.EPSG - 32600, OffsetApplied: f.Properties.OffsetApplied}
		ok := true
		for key, dst := range map[string]*asset{"red": &sc.Red, "nir": &sc.NIR, "scl": &sc.SCL} {
			a, found := f.Assets[key]
			if !found || checkAsset(base, a.Href) != nil {
				ok = false
				break
			}
			if *dst, err = toAsset(a); err != nil {
				ok = false
				break
			}
		}
		if !ok {
			rejected++
			continue
		}
		scenes = append(scenes, sc)
	}
	return scenes, rejected, nil
}

// scrub keeps a transport error from carrying the request (and so the field's bounding box) into logs or answers.
func scrub(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err.Error()
	}
	return err.Error()
}
