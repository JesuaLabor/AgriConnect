import { useEffect } from 'react';
import { useAuth } from '../contexts/AuthContext';
import { apiClient, getAccessToken, refreshSession } from '../api';
import { startServerEvents } from '../utils/serverEvents';

/** Keeps one event stream open while somebody is signed in (renders nothing). */
export const EventStreamHost: React.FC = () => {
  const { user } = useAuth();
  const id = user?.id;
  useEffect(() => {
    if (!id) return undefined;
    return startServerEvents({ base: apiClient.defaults.baseURL ?? '', getToken: getAccessToken, refresh: refreshSession });
  }, [id]);
  return null;
};
