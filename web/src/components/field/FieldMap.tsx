import { forwardRef, useEffect, useImperativeHandle, useRef } from 'react';
import L from 'leaflet';
import 'leaflet/dist/leaflet.css';
import { FIELD_MAP, TILE_BUDGET, tileUrl } from './mapConfig';
import type { Corner } from '../../utils/fieldGeometry';

export interface FieldMapHandle {
  /** The middle of what the farmer sees, as [longitude, latitude]: lets a keyboard user place a corner without a pointer. */
  centre: () => Corner;
  /** Move the view to a place: [west, south, east, north] when known, else a point. */
  goTo: (lng: number, lat: number, bbox?: [number, number, number, number], maxZoom?: number) => void;
}

interface Props {
  corners: Corner[];
  invalid: boolean;
  disabled: boolean;
  /** Show place and road names on the satellite picture. */
  names?: boolean;
  onAdd: (c: Corner) => void;
  onMove: (index: number, c: Corner) => void;
  /** Called once when this visit has used its tile budget and the map pictures stop loading. */
  onBudget?: () => void;
}

const toLatLng = (c: Corner): L.LatLngTuple => [c[1], c[0]];
const fromLatLng = (p: L.LatLng): Corner => [p.lng, p.lat];

// The map is drawn only here; the page keeps the corners. Colors are literal because Leaflet paints them itself (both pass 3:1 on a map).
export const FieldMap = forwardRef<FieldMapHandle, Props>(function FieldMap({ corners, invalid, disabled, names = true, onAdd, onMove, onBudget }, ref) {
  const host = useRef<HTMLDivElement>(null);
  const map = useRef<L.Map | null>(null);
  const shape = useRef<L.Polygon | L.Polyline | null>(null);
  const pins = useRef<L.Marker[]>([]);
  const layerRef = useRef<L.TileLayer | null>(null);
  const latest = useRef({ onAdd, onMove, onBudget, disabled });
  latest.current = { onAdd, onMove, onBudget, disabled };

  useImperativeHandle(ref, () => ({
    centre: () => fromLatLng(map.current!.getCenter()),
    goTo: (lng, lat, bbox, maxZoom = 15) => {
      const m = map.current;
      if (!m) return;
      if (bbox) m.fitBounds([[bbox[1], bbox[0]], [bbox[3], bbox[2]]], { maxZoom });
      else m.setView([lat, lng], 14);
    },
  }), []);

  useEffect(() => {
    if (!host.current) return;
    const m = L.map(host.current, {
      center: FIELD_MAP.start, zoom: FIELD_MAP.startZoom, minZoom: FIELD_MAP.minZoom, maxZoom: FIELD_MAP.maxZoom,
      maxBounds: FIELD_MAP.bounds, maxBoundsViscosity: 1, worldCopyJump: false,
      attributionControl: false,
    });
    L.control.attribution({ prefix: false }).addTo(m); // no "Leaflet" credit (optional); the data credits the tile provider asks for stay
    const layer = L.tileLayer(FIELD_MAP.tiles, { attribution: FIELD_MAP.attribution, maxZoom: FIELD_MAP.maxZoom, tileSize: FIELD_MAP.tileSize, zoomOffset: FIELD_MAP.zoomOffset }).addTo(m);
    layerRef.current = layer;
    let loaded = 0;
    layer.on('tileloadstart', () => {
      if (++loaded === TILE_BUDGET) {
        layer.remove(); // the free allowance is protected: no more pictures this visit (corners can still be placed)
        latest.current.onBudget?.();
      }
    });
    m.on('click', (e: L.LeafletMouseEvent) => {
      if (!latest.current.disabled) latest.current.onAdd(fromLatLng(e.latlng));
    });
    map.current = m;
    return () => {
      layerRef.current = null;
      m.remove();
      map.current = null;
      shape.current = null;
      pins.current = [];
    };
  }, []);

  // Names on or off: the same picture from the other Mapbox style (a layer removed by the tile budget stays removed).
  useEffect(() => {
    layerRef.current?.setUrl(tileUrl(names));
  }, [names]);

  // Redraw the outline and its corner handles whenever the corners change.
  useEffect(() => {
    const m = map.current;
    if (!m) return;
    shape.current?.remove();
    pins.current.forEach((p) => p.remove());
    const pts = corners.map(toLatLng);
    const style = { color: invalid ? '#B42318' : '#1F6F43', weight: 3, fillColor: invalid ? '#B42318' : '#1F6F43', fillOpacity: 0.22 };
    if (pts.length >= 3) shape.current = L.polygon(pts, style).addTo(m);
    else if (pts.length === 2) shape.current = L.polyline(pts, style).addTo(m);
    else shape.current = null;
    pins.current = corners.map((c, i) => {
      const pin = L.marker(toLatLng(c), {
        draggable: !disabled,
        keyboard: false, // the page's buttons are the keyboard way to change corners
        icon: L.divIcon({ className: 'fr-pin', html: `<span>${i + 1}</span>`, iconSize: [28, 28], iconAnchor: [14, 14] }),
      }).addTo(m);
      pin.on('dragend', () => latest.current.onMove(i, fromLatLng(pin.getLatLng())));
      return pin;
    });
  }, [corners, invalid, disabled]);

  return <div ref={host} className="fr-map" role="region" aria-label="Map. Tap the corners of your field in order. Arrow keys move the map, plus and minus zoom." tabIndex={0} />;
});
