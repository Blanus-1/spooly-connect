<!--
  "Spule wählen" für einen Platz: Suche über #ID, Name, Material und Farbe,
  darunter zuletzt genutzte, passende zum Material am Drucker und alle. Auch
  während eines Drucks.
-->
<script lang="ts">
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
    ListingSearch,
  } from '@prusa/connect-ui/primitives';

  import type { PrinterSlots, Slot, Spool } from './api';
  import { heldDaten } from './daten.svelte';
  import { grams, matches } from './format';
  import { heldHost } from './host';
  import ExtLink from './ext-link.svelte';
  import Icon from './icon.svelte';
  import { OWN_MODULE } from './own-module';
  import { slotLabel } from './slot-label';
  import { spoolyHref } from './spooly-link';
  import SpoolMark from './spool-mark.svelte';
  import SpoolRow from './spool-row.svelte';

  let {
    printer,
    slot,
    onclose,
    onpick,
  }: {
    printer: PrinterSlots;
    slot: Slot | undefined;
    onclose: () => void;
    /** Eine Spule, oder null für "Keine Spule". */
    onpick: (spool: Spool | null) => void;
  } = $props();

  const t = heldHost().t;
  const daten = heldDaten();
  let query = $state('');

  const spools = $derived(daten.spools.value?.spools ?? []);
  const byId = $derived(new Map(spools.map((s) => [s.id, s])));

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

  const material = $derived((slot?.material ?? '').toLowerCase());
  const recent = $derived(
    (daten.spools.value?.recent ?? []).flatMap((id) => byId.get(id) ?? []),
  );
  const fitting = $derived(
    material === ''
      ? []
      : spools.filter(
          (s) =>
            (s.material ?? '').toLowerCase() === material &&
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
</script>

<Dialog
  open={slot !== undefined}
  onOpenChange={(open: boolean) => {
    if (!open) {
      query = '';
      onclose();
    }
  }}
>
  <DialogContent data-module={OWN_MODULE} size="md" class={DIALOG_SCROLLS}>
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
        <div class="px-2">
          <ExtLink href={spoolyHref(daten, '/inventory')}>{t('choose.create')}</ExtLink>
        </div>
      {/if}
    </div>

    <DialogFooter>
      <Button variant="secondary" onclick={onclose}>{t('common.cancel')}</Button>
    </DialogFooter>
  </DialogContent>
</Dialog>
