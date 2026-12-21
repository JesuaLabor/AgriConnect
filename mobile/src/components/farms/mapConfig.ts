// Copy of web/src/components/field/mapConfig.ts (same free-tier rules; the token is VITE_MAPBOX_TOKEN of THIS build).
// The base map under the drawing: Mapbox Satellite, kept inside Mapbox's FREE tier on purpose (no card on the account, so there is no
// bill: past the free allowance Mapbox stops answering instead of charging). Mapbox counts one request per tile, so:
//  - tiles are 512 px (one request covers four times the ground of a 256 px tile),
//  - the map cannot be moved outside the Philippines or zoomed out to the world (no wasted tiles),
//  - one visit stops loading pictures after TILE_BUDGET tiles (a farmer drawing a field needs a few dozen; the browser caches the rest).
// The token is a PUBLIC one (starts with "pk.") limited in the Mapbox account to this site's address, so it is safe in the page; never put a
// secret ("sk.") token here. Without a token a development build falls back to OpenStreetMap's street map (light use only), and a
// production build shows no map at all, so we never ship an unlicensed picture by accident.
const token = (import.meta.env.VITE_MAPBOX_TOKEN as string | undefined)?.trim() ?? '';

/** Place search (Mapbox geocoding, free tier, same public token); only with a token. Asked on submit, never while typing. */
export const placeSearchUrl = (q: string): string | null =>
  token ? `https://api.mapbox.com/search/geocode/v6/forward?q=${encodeURIComponent(q)}&country=ph&types=region,district,place,locality,neighborhood&limit=5&access_token=${token}` : null;

/** Satellite picture, with town, barangay and road names on top or without them (both are Mapbox styles, same 512 px tile requests). */
export const tileUrl = (names: boolean): string =>
  token ? `https://api.mapbox.com/styles/v1/mapbox/${names ? 'satellite-streets-v12' : 'satellite-v9'}/tiles/512/{z}/{x}/{y}?access_token=${token}` : 'https://tile.openstreetmap.org/{z}/{x}/{y}.png';

export const FIELD_MAP = {
  ready: token !== '' || import.meta.env.DEV,
  tiles: tileUrl(true), // names on by default: a farmer finds the barangay first
  tileSize: token ? 512 : 256,
  zoomOffset: token ? -1 : 0, // a 512 px tile is one zoom level coarser
  // Attribution Mapbox asks for. Check the current Mapbox terms for the wordmark rule before launch.
  attribution: token
    ? '&copy; <a href="https://www.mapbox.com/about/maps/">Mapbox</a> &copy; <a href="https://www.openstreetmap.org/about/">OpenStreetMap</a> &copy; Maxar'
    : '&copy; OpenStreetMap contributors',
  maxZoom: 19,
  minZoom: 8,
  bounds: [[4, 116], [21.5, 127]] as [[number, number], [number, number]], // the Philippines, as the server also requires
  // Bukidnon, where the pilot runs. The farmer pans and zooms to the field: the browser is not asked for the location.
  start: [8.15, 125.13] as [number, number], // latitude, longitude
  startZoom: 10,
};

/** Tiles one visit may load before the satellite layer stops (protects the free tier). */
export const TILE_BUDGET = Number(import.meta.env.VITE_TILE_BUDGET) || 500; // VITE_TILE_BUDGET is for tests only
