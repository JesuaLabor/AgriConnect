// The base map under the drawing. The address is one setting so the imagery source can change without touching the page.
// PLACEHOLDER: OpenStreetMap's own tile server is for light use only and is a street map, not a satellite picture.
// Choose the real imagery (and settle its licence for a commercial service) before the field report is switched on.
export const FIELD_MAP = {
  tiles: (import.meta.env.VITE_FIELD_MAP_TILES as string | undefined) || 'https://tile.openstreetmap.org/{z}/{x}/{y}.png',
  attribution: (import.meta.env.VITE_FIELD_MAP_ATTRIBUTION as string | undefined) || '&copy; OpenStreetMap contributors',
  maxZoom: 19,
  // Bukidnon, where the pilot runs. The farmer pans and zooms to the field: the browser is not asked for the location.
  start: [8.15, 125.13] as [number, number], // latitude, longitude
  startZoom: 10,
};
