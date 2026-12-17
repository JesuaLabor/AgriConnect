import type { IconName } from '../Icon';
import type { RotationGoal, RotationLevels, RotationStep } from '../../types/rotation';

export const MAX_GOALS = 3;

export const GOALS: { key: RotationGoal; label: string; hint: string; icon: IconName }[] = [
  { key: 'save_water', label: 'Save water', hint: 'Crops that need less irrigation', icon: 'water' },
  { key: 'build_soil', label: 'Build the soil', hint: 'Beans and a mix of plant families', icon: 'seedling' },
  { key: 'lower_risk', label: 'Lower the risk', hint: 'Less weather and disease trouble', icon: 'shield' },
  { key: 'earn_more', label: 'Earn more', hint: 'Higher income potential', icon: 'money' },
  { key: 'save_labor', label: 'Save labor', hint: 'Less work for you and your helpers', icon: 'timer' },
];

export const MONTH_NAMES = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];

/** The name of a calendar month 1 to 12. */
export const monthName = (m: number): string => MONTH_NAMES[(((m - 1) % 12) + 12) % 12];

/** The month number 1 to 12 of a date. */
export const monthOf = (d: Date): number => d.getMonth() + 1;

/** Adds the goal, or removes it when it is already chosen. A fourth goal is ignored: the answer would blur. Order is importance. */
export function toggleGoal(goals: RotationGoal[], g: RotationGoal): RotationGoal[] {
  if (goals.includes(g)) return goals.filter((x) => x !== g);
  return goals.length >= MAX_GOALS ? goals : [...goals, g];
}

const ORDINALS = ['', '1st', '2nd', '3rd'];
/** "1st", "2nd", "3rd" for a chosen goal, or '' when it is not chosen. */
export const rankLabel = (goals: RotationGoal[], g: RotationGoal): string => ORDINALS[goals.indexOf(g) + 1] ?? '';

export const LEVEL_WORD = ['', 'Low', 'Medium', 'High'];
export const levelWord = (n: number): string => LEVEL_WORD[n] ?? '';

export interface LevelRow {
  key: keyof RotationLevels;
  label: string;
  value: number;
  word: string;
  /** true when a higher level is the better one (soil, income) */
  goodWhenHigh: boolean;
  /** true when this level is the favourable end (low water, high income...) */
  favourable: boolean;
}

/** The five levels in the order a farmer reads them, each with a plain word. */
export function levelRows(l: RotationLevels): LevelRow[] {
  const row = (key: keyof RotationLevels, label: string, goodWhenHigh: boolean): LevelRow => {
    const value = l[key];
    return { key, label, value, word: levelWord(value), goodWhenHigh, favourable: goodWhenHigh ? value === 3 : value === 1 };
  };
  return [row('waterUse', 'Water needed', false), row('soilHealth', 'Soil benefit', true), row('climateRisk', 'Weather and disease risk', false), row('labor', 'Work needed', false), row('income', 'Income potential', true)];
}

/** Which crop (index into steps) is in the ground in each of the 12 months of a plan, or -1 when the land rests. */
export function stripCells(steps: RotationStep[]): number[] {
  const cells = Array<number>(12).fill(-1);
  steps.forEach((s, i) => {
    for (let k = 0; k < s.months; k++) {
      const idx = s.startIdx + k;
      if (idx >= 0 && idx < 12) cells[idx] = i;
    }
  });
  return cells;
}

/** The year a month index of the plan falls in: the plan starts in startMonth of startYear and may run into the next year. */
export const yearOfIndex = (startYear: number, startMonth: number, idx: number): number => startYear + Math.floor((startMonth - 1 + idx) / 12);

/** "Plant June 2026, harvest September 2026". */
export function whenLabel(step: RotationStep, startYear: number, startMonth: number): string {
  const py = yearOfIndex(startYear, startMonth, step.startIdx);
  const hy = yearOfIndex(startYear, startMonth, step.startIdx + step.months - 1);
  return `Plant ${monthName(step.plantMonth)} ${py}, harvest ${monthName(step.harvestMonth)} ${hy}`;
}

export const monthsLabel = (n: number): string => `${n} ${n === 1 ? 'month' : 'months'}`;
