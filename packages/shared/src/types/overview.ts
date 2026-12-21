import type { FarmFunnel } from './farm';
export interface DayCount {
  date: string; // YYYY-MM-DD, Philippine calendar day
  count: number;
}

export interface TenantAdoption {
  tenantId: string;
  name: string;
  status: string;
  staff: number;
  seatLimit: number;
  activeStaff30d: number;
  prices7d: number;
  farms?: FarmFunnel;
  lastActivityAt?: string;
  quiet: boolean;
}

export interface PlatformOverview {
  generatedAt: string;
  tenants: { total: number; byStatus: Record<string, number>; trialsEndingSoon: number; noAdminYet: number; atSeatLimit: number };
  people: { staff: number; activeStaff30d: number; members: Record<string, number>; newMembers30d: number; activeMembers7d: number };
  prices: { perDay: DayCount[]; total30d: number; today: number };
  adoption: TenantAdoption[];
  queues: { cropRequests: number; pendingApprovals: number; unmatchedPriceNames: number; openReports: number };
  billing: { mrrCentavos: number; outstandingCentavos: number; overdueCentavos: number; overdueCount: number; pilots: number; paying: number; withoutPlan: number };
  jobs: { lastRunAt?: string; lastError?: string };
  ai: { tenantsEnabled: number; tokens30d: number };
  market: { listings30d: number; cropOrders30d: number; supplyOrders30d: number; messages30d: number };
}
