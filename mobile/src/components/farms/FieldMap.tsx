// Adapted from web/src/components/field/FieldMap.tsx. The outline is drawn here and kept only in React memory: nothing is logged or stored.
import { forwardRef, useEffect, useImperativeHandle, useRef } from 'react';
import L from 'leaflet';
import 'leaflet/dist/leaflet.css';
import { FIELD_MAP, TILE_BUDGET, tileUrl } from './mapConfig';
import type { Corner } from '../../utils/fieldGeometry';

export interface FieldMapHandle {
  /** The middle of what the farmer sees, as [longitude, latitude]: the crosshair and the "Add a corner here" button use it. */
  centre: () => Corner;
  goTo: (lng: number, lat: number, bbox?: [number, number, number, number], maxZoom?: number) => void;
}

interface Props {
  corners: Corner[];
  invalid: boolean;
  disabled: boolean;
  names?: boolean;
  onAdd: (c: Corner) => void;
  onMove: (index: number, c: Corner) => void;
  onBudget?: () => void;
  /** While walking the edge: the accepted points (a line) and where the person is now (a dot). Drawn on the plain map background too. */
  track?: Corner[];
  here?: Corner | null;
}

// Per visit (until the page is reloaded), not per mounted map: leaving and coming back must not reset the free-tier allowance.
let tilesLoaded = 0;

const toLatLng = (c: Corner): L.LatLngTuple => [c[1], c[0]];
const fromLatLng = (p: L.LatLng): Corner => [p.lng, p.lat];

export const FieldMap = forwardRef<FieldMapHandle, Props>(function FieldMap({ corners, invalid, disabled, names = true, onAdd, onMove, onBudget, track = [], here = null }, ref) {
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
    if (!host.current) return undefined;
    const m = L.map(host.current, {
      center: FIELD_MAP.start, zoom: FIELD_MAP.startZoom, minZoom: FIELD_MAP.minZoom, maxZoom: FIELD_MAP.maxZoom,
      maxBounds: FIELD_MAP.bounds, maxBoundsViscosity: 1, worldCopyJump: false, attributionControl: false,
    });
    L.control.attribution({ prefix: false }).addTo(m);
    const layer = L.tileLayer(FIELD_MAP.tiles, { attribution: FIELD_MAP.attribution, maxZoom: FIELD_MAP.maxZoom, tileSize: FIELD_MAP.tileSize, zoomOffset: FIELD_MAP.zoomOffset }).addTo(m);
    layerRef.current = layer;
    if (tilesLoaded >= TILE_BUDGET) { layer.remove(); queueMicrotask(() => latest.current.onBudget?.()); }
    layer.on('tileloadstart', () => {
      if (++tilesLoaded === TILE_BUDGET) { layer.remove(); latest.current.onBudget?.(); }
    });
    m.on('click', (e: L.LeafletMouseEvent) => { if (!latest.current.disabled) latest.current.onAdd(fromLatLng(e.latlng)); });
    map.current = m;
    return () => { layerRef.current = null; m.remove(); map.current = null; shape.current = null; pins.current = []; };
  }, []);

  useEffect(() => { layerRef.current?.setUrl(tileUrl(names)); }, [names]);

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
        draggable: !disabled, keyboard: false,
        icon: L.divIcon({ className: 'pf-pin', html: `<span>${i + 1}</span>`, iconSize: [28, 28], iconAnchor: [14, 14] }),
      }).addTo(m);
      pin.on('dragend', () => latest.current.onMove(i, fromLatLng(pin.getLatLng())));
      return pin;
    });
  }, [corners, invalid, disabled]);

  const line = useRef<L.Polyline | null>(null);
  const dot = useRef<L.CircleMarker | null>(null);
  const followed = useRef(false);
  useEffect(() => {
    const m = map.current;
    if (!m) return;
    line.current?.remove(); dot.current?.remove(); line.current = dot.current = null;
    if (track.length > 1) line.current = L.polyline(track.map(toLatLng), { weight: 5, className: 'pf-track' }).addTo(m);
    if (here) {
      dot.current = L.circleMarker(toLatLng(here), { radius: 9, weight: 3, fillOpacity: 1, className: 'pf-here' }).addTo(m);
      if (!followed.current) { followed.current = true; m.setView(toLatLng(here), Math.max(m.getZoom(), 18)); } else if (!m.getBounds().contains(toLatLng(here))) m.panTo(toLatLng(here));
    } else followed.current = false;
  }, [track, here]);

  return (
    <div className="pf-map" ref={host} role="region" tabIndex={0}
      aria-label={disabled && track.length > 0 ? 'Map showing the path you have walked.' : 'Map. Move the map so the cross is on a corner of your farm, then press Add a corner here. Arrow keys move the map, plus and minus zoom.'}>
      {!disabled && <div className="pf-cross" aria-hidden="true" />}
    </div>
  );
});
