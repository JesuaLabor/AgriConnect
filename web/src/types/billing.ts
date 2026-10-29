import type { TenantStatus } from './tenant';

export type BillingCycle = 'monthly' | 'annual';
export type InvoiceStatus = 'draft' | 'issued' | 'paid' | 'void';

export interface Plan {
  id: string;
  code: string;
  name: string;
  description?: string;
  appliesTo: 'any' | 'municipality' | 'city';
  monthlyCentavos: number;
  annualCentavos: number;
  seatsIncluded: number; // 0 = unlimited
  extraSeatMonthlyCentavos: number;
  annualMonths: number;
  pilot: boolean;
  /** Features this plan leaves out (empty = all). */
  disabledFeatures?: string[];
  active: boolean;
  sort: number;
}

export interface PlanPayload {
  code?: string;
  name?: string;
  description?: string;
  appliesTo?: Plan['appliesTo'];
  monthlyCentavos?: number;
  annualCentavos?: number;
  seatsIncluded?: number;
  extraSeatMonthlyCentavos?: number;
  annualMonths?: number;
  pilot?: boolean;
  aiAssistant?: boolean;
  active?: boolean;
  sort?: number;
}

export interface QuoteLine {
  code: 'base' | 'seats' | 'discount';
  description: string;
  quantity: number;
  unitCentavos: number;
  amountCentavos: number;
}

export interface Breakdown {
  planCode: string;
  planName: string;
  cycle: BillingCycle;
  seats: number;
  lines: QuoteLine[];
  subtotalCentavos: number;
  taxBps: number;
  taxCentavos: number;
  totalCentavos: number;
  pilot: boolean;
  monthlyEquivalentCentavos: number;
}

/** A tenant's billing arrangement; only the Platform Admin receives it (on the tenant summary). */
export interface Subscription {
  planCode?: string;
  billingCycle?: BillingCycle;
  currentPeriodEnd?: string;
  paymentTermsDays?: number;
  billingEmail?: string;
  priceOverrideCentavos?: number;
  discountPercent?: number;
  discountNote?: string;
  intendedPlanCode?: string;
}

export interface SubscriptionPayload {
  planCode?: string;
  billingCycle?: BillingCycle;
  billingEmail?: string;
  paymentTermsDays?: number;
  priceOverrideCentavos?: number;
  clearPriceOverride?: boolean;
  discountPercent?: number;
  discountNote?: string;
  intendedPlanCode?: string;
}

export interface InvoiceSeller {
  name: string;
  address?: string;
  tin?: string;
  paymentInstructions?: string;
}

export interface Invoice {
  id: string;
  number?: string;
  tenantId: string;
  tenantName: string;
  planCode: string;
  planName: string;
  cycle: BillingCycle;
  seats: number;
  periodStart: string;
  periodEnd: string;
  lines: QuoteLine[];
  subtotalCentavos: number;
  taxBps: number;
  taxCentavos: number;
  totalCentavos: number;
  currency: string;
  poNumber?: string;
  note?: string;
  status: InvoiceStatus;
  seller: InvoiceSeller;
  issuedAt?: string;
  dueAt?: string;
  paidAt?: string;
  payment?: { method: string; reference?: string; note?: string; recordedByName?: string };
  voidReason?: string;
  overdue: boolean;
}

export interface TenantBilling {
  planCode: string;
  planName: string;
  pilot: boolean;
  billingCycle?: BillingCycle;
  status: TenantStatus;
  seatsUsed: number;
  seatLimit: number;
  currentPeriodEnd?: string;
  trialEndsAt?: string;
  quote?: Breakdown;
  quoteIsPilotPreview: boolean;
  invoices: Invoice[];
  seller: InvoiceSeller;
}

export interface BillingSettings {
  pricesConfirmed: boolean;
  vatBps: number;
  seller: InvoiceSeller;
}
