import type { Daten } from './daten.svelte';

/** Die Adresse einer Seite in Spooly, auf dem Server, mit dem das Modul spricht. */
export const spoolyHref = (daten: Daten, pfad: string): string =>
  `${daten.status.value?.spooly_url ?? 'https://spooly.eu'}${pfad}`;
