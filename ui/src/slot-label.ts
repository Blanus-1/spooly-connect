import type { PrinterSlots } from './api';

/** Ein Kopf pro Platz (Ein-Kopf-Drucker, XL), sonst Plätze eines Zuführers (MMU3, INDX). */
export const hasHeads = (p: PrinterSlots): boolean =>
  p.slots.length === 1 || /XL/i.test(p.model ?? '');

export const slotLabel = (
  t: (key: string, params?: Record<string, string | number>) => string,
  p: PrinterSlots,
  nr: number,
): string => t(hasHeads(p) ? 'slot.head' : 'slot.slot', { n: nr });
