// Die Routen des Prozesses von Spooly, über den Client, den Connect dem Bündel
// gibt. Die Oberfläche spricht nur mit diesen Routen und nie mit spooly.eu.
import type { Method, OperationRequest } from '@prusa/connect';
import type { ModuleHost } from '@prusa/connect-ui/slots';

export type PairState = 'unpaired' | 'waiting' | 'paired' | 'reconnect';

export interface PrinterStatus {
  name: string;
  online: boolean;
  state: 'ok' | 'pending' | 'cloud_active';
  notice?: string;
  last_contact?: number;
}

export interface Status {
  state: PairState;
  code?: string;
  code_url?: string;
  code_until?: number;
  code_error?: 'denied' | 'expired' | 'failed' | 'unreachable';
  spooly_url: string;
  printers: PrinterStatus[];
  buffer: number;
  last_contact?: number;
}

export interface Spool {
  id: string;
  number: number | null;
  title: string;
  material?: string;
  brand?: string;
  color?: string;
  color_name?: string;
  finish?: string;
  remaining_g: number | null;
  full_g: number | null;
  location?: string;
}

export interface SpoolList {
  spools: Spool[];
  /** Ids der Spulen der letzten Drucke, neueste zuerst. */
  recent: string[];
}

export interface SlotSpool {
  id: string;
  number: number | null;
  title: string;
  material?: string;
  color?: string;
}

export interface Slot {
  nr: number;
  present: boolean;
  material?: string;
  color?: string;
  nfc: boolean;
  active: boolean;
  slot_id?: string;
  spool: SlotSpool | null;
}

export interface PrintNow {
  file: string;
  progress: number;
  remain_minutes: number;
  active?: number;
  grams?: number;
}

export interface PrinterSlots {
  device_id: string;
  key: string;
  name: string;
  model?: string;
  firmware?: string;
  online: boolean;
  state: string;
  measured: boolean;
  linked: boolean;
  slots: Slot[];
  print?: PrintNow;
}

export type SpoolyReach =
  | 'ok'
  | 'unpaired'
  | 'waiting'
  | 'reconnect'
  | 'not_enabled'
  | 'unreachable';

export interface Placement {
  spooly: SpoolyReach;
  printers: PrinterSlots[];
}

export interface JobSpool {
  id?: string;
  number: number | null;
  title: string;
  color?: string;
  grams: number;
}

export interface Job {
  state: 'measured' | 'estimated' | 'running' | 'open' | 'unknown';
  grams?: number;
  spools?: JobSpool[];
}

export interface Account {
  email_hint: string;
  plan: 'free' | 'trial' | 'pro';
}

export interface MaterialsSpool {
  materials_id: string;
  material: string;
  brand: string;
  name: string;
  color: string | null;
  full_g: number | null;
  remaining_g: number;
  location: string | null;
  tag_uid: string | null;
  printer_key: string | null;
  platz: number | null;
}

export interface MaterialsStock {
  available: boolean;
  truncated?: boolean;
  spools: MaterialsSpool[];
}

export interface TakeoverRow {
  materials_id: string;
  status: 'neu' | 'schon_da' | 'ueber_limit';
  spool_id: string | null;
}

export interface Takeover {
  found: number;
  new: number;
  existing: number;
  fit: number;
  limit: number | null;
  pro: boolean;
  created: number;
  assigned: number;
  truncated?: boolean;
  spools: TakeoverRow[];
}

export interface TakeoverRequest {
  dry_run: boolean;
  only_fitting: boolean;
  ids?: string[];
}

/** Die Routen, gebunden an den Client des Hosts. */
export const routesOn = (host: ModuleHost) => {
  const call = <T>(
    method: Method,
    path: string,
    request: OperationRequest = {},
    signal?: AbortSignal,
  ): Promise<T> =>
    host.client.transport.call<T>(
      {
        id: `${method} ${path}`,
        method,
        path: `/api/v1/modules/${host.namespace}${path}`,
        ...(request.body === undefined ? {} : { body: 'application/json' }),
        response: 'json',
        anonymous: false,
      },
      request,
      signal,
    );

  return {
    status: (signal?: AbortSignal) => call<Status>('GET', '/status', {}, signal),
    pair: () => call<Status>('POST', '/koppeln'),
    disconnect: () => call<Status>('POST', '/trennen'),
    account: () => call<Account>('GET', '/konto'),
    spools: (signal?: AbortSignal) =>
      call<SpoolList>('GET', '/spulen', {}, signal),
    slots: (signal?: AbortSignal) =>
      call<Placement>('GET', '/plaetze', {}, signal),
    assign: (slotId: string, spoolId: string, confirmColor = false) =>
      call<{ ok: true }>('POST', '/plaetze/setzen', {
        body: { slot_id: slotId, spool_id: spoolId, confirm_color: confirmColor },
      }),
    empty: (slotId: string) =>
      call<{ ok: true }>('POST', '/plaetze/leeren', {
        body: { slot_id: slotId },
      }),
    jobs: (ids: string[], signal?: AbortSignal) =>
      call<{ jobs: Record<string, Job> }>(
        'GET',
        '/jobs',
        { query: { ids } },
        signal,
      ),
    materials: (signal?: AbortSignal) =>
      call<MaterialsStock>('GET', '/materials', {}, signal),
    takeover: (body: TakeoverRequest) =>
      call<Takeover>('POST', '/uebernahme', { body }),
  };
};

export type Routes = ReturnType<typeof routesOn>;
