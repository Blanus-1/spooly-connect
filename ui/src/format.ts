import { formatUnit } from '@prusa/connect-ui/i18n';

import type { Spool } from './api';

/** Gramm, wie die Sprache es schreibt: 9,8 g. */
export const grams = (g: number): string =>
  formatUnit(g, 'g', { maximumFractionDigits: 1 });

/** Ab hier gilt eine Spule als knapp, und ab hier als fast leer. */
const KNAPP_G = 200;
const FAST_LEER_G = 100;

export const isLow = (rest: number | null | undefined): boolean =>
  rest !== null && rest !== undefined && rest < KNAPP_G;

export const lowState = (
  rest: number | null | undefined,
): 'ok' | 'low' | 'crit' => {
  if (rest === null || rest === undefined) return 'ok';
  if (rest < FAST_LEER_G) return 'crit';

  return rest < KNAPP_G ? 'low' : 'ok';
};

/** Wie voll die Spule ist, in Prozent für den Ring. */
export const fillPercent = (s: Pick<Spool, 'remaining_g' | 'full_g'>): number =>
  s.remaining_g !== null && s.full_g ? (s.remaining_g / s.full_g) * 100 : 100;

/** Das Suchwort gegen #ID, Name, Material, Marke, Farbe und Lagerort. */
export const matches = (s: Spool, query: string): boolean => {
  const q = query.trim().toLowerCase().replace(/^#/, '');
  if (q === '') return true;
  const haystack = [
    s.number === null ? '' : String(s.number),
    s.title,
    s.material ?? '',
    s.brand ?? '',
    s.color ?? '',
    s.color_name ?? '',
    s.location ?? '',
  ]
    .join(' ')
    .toLowerCase();

  return haystack.includes(q);
};
