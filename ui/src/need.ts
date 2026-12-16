// "Reicht die Spule?": der Bedarf je Werkzeug aus der Datei gegen den Rest der
// Spule im Platz. Nur eine Warnung, der Druck lässt sich trotzdem starten.
import type { PrinterSlots } from './api';

/** Ein Werkzeug der Datei: T-Index ab 0, Gramm und Material laut Slicer. */
export interface Need {
  index: number;
  grams: number;
  material?: string | undefined;
}

export type Verdict =
  /** Der Rest reicht und es bleibt genug übrig. */
  | { kind: 'fits' }
  /** Es reicht, aber danach bleibt weniger als max(10 % des Bedarfs, 20 g). */
  | { kind: 'tight'; left: number }
  /** Der Rest ist kleiner als der Bedarf. */
  | { kind: 'short'; missing: number }
  /** Der Platz ist leer. */
  | { kind: 'empty' }
  /** Im Platz steckt etwas, aber keine Spule aus Spooly, der Rest ist unbekannt. */
  | { kind: 'foreign' }
  /** Den Platz gibt es an diesem Drucker nicht. */
  | { kind: 'absent' };

export interface Check {
  need: Need;
  nr: number;
  verdict: Verdict;
}

/** Wie wenig nach dem Druck übrig sein darf, bevor es "knapp" heißt. */
export const tightLimit = (need: number): number => Math.max(need * 0.1, 20);

/** Prüft ein Werkzeug gegen einen Platz. Der Rest kommt aus Spooly. */
export const verdictFor = (need: number, rest: number): Verdict => {
  if (rest < need) return { kind: 'short', missing: need - rest };
  const left = rest - need;

  return left < tightLimit(need) ? { kind: 'tight', left } : { kind: 'fits' };
};

/** T-Index n liegt im Platz n + 1. */
export const checkPrinter = (printer: PrinterSlots, needs: readonly Need[]): Check[] =>
  needs.map((need) => {
    const nr = need.index + 1;
    const slot = printer.slots.find((s) => s.nr === nr);
    if (!slot) return { need, nr, verdict: { kind: 'absent' } };
    const rest = slot.spool?.remaining_g;
    if (slot.spool && rest !== undefined && rest !== null) {
      return { need, nr, verdict: verdictFor(need.grams, rest) };
    }
    if (slot.spool || slot.present) return { need, nr, verdict: { kind: 'foreign' } };

    return { need, nr, verdict: { kind: 'empty' } };
  });

/** Was die Datei braucht: alle Werkzeuge mit Gramm, die der Slicer als benutzt kennt. */
export const needsOf = (
  filaments:
    | readonly {
        index: number;
        filament_g?: number | undefined;
        material?: string | undefined;
        used?: boolean | undefined;
      }[]
    | null
    | undefined,
): Need[] =>
  (filaments ?? [])
    .filter((f) => f.used !== false && (f.filament_g ?? 0) > 0)
    .map((f) => ({ index: f.index, grams: f.filament_g ?? 0, material: f.material }));
