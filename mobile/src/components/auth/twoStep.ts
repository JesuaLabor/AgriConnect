import type { AuthResponse } from '../../types/auth';

export type TwoStep =
  | { kind: 'challenge'; challengeToken: string }
  | { kind: 'enroll'; enrollmentToken: string };

/** The step a sign-in answer asks for, or null when it carries a session. */
export const nextStep = (res: AuthResponse): TwoStep | null => {
  if (res.mfaRequired && res.challengeToken) return { kind: 'challenge', challengeToken: res.challengeToken };
  if (res.enrollmentRequired && res.enrollmentToken) return { kind: 'enroll', enrollmentToken: res.enrollmentToken };
  return null;
};
