import React, { Suspense } from 'react';
import { FieldMapLazy, useFitOnce } from './farmMap';
import type { FieldMapHandle } from '../field/FieldMap';
import { FIELD_MAP } from '../field/mapConfig';

/** The outline of one farm on the satellite map, not editable. */
export const FarmMapView: React.FC<{ ring: [number, number][]; id: string }> = ({ ring, id }) => {
  const mapRef = React.useRef<FieldMapHandle>(null);
  useFitOnce(mapRef, ring, id);
  if (!FIELD_MAP.ready) return <p className="farms-note" role="status">The map is not available right now.</p>;
  return (
    <Suspense fallback={<div className="fr-map" role="status" aria-busy="true"><span className="cal-sr">Loading the map</span></div>}>
      <FieldMapLazy ref={mapRef} corners={ring} invalid={false} disabled names onAdd={() => {}} onMove={() => {}} />
    </Suspense>
  );
};
