import type { PrinterSlots, Slot } from './api';
import { isLowLevel } from './format';

/** Die Plätze eines Druckers, in denen eine knappe Spule steckt (low oder crit). */
export const lowSlots = (printer: PrinterSlots | undefined): Slot[] =>
  (printer?.slots ?? []).filter((s) => s.spool !== null && isLowLevel(s.spool.fill_level));
