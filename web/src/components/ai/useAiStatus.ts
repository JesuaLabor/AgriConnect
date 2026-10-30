import { useCallback, useEffect, useState } from 'react';
import { aiApi } from '../../api/ai';
import type { AiStatus } from '../../types/ai';

export const AI_STATUS_CHANGED = 'ai-status-changed';

/** Whether the signed-in person may see the assistant (the server decides: the admin, staff who were allowed, members of a role the admin switched on). */
export const useAiStatus = (role?: string): AiStatus => {
  const [status, setStatus] = useState<AiStatus>({ available: false, supportsTools: false });
  const load = useCallback(() => {
    if (!['super_admin', 'tenant_admin', 'lgu_staff', 'farmer', 'buyer', 'supplier'].includes(role ?? '')) return;
    aiApi.status().then(setStatus).catch(() => setStatus({ available: false, supportsTools: false }));
  }, [role]);
  useEffect(() => {
    load();
    window.addEventListener(AI_STATUS_CHANGED, load);
    return () => window.removeEventListener(AI_STATUS_CHANGED, load);
  }, [load]);
  return status;
};
