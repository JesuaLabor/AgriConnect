import { LEAFLET_CSS, LEAFLET_JS } from './leaflet.generated.ts';

// Same base map as the web (web/src/components/field/mapConfig.ts): Mapbox Satellite 512 px tiles on the free tier, Philippines only, a tile
// budget per visit. The token must be a PUBLIC "pk." one; without it only a development build uses OpenStreetMap (light use).
export interface MapConfig { token: string; dev: boolean; tileBudget?: number }

export const mapReady = (c: MapConfig) => c.token !== '' || c.dev;

export function buildMapHtml(c: MapConfig): string {
  const mapbox = c.token !== '';
  const tiles = mapbox ? `https://api.mapbox.com/styles/v1/mapbox/satellite-streets-v12/tiles/512/{z}/{x}/{y}?access_token=${c.token}` : 'https://tile.openstreetmap.org/{z}/{x}/{y}.png';
  const attribution = mapbox ? '&copy; Mapbox &copy; OpenStreetMap &copy; Maxar' : '&copy; OpenStreetMap contributors';
  const cfg = JSON.stringify({ tiles, attribution, tileSize: mapbox ? 512 : 256, zoomOffset: mapbox ? -1 : 0, budget: c.tileBudget ?? 500 }).replace(/</g, String.raw`\u003c`); // never lets data close the script tag
  return `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,maximum-scale=1">
<style>${LEAFLET_CSS}html,body,#m{margin:0;height:100%;width:100%;background:#1c2b1c}.pin{width:28px;height:28px;margin:-14px 0 0 -14px;border-radius:50%;background:#2f7d32;border:3px solid #fff;box-sizing:border-box;color:#fff;font:700 12px sans-serif;text-align:center;line-height:22px}.leaflet-control-attribution{font-size:10px}</style></head>
<body><div id="m"></div><script>${LEAFLET_JS}</script><script>
var cfg=${cfg};
function send(o){window.ReactNativeWebView.postMessage(JSON.stringify(o))}
var map=L.map('m',{center:[8.15,125.13],zoom:10,minZoom:8,maxZoom:19,maxBounds:[[4,116],[21.5,127]],maxBoundsViscosity:1,attributionControl:false});
L.control.attribution({prefix:false}).addTo(map);
var loaded=0,layer=L.tileLayer(cfg.tiles,{attribution:cfg.attribution,maxZoom:19,tileSize:cfg.tileSize,zoomOffset:cfg.zoomOffset}).addTo(map);
layer.on('tileloadstart',function(){if(++loaded===cfg.budget){map.removeLayer(layer);send({t:'budget'})}});
var poly=null,pins=[],editable=false,fitted=false;
window.setRing=function(ring,ed){editable=ed;pins.forEach(function(p){map.removeLayer(p)});pins=[];if(poly){map.removeLayer(poly);poly=null}
 var ll=ring.map(function(c){return[c[1],c[0]]});
 if(ll.length>=3)poly=L.polygon(ll,{color:'#ffd54a',weight:3,fillOpacity:.2}).addTo(map);
 ll.forEach(function(p,i){var m=L.marker(p,{draggable:ed,icon:L.divIcon({className:'',html:'<div class="pin">'+(i+1)+'</div>',iconSize:[0,0]})}).addTo(map);
  m.on('dragend',function(){var q=m.getLatLng();send({t:'move',i:i,lon:q.lng,lat:q.lat})});pins.push(m)});
 if(!fitted&&ll.length>=3){fitted=true;map.fitBounds(L.latLngBounds(ll),{maxZoom:18,padding:[30,30]})}};
map.on('click',function(e){if(editable)send({t:'tap',lon:e.latlng.lng,lat:e.latlng.lat})});
send({t:'ready'});
</script></body></html>`;
}
