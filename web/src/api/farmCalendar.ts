import { apiClient } from './index';
import type { FarmActivity, FarmActivityPayload } from '../types/farmCalendar';

export interface CalendarRange {
  startDate?: string;
  endDate?: string;
}

export const farmCalendarApi = {
  list: async (range?: CalendarRange): Promise<FarmActivity[]> => {
    const params = new URLSearchParams();
    if (range?.startDate) params.append('startDate', range.startDate);
    if (range?.endDate) params.append('endDate', range.endDate);
    const res = await apiClient.get<FarmActivity[]>(`/api/farm-calendar/activities?${params.toString()}`);
    return res.data;
  },
  create: async (payload: FarmActivityPayload): Promise<FarmActivity> => (await apiClient.post<FarmActivity>('/api/farm-calendar/activities', payload)).data,
  update: async (id: string, payload: FarmActivityPayload): Promise<FarmActivity> => (await apiClient.put<FarmActivity>(`/api/farm-calendar/activities/${id}`, payload)).data,
  setDone: async (id: string, done: boolean): Promise<FarmActivity> => (await apiClient.post<FarmActivity>(`/api/farm-calendar/activities/${id}/done`, { done })).data,
  remove: async (id: string): Promise<void> => {
    await apiClient.delete(`/api/farm-calendar/activities/${id}`);
  },
};
