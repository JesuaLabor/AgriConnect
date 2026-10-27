export type AuditOutcome = 'success' | 'denied' | 'failed';

export interface AuditEntry {
  id: string;
  timestamp: string;
  actorId?: string;
  actorName: string;
  actorRole: string;
  action: string;
  targetType?: string;
  targetId?: string;
  targetLabel?: string;
  region?: string;
  province?: string;
  municipality?: string;
  changes?: Record<string, [string, string]>;
  note?: string;
  outcome: AuditOutcome;
  ip?: string;
  userAgent?: string;
  requestId?: string;
}

export interface AuditPage {
  items: AuditEntry[];
  nextCursor: string;
}

export interface AuditQuery {
  action?: string;
  actorId?: string;
  role?: string;
  outcome?: string;
  from?: string;
  to?: string;
  q?: string;
  municipality?: string;
  limit?: number;
  cursor?: string;
}
