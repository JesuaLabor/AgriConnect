import { loadCached, type Loaded } from '../../db/apiCache';
import { programsApi } from '../../api/programs';
import type { GovernmentProgram, ProgramApplication } from '../../types/program';
import { slimApplications } from './util';

export const loadPrograms = (): Promise<Loaded<GovernmentProgram[]>> => loadCached('programs:list', programsApi.list, undefined, true);
export const loadApplications = (): Promise<Loaded<ProgramApplication[]>> => loadCached('programs:apps', programsApi.myApplications, slimApplications);
