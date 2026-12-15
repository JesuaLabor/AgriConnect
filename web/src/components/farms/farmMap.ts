import { lazy, useEffect, type RefObject } from 'react';
import type { FieldMapHandle } from '../field/FieldMap';
import type { Corner } from '../../utils/fieldGeometry';

export const FieldMapLazy = lazy(() => import('../field/FieldMap').then((m) => ({ default: m.FieldMap })));

/** Moves the map to the outline once, when the map is ready (it loads lazily, so the handle appears a moment after the page). */
export function useFitOnce(mapRef: RefObject<FieldMapHandle | null>, corners: Corner[], key: string): void {
  useEffect(() => {
    if (corners.length < 3) return;
    const lons = corners.map((c) => c[0]);
    const lats = corners.map((c) => c[1]);
    const bbox: [number, number, number, number] = [Math.min(...lons), Math.min(...lats), Math.max(...lons), Math.max(...lats)];
    let tries = 0;
    const t = setInterval(() => {
      if (mapRef.current) {
        mapRef.current.goTo((bbox[0] + bbox[2]) / 2, (bbox[1] + bbox[3]) / 2, bbox, 18); // close enough to see a single farm
        clearInterval(t);
      } else if (++tries > 40) clearInterval(t);
    }, 150);
    return () => clearInterval(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);
}
