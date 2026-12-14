// Das Host-Objekt, das Connect dem Bündel gibt. Ein Modul-Halter statt Svelte-
// Kontext, weil die Einrichtung läuft, bevor eine Komponente gezeichnet wird.
import type { ModuleHost } from '@prusa/connect-ui/slots';

let held: ModuleHost | undefined;

/** Wird einmal von der Einrichtung aufgerufen. Geht die Person, ist der Host weg. */
export const holdHost = (host: ModuleHost): void => {
  if (host.signal.aborted) return;
  held = host;
  host.signal.addEventListener(
    'abort',
    () => {
      if (held === host) held = undefined;
    },
    { once: true },
  );
};

/** Der Host, den eine Komponente liest. */
export const heldHost = (): ModuleHost => {
  if (!held) {
    throw new Error('Spooly hat gezeichnet, bevor die Einrichtung lief');
  }

  return held;
};
