import { useEffect, useState } from 'react';
import { dayKey, todayDay, type Day } from './calendarUtils';

/** Today in the farmer's own calendar. It moves on by itself when the page stays open past midnight (checked every minute and when the tab is shown again). */
export function useToday(): Day {
  const [today, setToday] = useState<Day>(() => todayDay());
  useEffect(() => {
    const check = () => setToday((t) => { const n = todayDay(); return dayKey(n) === dayKey(t) ? t : n; }); // the same object while the day is the same
    const timer = setInterval(check, 60_000);
    document.addEventListener('visibilitychange', check);
    window.addEventListener('focus', check);
    return () => { clearInterval(timer); document.removeEventListener('visibilitychange', check); window.removeEventListener('focus', check); };
  }, []);
  return today;
}
