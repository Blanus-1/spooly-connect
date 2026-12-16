// Die Daten der Oberfläche: je Route ein Speicher, den mehrere Bildschirme
// teilen, und das Sammeln der Job-Anfragen für die Spalte "Spooly".
import type { ModuleHost } from '@prusa/connect-ui/slots';

import {
  type Account,
  type Card,
  type Job,
  type Maintenance,
  type MaterialsStock,
  type Placement,
  type Routes,
  routesOn,
  type SpoolList,
  type Status,
} from './api';

/** Eine Route, gelesen und im Speicher gehalten. */
export class Feed<T> {
  value = $state.raw<T | undefined>(undefined);
  fault = $state.raw<unknown>(undefined);

  readonly #read: (signal: AbortSignal) => Promise<T>;
  readonly #signal: AbortSignal;
  #turn = 0;
  #loadedAt = 0;
  #failedAt = 0;
  #running: Promise<void> | undefined;

  constructor(read: (signal: AbortSignal) => Promise<T>, signal: AbortSignal) {
    this.#read = read;
    this.#signal = signal;
  }

  /** Liest neu. Eine ältere Antwort, die später ankommt, gilt nicht mehr. */
  async load(): Promise<void> {
    const mine = ++this.#turn;
    try {
      const value = await this.#read(this.#signal);
      if (mine !== this.#turn) return;
      this.value = value;
      this.fault = undefined;
      this.#loadedAt = Date.now();
    } catch (thrown) {
      if (mine !== this.#turn || this.#signal.aborted) return;
      this.fault = thrown;
      this.#failedAt = Date.now();
    }
  }

  /**
   * Liest nur, wenn nichts da ist oder der Stand älter als ms ist. Für Flächen,
   * die mehrfach auf einer Seite stehen und nicht im Takt fragen dürfen
   * (Karte, Hinweise an der Druckerliste). Läuft schon ein Lesen, wartet es mit.
   */
  ensure(ms: number): Promise<void> {
    if (this.#running) return this.#running;
    const now = Date.now();
    if (this.value !== undefined && now - this.#loadedAt < ms) return Promise.resolve();
    // Nach einem Fehler nicht bei jeder Fläche sofort wieder fragen.
    if (this.value === undefined && this.#failedAt !== 0 && now - this.#failedAt < 5_000) {
      return Promise.resolve();
    }
    this.#running = this.load().finally(() => {
      this.#running = undefined;
    });

    return this.#running;
  }

  /** Liest jetzt und danach alle ms. Die Funktion, die zurückkommt, hört auf. */
  poll(ms: number): () => void {
    void this.load();
    const timer = setInterval(() => void this.load(), ms);

    return () => clearInterval(timer);
  }
}

/** So lange wartet die Spalte, um Anfragen zu bündeln, und so viele gehen in eine. */
const BUENDELN_MS = 60;
const JE_ANFRAGE = 100;

/** Die Zahlen der Spalte "Spooly", je Job-ID. Eine Zelle fragt, die Anfragen gehen gebündelt. */
export class Jobs {
  cells = $state.raw<Readonly<Record<string, Job>>>({});

  readonly #routes: Routes;
  readonly #signal: AbortSignal;
  readonly #asked = new Set<string>();
  #queue = new Set<string>();
  #timer: ReturnType<typeof setTimeout> | undefined;

  constructor(routes: Routes, signal: AbortSignal) {
    this.#routes = routes;
    this.#signal = signal;
    signal.addEventListener('abort', () => clearTimeout(this.#timer), {
      once: true,
    });
  }

  /** Merkt einen Job vor, wenn er noch nicht gefragt wurde. */
  want(id: string): void {
    if (this.#asked.has(id)) return;
    this.#asked.add(id);
    this.#enqueue(id);
  }

  /** Fragt einen Job noch einmal, etwa solange er läuft. */
  refresh(id: string): void {
    this.#enqueue(id);
  }

  #enqueue(id: string): void {
    this.#queue.add(id);
    this.#timer ??= setTimeout(() => void this.#flush(), BUENDELN_MS);
  }

  async #flush(): Promise<void> {
    this.#timer = undefined;
    const ids = [...this.#queue].slice(0, JE_ANFRAGE);
    for (const id of ids) this.#queue.delete(id);
    if (this.#queue.size > 0) this.#timer = setTimeout(() => void this.#flush(), BUENDELN_MS);
    if (ids.length === 0 || this.#signal.aborted) return;
    try {
      const { jobs } = await this.#routes.jobs(ids, this.#signal);
      this.cells = { ...this.cells, ...jobs };
    } catch {
      // Nicht erreichbar: die Zelle bleibt bei dem, was sie hat, und zeigt den Link nach Spooly.
      const leer: Record<string, Job> = {};
      for (const id of ids) leer[id] = this.cells[id] ?? { state: 'unknown' };
      this.cells = { ...this.cells, ...leer };
    }
  }
}

/** Wer in der Jobliste den Hinweis "Kosten mit Pro" zeigt: nur eine Zelle zugleich. */
export class ProHint {
  owner = $state<string | undefined>(undefined);
}

/** Alles, was die Bildschirme von Spooly wissen. */
export class Daten {
  readonly host: ModuleHost;
  readonly routes: Routes;
  readonly status: Feed<Status>;
  readonly placement: Feed<Placement>;
  readonly spools: Feed<SpoolList>;
  readonly account: Feed<Account>;
  readonly materials: Feed<MaterialsStock>;
  readonly card: Feed<Card>;
  readonly maintenance: Feed<Maintenance>;
  readonly jobs: Jobs;
  readonly proHint = new ProHint();
  /** Das Gratis-Limit, sobald Spooly es beim Anlegen einer Spule genannt hat. */
  limit = $state.raw<{ limit: number; current: number } | undefined>(undefined);

  constructor(host: ModuleHost) {
    this.host = host;
    this.routes = routesOn(host);
    const r = this.routes;
    this.status = new Feed((s) => r.status(s), host.signal);
    this.placement = new Feed((s) => r.slots(s), host.signal);
    this.spools = new Feed((s) => r.spools(s), host.signal);
    this.account = new Feed(() => r.account(), host.signal);
    this.materials = new Feed((s) => r.materials(s), host.signal);
    this.card = new Feed((s) => r.card(s), host.signal);
    this.maintenance = new Feed((s) => r.maintenance(s), host.signal);
    this.jobs = new Jobs(r, host.signal);
  }
}

let held: Daten | undefined;

/** Wird einmal von der Einrichtung aufgerufen. */
export const holdDaten = (host: ModuleHost): void => {
  if (host.signal.aborted) return;
  const daten = new Daten(host);
  held = daten;
  // Die Adresse von Spooly (spooly_url) steht im Status, die Links brauchen sie.
  void daten.status.load();
  host.signal.addEventListener(
    'abort',
    () => {
      if (held === daten) held = undefined;
    },
    { once: true },
  );
};

export const heldDaten = (): Daten => {
  if (!held) throw new Error('Spooly hat gezeichnet, bevor die Einrichtung lief');

  return held;
};
