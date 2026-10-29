import { apiClient } from './index';
import type { TenantSummary } from '../types/tenant';
import type { BillingCycle, BillingSettings, Breakdown, Invoice, InvoiceStatus, Plan, PlanPayload, SubscriptionPayload, TenantBilling } from '../types/billing';

/** Platform Admin: plans, subscriptions and invoices (billing statements). */
export const billingApi = {
  settings: async (): Promise<BillingSettings> => (await apiClient.get<BillingSettings>('/api/platform/billing/settings')).data,

  listPlans: async (): Promise<Plan[]> => (await apiClient.get<Plan[]>('/api/platform/plans')).data,
  createPlan: async (payload: PlanPayload): Promise<Plan> => (await apiClient.post<Plan>('/api/platform/plans', payload)).data,
  updatePlan: async (code: string, payload: PlanPayload): Promise<Plan> => (await apiClient.put<Plan>(`/api/platform/plans/${code}`, payload)).data,

  quote: async (tenantId: string, params: { plan?: string; cycle?: BillingCycle; seats?: number }): Promise<Breakdown> =>
    (await apiClient.get<Breakdown>(`/api/platform/tenants/${tenantId}/quote`, { params })).data,

  updateSubscription: async (tenantId: string, payload: SubscriptionPayload): Promise<TenantSummary> =>
    (await apiClient.put<TenantSummary>(`/api/platform/tenants/${tenantId}/subscription`, payload)).data,

  convertPilot: async (tenantId: string, planCode: string, cycle: BillingCycle): Promise<{ tenant: TenantSummary; invoice: Invoice }> =>
    (await apiClient.post(`/api/platform/tenants/${tenantId}/convert-pilot`, { planCode, cycle })).data,

  listInvoices: async (params: { tenantId?: string; status?: InvoiceStatus | '' } = {}): Promise<Invoice[]> =>
    (await apiClient.get<Invoice[]>('/api/platform/invoices', { params })).data,
  createInvoice: async (tenantId: string, payload: { seats?: number; poNumber?: string; note?: string } = {}): Promise<Invoice> =>
    (await apiClient.post<Invoice>(`/api/platform/tenants/${tenantId}/invoices`, payload)).data,
  getInvoice: async (id: string): Promise<Invoice> => (await apiClient.get<Invoice>(`/api/platform/invoices/${id}`)).data,
  issueInvoice: async (id: string): Promise<Invoice> => (await apiClient.post<Invoice>(`/api/platform/invoices/${id}/issue`)).data,
  payInvoice: async (id: string, payload: { method: string; reference: string; note: string }): Promise<Invoice> =>
    (await apiClient.post<Invoice>(`/api/platform/invoices/${id}/pay`, payload)).data,
  voidInvoice: async (id: string, reason: string): Promise<Invoice> => (await apiClient.post<Invoice>(`/api/platform/invoices/${id}/void`, { reason })).data,
};

/** A Municipal/City Admin's own subscription and invoices (read only). */
export const myBillingApi = {
  get: async (): Promise<TenantBilling> => (await apiClient.get<TenantBilling>('/api/billing')).data,
  getInvoice: async (id: string): Promise<Invoice> => (await apiClient.get<Invoice>(`/api/billing/invoices/${id}`)).data,
};
