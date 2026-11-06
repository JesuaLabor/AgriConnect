export type AuditOutcome = 'success' | 'denied' | 'failed';

export interface AuditEntry {
  id: string;
  timestamp: string;
  actorId?: string;
  actorName: string;
  actorRole: string;
  actorPosition?: string; // job title when the event happened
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
  /** How many days entries are kept before they expire; 0 means forever. */
  retentionDays?: number;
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
  tenantId?: string; // Platform Admin only: a tenant ID, or "none" for platform-level entries
  limit?: number;
  cursor?: string;
}
