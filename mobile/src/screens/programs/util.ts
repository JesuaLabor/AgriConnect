import type { ApplicationStatus, GovernmentProgram, ProgramApplication } from '../../types/program';

/** A deadline the server really set (a list program or an unset date is stored empty or as year 1). */
export const deadlineOf = (p: GovernmentProgram): Date | null => {
  if (!p.deadline || p.type === 'beneficiary_list') return null;
  const d = new Date(p.deadline);
  return Number.isNaN(d.getTime()) || d.getFullYear() < 1971 ? null : d;
};

export const isPast = (p: GovernmentProgram, now = Date.now()): boolean => {
  const d = deadlineOf(p);
  return d !== null && d.getTime() < now;
};

export const isOpen = (p: GovernmentProgram, now = Date.now()): boolean => p.status === 'open' && !isPast(p, now);

export const closingSoon = (p: GovernmentProgram, now = Date.now()): boolean => {
  const d = deadlineOf(p);
  if (!isOpen(p, now) || !d) return false;
  const days = (d.getTime() - now) / 86_400_000;
  return days >= 0 && days <= 14;
};

/** Own municipality, or a program with no place (open to every municipality), by PSGC code. */
export const forMyTown = (p: GovernmentProgram, myCode?: string): boolean => !p.municipalityCode || p.municipalityCode === myCode;

export const deadlineLine = (p: GovernmentProgram): string => {
  const d = deadlineOf(p);
  return d ? `Deadline: ${d.toLocaleDateString('en-PH', { month: 'long', day: 'numeric', year: 'numeric' })}` : '';
};

export const tone = (s: ApplicationStatus): 'good' | 'warn' | 'bad' | 'info' => ({ submitted: 'info', under_review: 'warn', approved: 'good', rejected: 'bad' } as const)[s];
export const statusIcon = (s: ApplicationStatus) => ({ submitted: 'list', under_review: 'pending', approved: 'approved', rejected: 'rejected' } as const)[s];

export const newestFirst = (a: ProgramApplication[]): ProgramApplication[] => [...a].sort((x, y) => (y.submittedAt || y.createdAt).localeCompare(x.submittedAt || x.createdAt));

/** What is kept on the phone: a private card address is a signed link and the RSBSA number is an ID number; neither is saved. */
export const slimApplications = (a: ProgramApplication[]): ProgramApplication[] =>
  a.map((x) => ({ ...x, rsbsaNumber: '', submittedDocs: (x.submittedDocs ?? []).filter((d) => !d.startsWith('/api/files/')) }));

export const isCardLink = (d: string): boolean => d.startsWith('/api/files/');
