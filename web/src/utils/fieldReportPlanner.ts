// The Field Report hands the crop it found to the Rotation Planner through the browser tab's session storage (never the address bar).
const KEY = 'agri_rotation_previous_crop';

export const handToPlanner = (cropKey: string): void => {
  try {
    if (cropKey) sessionStorage.setItem(KEY, cropKey);
    else sessionStorage.removeItem(KEY);
  } catch {
    /* storage blocked: the planner simply opens empty */
  }
};

/** Read once: the planner clears it so a later visit does not start with an old crop. */
export const takeFromReport = (): string => {
  try {
    const v = sessionStorage.getItem(KEY) ?? '';
    sessionStorage.removeItem(KEY);
    return v;
  } catch {
    return '';
  }
};
