import React, { useEffect, useRef } from 'react';
import L from 'leaflet';
import 'leaflet/dist/leaflet.css';
import { FIELD_MAP, TILE_BUDGET, tileUrl } from '../field/mapConfig';
import type { TeamFarm, FarmStatus } from '../../types/farm';

// Colors are literal because Leaflet paints them itself; each passes 3:1 on a satellite picture (and the list beside the map says the status in words).
const COLOR: Record<FarmStatus, string> = { draft: '#6B7280', submitted: '#1D4ED8', verified: '#15803D', rejected: '#B45309' };

interface Props {
  farms: TeamFarm[];
  selectedId: string | null;
  onSelect: (id: string) => void;
}

/** Several farm outlines on one satellite map; click one to select it. The list beside it is the keyboard and screen-reader way in. */
export const FarmsOverviewMap: React.FC<Props> = ({ farms, selectedId, onSelect }) => {
  const host = useRef<HTMLDivElement>(null);
  const map = useRef<L.Map | null>(null);
  const group = useRef<L.FeatureGroup | null>(null);
  const latest = useRef(onSelect);
  latest.current = onSelect;

  useEffect(() => {
    if (!host.current) return;
    const m = L.map(host.current, {
      center: FIELD_MAP.start, zoom: FIELD_MAP.startZoom, minZoom: FIELD_MAP.minZoom, maxZoom: FIELD_MAP.maxZoom,
      maxBounds: FIELD_MAP.bounds, maxBoundsViscosity: 1, attributionControl: false,
    });
    L.control.attribution({ prefix: false }).addTo(m);
    const layer = L.tileLayer(tileUrl(true), { attribution: FIELD_MAP.attribution, maxZoom: FIELD_MAP.maxZoom, tileSize: FIELD_MAP.tileSize, zoomOffset: FIELD_MAP.zoomOffset }).addTo(m);
    let loaded = 0;
    layer.on('tileloadstart', () => {
      if (++loaded === TILE_BUDGET) layer.remove(); // the free allowance is protected, as on the drawing map
    });
    group.current = L.featureGroup().addTo(m);
    map.current = m;
    return () => {
      m.remove();
      map.current = null;
      group.current = null;
    };
  }, []);

  const polys = useRef(new Map<string, { poly: L.Polygon; status: FarmStatus }>());

  // Rebuild the outlines (and fit the view) only when the farms change, not when one is selected.
  useEffect(() => {
    const m = map.current;
    const g = group.current;
    if (!m || !g) return;
    g.clearLayers();
    polys.current.clear();
    for (const f of farms) {
      const poly = L.polygon(f.ring.map((c) => [c[1], c[0]] as L.LatLngTuple), { color: COLOR[f.status], weight: 2.5, fillColor: COLOR[f.status], fillOpacity: 0.25 });
      poly.on('click', () => latest.current(f.id));
      g.addLayer(poly);
      polys.current.set(f.id, { poly, status: f.status });
    }
    const bounds = g.getBounds();
    if (bounds.isValid()) m.fitBounds(bounds, { maxZoom: 16, padding: [24, 24] });
  }, [farms]);

  useEffect(() => {
    polys.current.forEach(({ poly }, id) => poly.setStyle(id === selectedId ? { weight: 5, fillOpacity: 0.45 } : { weight: 2.5, fillOpacity: 0.25 }));
  }, [selectedId, farms]);

  return <div ref={host} className="fr-map farms-overview" role="region" aria-label="Map of the farms in the list. The list beside it has the same farms; choose one there to read it." tabIndex={0} />;
};
