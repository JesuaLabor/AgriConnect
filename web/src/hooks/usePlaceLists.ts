import { useEffect, useState } from 'react';
import { locationApi } from '../api/location';
import type { Place } from '../api/location';

const isCity = (p: Place): boolean => p.level === 'city' || p.level === 'municipality';

/**
 * The names behind the Region, Province and Municipality filters (the stored names are the PSGC ones), and the PSGC code
 * of a chosen region, province or municipality (`regionCodeOf`, `provinceCodeOf`, `municipalityCodeOf`), which is what the
 * server filters by. Provinces and municipalities load
 * when the level above is chosen; a region without provinces (the National Capital Region) lists its cities as
 * municipalities. While loading, or if the API is unreachable, the lists are empty.
 */
export const usePlaceLists = (regionName?: string, provinceName?: string) => {
  const [regions, setRegions] = useState<Place[]>([]);
  const [provinces, setProvinces] = useState<Place[] | null>(null);
  const [municipalities, setMunicipalities] = useState<Place[]>([]);

  useEffect(() => {
    let live = true;
    locationApi.children().then((r) => live && setRegions(r)).catch(() => undefined);
    return () => { live = false; };
  }, []);

  const region = regions.find((r) => r.name === regionName);
  useEffect(() => {
    let live = true;
    setProvinces(null);
    if (region) locationApi.children(region.code).then((kids) => live && setProvinces(kids.filter((k) => k.level === 'province'))).catch(() => undefined);
    return () => { live = false; };
  }, [region?.code]); // eslint-disable-line react-hooks/exhaustive-deps

  const province = provinces?.find((p) => p.name === provinceName);
  useEffect(() => {
    let live = true;
    setMunicipalities([]);
    if (province) {
      locationApi.children(province.code).then((kids) => live && setMunicipalities(kids.filter(isCity))).catch(() => undefined);
    } else if (region && provinces !== null && provinces.length === 0) {
      // a region without provinces: its cities sit directly under it (all of NCR)
      locationApi.children(region.code).then((kids) => live && setMunicipalities(kids.filter(isCity))).catch(() => undefined);
    }
    return () => { live = false; };
  }, [province?.code, region?.code, provinces]); // eslint-disable-line react-hooks/exhaustive-deps

  return {
    regions: regions.map((r) => r.name),
    provinces: (provinces ?? []).map((p) => p.name),
    municipalities: municipalities.map((m) => m.name),
    /** The PSGC codes of a region, province, municipality or city in the current lists, by name. */
    regionCodeOf: (name?: string): string | undefined => regions.find((r) => r.name === name)?.code,
    provinceCodeOf: (name?: string): string | undefined => provinces?.find((p) => p.name === name)?.code,
    municipalityCodeOf: (name?: string): string | undefined => municipalities.find((m) => m.name === name)?.code,
  };
};
