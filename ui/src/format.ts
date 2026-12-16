import { formatNumber, formatUnit } from '@prusa/connect-ui/i18n';

import type { Spool } from './api';

/** Gramm, wie die Sprache es schreibt: 9,8 g. */
export const grams = (g: number): string =>
  formatUnit(g, 'g', { maximumFractionDigits: 1 });

/** Geld in der Währung des Spooly-Kontos. Eine unbekannte Währung zeigt Zahl und Kürzel. */
export const money = (amount: number, currency: string | undefined): string => {
  try {
    return formatNumber(amount, { style: 'currency', currency: currency || 'EUR' });
  } catch {
    return `${formatNumber(amount, { maximumFractionDigits: 2 })} ${currency ?? ''}`.trim();
  }
};

export type Fill = 'ok' | 'low' | 'crit';

/** Der Füllstand, wie Spooly ihn nach den Warnschwellen des Kontos meldet. Fehlt er, hat die Spule genug. */
export const fillOf = (level: string | null | undefined): Fill =>
  level === 'low' || level === 'crit' ? level : 'ok';

/**
 * Für Spulen aus Materials, zu denen Spooly noch keinen Füllstand kennt: unter
 * 200 g knapp, unter 100 g fast leer.
 */
export const lowState = (rest: number | null | undefined): Fill => {
  if (rest === null || rest === undefined) return 'ok';
  if (rest < 100) return 'crit';

  return rest < 200 ? 'low' : 'ok';
};

/** "knapp" heißt low oder crit. */
export const isLowLevel = (level: string | null | undefined): boolean =>
  fillOf(level) !== 'ok';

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
