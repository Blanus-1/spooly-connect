<!--
  "Spule wählen" für einen Platz: oben die Spule, die jetzt drinsteckt, dann
  Suche über #ID, Name, Material und Farbe, darunter zuletzt genutzte,
  passende zum Material am Drucker und alle. Ganz unten legt "Neue Spule
  anlegen" eine Spule an und setzt sie gleich ein. Auch während eines Drucks.
-->
<script lang="ts">
  import { ApiError } from '@prusa/connect';
  import { describeFault } from '@prusa/connect-ui/i18n';
  import {
    Alert,
    AlertDescription,
    Button,
    DIALOG_BODY,
    DIALOG_SCROLLS,
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
    FaultAlert,
    Input,
    Label,
    ListingSearch,
    SwatchPicker,
  } from '@prusa/connect-ui/primitives';

  import type { NewSpoolResult, PrinterSlots, Slot, Spool } from './api';
  import { heldDaten } from './daten.svelte';
  import { grams, isLowLevel, matches } from './format';
  import { heldHost } from './host';
  import ExtLink from './ext-link.svelte';
  import Icon from './icon.svelte';
  import { OWN_MODULE } from './own-module';
  import { slotLabel } from './slot-label';
  import { spoolyHref } from './spooly-link';
  import SpoolActions from './spool-actions.svelte';
  import SpoolMark from './spool-mark.svelte';
  import SpoolRow from './spool-row.svelte';

  let {
    printer,
    slot,
    onclose,
    onpick,
    oncreated,
  }: {
    printer: PrinterSlots;
    slot: Slot | undefined;
    onclose: () => void;
    /** Eine Spule, oder null für "Keine Spule". */
    onpick: (spool: Spool | null) => void;
    /** Eine neue Spule ist angelegt und, wenn es klappte, eingesetzt. */
    oncreated: (result: NewSpoolResult) => void;
  } = $props();

  const t = heldHost().t;
  const daten = heldDaten();
  let query = $state('');
  let view = $state<'list' | 'new'>('list');

  // Die zehn Farbfelder. Der Drucker meldet ohne NFC-Tag nur das Material, nie die Farbe.
  const COLORS = [
    { key: 'black', hex: '#1C1C1C' },
    { key: 'white', hex: '#F4F4F0' },
    { key: 'grey', hex: '#8A8A88' },
    { key: 'red', hex: '#C0172F' },
    { key: 'orange', hex: '#F07A1F' },
    { key: 'yellow', hex: '#F4C20D' },
    { key: 'green', hex: '#2E6B3A' },
    { key: 'blue', hex: '#2A7BD0' },
    { key: 'purple', hex: '#4B2C5E' },
    { key: 'natural', hex: '#E6E1D3' },
  ] as const;

  let name = $state('');
  let material = $state('');
  let color = $state<string | undefined>(undefined);
  let rest = $state('');
  let busy = $state(false);
  let fault = $state.raw<unknown>(undefined);

  const swatches = $derived(
    COLORS.map((c) => ({ key: c.key, hex: c.hex, label: t(`swatch.${c.key}`) })),
  );
  const restValue = $derived(Number(rest.replace(',', '.')));
  const restOk = $derived(rest.trim() !== '' && restValue > 0 && restValue <= 5000);
  const canCreate = $derived(restOk && color !== undefined && material.trim() !== '');

  const spools = $derived(daten.spools.value?.spools ?? []);
  const byId = $derived(new Map(spools.map((s) => [s.id, s])));
  const full = $derived(daten.limit);

  // Welche Spule gerade in welchem Platz steckt, über alle Drucker.
  const stuck = $derived.by(() => {
    const out = new Map<string, string>();
    for (const p of daten.placement.value?.printers ?? []) {
      for (const s of p.slots) {
        if (s.spool) out.set(s.spool.id, `${p.name}, ${slotLabel(t, p, s.nr)}`);
      }
    }

    return out;
  });

  const current = $derived(slot?.spool ? (byId.get(slot.spool.id) ?? undefined) : undefined);
  const wanted = $derived((slot?.material ?? '').toLowerCase());
  const recent = $derived(
    (daten.spools.value?.recent ?? []).flatMap((id) => byId.get(id) ?? []),
  );
  const fitting = $derived(
    wanted === ''
      ? []
      : spools.filter(
          (s) =>
            (s.material ?? '').toLowerCase() === wanted &&
            !recent.includes(s) &&
            (s.remaining_g ?? 1) > 0 &&
            !stuck.has(s.id),
        ),
  );
  const others = $derived(
    spools
      .filter((s) => !recent.includes(s) && !fitting.includes(s))
      .toSorted((a, b) => (b.number ?? 0) - (a.number ?? 0)),
  );
  const hits = $derived(spools.filter((s) => matches(s, query)));

  const meta = (s: Spool): string => {
    const where = stuck.get(s.id);
    const place = where && s.id !== slot?.spool?.id ? t('choose.stuckIn', { where }) : s.location;

    return [s.material, s.brand, place].filter(Boolean).join(' · ');
  };

  const sections = $derived([
    { key: 'recent', title: t('choose.recent'), items: recent },
    {
      key: 'fitting',
      title: t('choose.fitting', { material: slot?.material ?? '' }),
      items: fitting,
    },
    { key: 'all', title: t('choose.all'), items: others },
  ]);

  const openNew = (): void => {
    material = slot?.material ?? '';
    name = '';
    color = undefined;
    rest = '';
    fault = undefined;
    view = 'new';
  };

  const reset = (): void => {
    query = '';
    view = 'list';
    fault = undefined;
    busy = false;
  };

  const create = async (): Promise<void> => {
    const hex = COLORS.find((c) => c.key === color)?.hex;
    if (!slot?.slot_id || !hex || !canCreate || busy) return;
    busy = true;
    fault = undefined;
    try {
      const result = await daten.routes.createSpool({
        slot_id: slot.slot_id,
        name: name.trim(),
        material: material.trim(),
        color: hex,
        remaining_g: restValue,
      });
      await Promise.all([daten.placement.load(), daten.spools.load()]);
      daten.limit = undefined;
      reset();
      oncreated(result);
    } catch (thrown) {
      if (thrown instanceof ApiError && thrown.code === 'FILAMENT_LIMIT_REACHED') {
        const limit = Number(thrown.params['limit']);
        const current = Number(thrown.params['current']);
        daten.limit = { limit, current: Number.isFinite(current) ? current : limit };
        view = 'list';
      } else {
        fault = thrown;
      }
      busy = false;
    }
  };
</script>

{#snippet limitRow()}
  <div class="flex items-center gap-3 border-t border-border px-2 py-2.5">
    <Icon name="plus" class="size-5 text-muted-foreground" />
    <span class="flex min-w-0 flex-1 flex-col gap-0.5">
      <span class="text-sm font-medium text-muted-foreground">{t('choose.new')}</span>
      <span class="flex flex-wrap items-center gap-x-3 text-xs">
        <span class="font-semibold text-warning-text dark:text-warning">
          {t('choose.limit', { current: full?.current ?? 0, limit: full?.limit ?? 0 })}
        </span>
        <ExtLink href={spoolyHref(daten, '/pricing')}>{t('choose.withPro')}</ExtLink>
      </span>
    </span>
  </div>
{/snippet}

<Dialog
  open={slot !== undefined}
  onOpenChange={(open: boolean) => {
    if (!open) {
      reset();
      onclose();
    }
  }}
>
  <DialogContent data-module={OWN_MODULE} size="md" class={DIALOG_SCROLLS}>
    {#if view === 'new'}
      <DialogHeader>
        <div class="flex items-start gap-2">
          <Button
            variant="ghost"
            size="icon-md"
            label={t('common.back')}
            onclick={() => (view = 'list')}
          >
            <Icon name="back" class="size-4.5" />
          </Button>
          <div class="flex min-w-0 flex-1 flex-col gap-1">
            <DialogTitle>{t('new.title', { slot: slot ? slotLabel(t, printer, slot.nr) : '' })}</DialogTitle>
            <DialogDescription>{t('new.subtitle', { printer: printer.name })}</DialogDescription>
          </div>
        </div>
      </DialogHeader>

      <div class={[DIALOG_BODY, 'flex flex-col gap-4']}>
        {#if fault}
          <FaultAlert fault={describeFault(fault)} />
        {/if}

        <div class="flex flex-col gap-1.5">
          <Label for="spooly-new-name">{t('new.name')}</Label>
          <Input
            id="spooly-new-name"
            value={name}
            oninput={(e: Event) => (name = (e.currentTarget as HTMLInputElement).value)}
            placeholder={t('new.namePlaceholder', { material: material || 'PLA' })}
            maxlength={80}
            autocomplete="off"
          />
          <span class="text-xs text-muted-foreground">{t('new.nameHint')}</span>
        </div>

        <div class="flex flex-col gap-1.5">
          <Label for="spooly-new-material">{t('new.material')}</Label>
          <Input
            id="spooly-new-material"
            value={material}
            oninput={(e: Event) => (material = (e.currentTarget as HTMLInputElement).value)}
            maxlength={40}
            autocomplete="off"
          />
          <span class="text-xs text-muted-foreground">
            {slot?.material ? t('new.materialFromPrinter') : t('new.materialUnknown')}
          </span>
        </div>

        <div class="flex flex-col gap-1.5">
          <span class="text-sm">{t('new.color')}</span>
          <SwatchPicker
            {swatches}
            value={color}
            onPick={(key: string | undefined) => (color = key)}
            label={t('new.color')}
            size="md"
            class="gap-2.5 **:data-[slot=swatch]:size-9 pointer-coarse:**:data-[slot=swatch]:size-11"
          />
          <span class="text-xs text-muted-foreground">
            {color ? t(`swatch.${color}`) : t('new.colorHint')}
          </span>
        </div>

        <div class="flex flex-col gap-1.5">
          <Label for="spooly-new-rest">{t('new.rest')}</Label>
          <div class="flex max-w-48 items-center gap-2">
            <Input
              id="spooly-new-rest"
              value={rest}
              oninput={(e: Event) => (rest = (e.currentTarget as HTMLInputElement).value)}
              inputmode="decimal"
              autocomplete="off"
              aria-invalid={rest.trim() !== '' && !restOk}
            />
            <span class="text-sm">g</span>
          </div>
          <span
            class={[
              'text-xs',
              rest.trim() !== '' && !restOk
                ? 'font-semibold text-destructive-text'
                : 'text-muted-foreground',
            ]}
          >
            {rest.trim() !== '' && !restOk ? t('new.restInvalid') : t('new.restHint')}
          </span>
        </div>
      </div>

      <DialogFooter>
        <Button variant="secondary" onclick={() => (view = 'list')}>{t('common.back')}</Button>
        <Button onclick={() => void create()} disabled={!canCreate} pending={busy}>
          {t('new.create')}
        </Button>
      </DialogFooter>
    {:else}
      <DialogHeader>
        <DialogTitle>{t('choose.title', { slot: slot ? slotLabel(t, printer, slot.nr) : '' })}</DialogTitle>
        <DialogDescription>
          {printer.name} · {slot?.material
            ? t('choose.reports', { material: slot.material })
            : t('choose.reportsNothing')}
        </DialogDescription>
      </DialogHeader>

      <div class={[DIALOG_BODY, 'flex flex-col gap-3']}>
        {#if slot?.active && printer.print}
          <Alert variant="info">
            <Icon name="info" />
            <AlertDescription>
              {t('choose.printing', { grams: grams(printer.print.grams ?? 0) })}
            </AlertDescription>
          </Alert>
        {/if}

        {#if slot?.spool}
          <div class="flex items-center gap-3 rounded-sm bg-surface px-3 py-2.5">
            <SpoolMark
              color={slot.spool.color}
              percent={current && current.full_g && current.remaining_g !== null
                ? (current.remaining_g / current.full_g) * 100
                : 100}
              size={28}
              low={slot.spool.fill_level ?? 'ok'}
              finish={current?.finish ?? ''}
            />
            <span class="flex min-w-0 flex-1 flex-col gap-0.5">
              <span class="text-xs text-muted-foreground">
                {t('choose.current', { slot: slotLabel(t, printer, slot.nr) })}
              </span>
              <span class="text-sm leading-snug font-medium wrap-anywhere">
                {#if slot.spool.number !== null}<span
                    class="font-semibold text-spool-id tabular-nums">#{slot.spool.number}</span
                  >{' '}{/if}{slot.spool.title}
              </span>
              <SpoolActions
                always
                spool={{
                  id: slot.spool.id,
                  fill_level: slot.spool.fill_level,
                  label_printed: current?.label_printed,
                }}
              />
            </span>
            {#if (slot.spool.remaining_g ?? current?.remaining_g) != null}
              <span class="flex shrink-0 flex-col items-end text-end">
                <span class="text-base font-medium whitespace-nowrap tabular-nums">
                  {grams((slot.spool.remaining_g ?? current?.remaining_g) as number)}
                </span>
                {#if isLowLevel(slot.spool.fill_level)}
                  <span class="text-xs font-semibold text-warning-text dark:text-warning"
                    >{t('spool.low')}</span
                  >
                {/if}
              </span>
            {/if}
          </div>
        {/if}

        <ListingSearch
          label={t('choose.search')}
          placeholder={t('choose.searchPlaceholder')}
          value={query}
          onValue={(value: string) => (query = value)}
        />

        {#if daten.spools.value === undefined}
          <p class="py-6 text-center text-sm text-muted-foreground">{t('common.loading')}</p>
        {:else if query.trim() !== ''}
          {#if hits.length === 0}
            <p class="py-6 text-center text-sm text-muted-foreground">{t('choose.none')}</p>
          {:else}
            <p class="mt-2 text-xs font-semibold text-muted-foreground">
              {t('choose.hits', { count: hits.length })}
            </p>
            <div>
              {#each hits as s (s.id)}
                <SpoolRow
                  spool={s}
                  meta={meta(s)}
                  selected={s.id === slot?.spool?.id}
                  onclick={() => onpick(s)}
                />
              {/each}
            </div>
          {/if}
        {:else}
          {#each sections as section (section.key)}
            {#if section.items.length > 0}
              <p class="mt-2 text-xs font-semibold text-muted-foreground">{section.title}</p>
              <div>
                {#each section.items as s (s.id)}
                  <SpoolRow
                    spool={s}
                    meta={meta(s)}
                    selected={s.id === slot?.spool?.id}
                    onclick={() => onpick(s)}
                  />
                {/each}
              </div>
            {/if}
          {/each}
          <button
            type="button"
            class="flex w-full cursor-pointer items-center gap-3 border-t border-border px-2 py-2.5 text-start text-sm font-medium outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring pointer-coarse:min-h-touch-target"
            onclick={() => onpick(null)}
          >
            <SpoolMark empty size={32} />
            {t('choose.noSpool')}
          </button>
        {/if}

        {#if query.trim() === '' || hits.length === 0}
          {#if full}
            {@render limitRow()}
          {:else if slot?.slot_id}
            <button
              type="button"
              class="flex w-full cursor-pointer items-center gap-3 border-t border-border px-2 py-2.5 text-start outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring pointer-coarse:min-h-touch-target"
              onclick={openNew}
            >
              <Icon name="plus" class="size-5" />
              <span class="flex min-w-0 flex-1 flex-col gap-0.5">
                <span class="text-sm font-medium">{t('choose.new')}</span>
                <span class="text-xs text-muted-foreground">
                  {slot.material
                    ? t('choose.newFromPrinter', { material: slot.material })
                    : t('choose.newBlank')}
                </span>
              </span>
            </button>
          {:else}
            <div class="px-2">
              <ExtLink href={spoolyHref(daten, '/inventory')}>{t('choose.create')}</ExtLink>
            </div>
          {/if}
        {/if}
      </div>

      <DialogFooter>
        <Button variant="secondary" onclick={onclose}>{t('common.cancel')}</Button>
      </DialogFooter>
    {/if}
  </DialogContent>
</Dialog>
