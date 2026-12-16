<!--
  Im Druckdialog unter den Druckern: "Reicht die Spule?". Der Bedarf je
  Werkzeug kommt aus der Datei (Connect liest sie mit den Rechten der Person),
  der Rest der Spule aus Spooly. Die Fläche warnt nur, den Druck-Knopf kann
  sie nicht sperren und tut es nicht.
-->
<script lang="ts">
  import { printDialogContext, parseFileRef } from '@prusa/connect-ui/slots';

  import { Button } from '@prusa/connect-ui/primitives';

  import type { PrinterSlots, Slot } from './api';
  import { heldDaten } from './daten.svelte';
  import { grams } from './format';
  import { heldHost } from './host';
  import Icon from './icon.svelte';
  import { type Check, checkPrinter, type Need, needsOf } from './need';
  import SlotPicker from './slot-picker.svelte';
  import { slotLabel } from './slot-label';
  import SpoolMark from './spool-mark.svelte';

  let { fileRef }: { fileRef: string } = $props();

  const host = heldHost();
  const t = host.t;
  const daten = heldDaten();
  const dialog = printDialogContext();

  // Mehr Werkzeuge als das: was reicht, klappt zusammen, Probleme bleiben offen.
  const MANY = 4;

  let needs = $state.raw<Need[] | undefined>(undefined);
  let failed = $state(false);
  let showAll = $state(false);
  let picking = $state.raw<{ deviceId: string; slot: Slot } | undefined>(undefined);

  // Die Datei lesen: einmal je Datei, mit den Rechten der angemeldeten Person.
  $effect(() => {
    const ref = parseFileRef(fileRef);
    needs = undefined;
    failed = false;
    if (!ref) {
      failed = true;

      return;
    }
    let current = true;
    host.client
      .statStorageEntry({ path: { storage: ref.storage }, query: { path: ref.path } })
      .then((entry) => {
        if (current) needs = needsOf(entry.print?.filaments);
      })
      .catch(() => {
        if (current) failed = true;
      });

    return () => {
      current = false;
    };
  });

  $effect(() => {
    void daten.placement.ensure(15_000);
    // "Andere Spule wählen" braucht die Liste der Spulen.
    void daten.spools.ensure(30_000);
  });

  const selected = $derived(dialog.selected);
  const printers = $derived(
    selected.flatMap((id) => daten.placement.value?.printers.find((p) => p.device_id === id) ?? []),
  );
  const groups = $derived(
    needs === undefined ? [] : printers.map((printer) => ({ printer, checks: checkPrinter(printer, needs) })),
  );
  const all = $derived(groups.flatMap((g) => g.checks));
  const shortCount = $derived(
    all.filter((c) => ['short', 'empty', 'absent'].includes(c.verdict.kind)).length,
  );
  const tightCount = $derived(all.filter((c) => c.verdict.kind === 'tight').length);

  const verdictText = (c: Check, printer: PrinterSlots): { tone: 'ok' | 'warn' | 'bad' | 'plain'; text: string } => {
    switch (c.verdict.kind) {
      case 'fits':
        return { tone: 'ok', text: t('need.fits') };
      case 'tight':
        return { tone: 'warn', text: t('need.tight', { left: grams(c.verdict.left) }) };
      case 'short':
        return { tone: 'bad', text: t('need.short', { missing: grams(c.verdict.missing) }) };
      case 'empty':
        return { tone: 'bad', text: t('need.empty', { slot: label(printer, c.nr) }) };
      case 'foreign':
        return { tone: 'plain', text: t('need.foreign') };
      default:
        return { tone: 'bad', text: t('need.absent', { slot: label(printer, c.nr) }) };
    }
  };

  const label = (printer: PrinterSlots, nr: number): string => slotLabel(t, printer, nr);

  const tones = {
    ok: 'text-success-text dark:text-success',
    warn: 'font-semibold text-warning-text dark:text-warning',
    bad: 'font-semibold text-destructive-text',
    plain: 'text-muted-foreground',
  } as const;
  const icons = { ok: 'check', warn: 'alert', bad: 'x', plain: 'info' } as const;

  const slotOf = (printer: PrinterSlots, nr: number): Slot | undefined =>
    printer.slots.find((s) => s.nr === nr);
</script>

<section class="flex flex-col gap-3">
  <div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
    <h3 class="inline-flex items-center gap-2 text-sm font-semibold">
      <SpoolMark empty size={16} />
      {t('need.title')}
    </h3>
    {#if needs !== undefined && all.length > 0}
      {#if shortCount > 0}
        <span class={['inline-flex items-center gap-1 text-sm', tones.bad]}>
          <Icon name="x" class="size-3.5" />{t('need.summaryShort', { count: shortCount })}
        </span>
      {:else if tightCount > 0}
        <span class={['inline-flex items-center gap-1 text-sm', tones.warn]}>
          <Icon name="alert" class="size-3.5" />{t('need.summaryTight', { count: tightCount })}
        </span>
      {:else}
        <span class={['inline-flex items-center gap-1 text-sm', tones.ok]}>
          <Icon name="check" class="size-3.5" />{t('need.summaryOk')}
        </span>
      {/if}
    {/if}
  </div>

  {#if failed || (needs !== undefined && needs.length === 0)}
    <p class="text-sm text-muted-foreground">{t('need.unknown')}</p>
  {:else if needs === undefined}
    <p class="text-sm text-muted-foreground">{t('common.loading')}</p>
  {:else if selected.length === 0}
    <p class="text-sm text-muted-foreground">{t('need.pickPrinter')}</p>
  {:else}
    {#each groups as group (group.printer.device_id)}
      {#if groups.length > 1}
        <p class="text-xs font-semibold text-muted-foreground">{group.printer.name}</p>
      {/if}
      {@const many = group.checks.length > MANY && !showAll}
      {@const visible = many ? group.checks.filter((c) => c.verdict.kind !== 'fits') : group.checks}
      <div>
        {#each visible as c (c.need.index)}
          {@const v = verdictText(c, group.printer)}
          {@const slot = slotOf(group.printer, c.nr)}
          {@const spool = slot?.spool}
          <div class="flex items-start gap-3 border-b border-border px-1 py-2.5 last:border-b-0">
            {#if spool}
              <SpoolMark color={spool.color} size={28} low={spool.fill_level ?? 'ok'} />
            {:else}
              <SpoolMark empty size={28} />
            {/if}
            <span class="flex min-w-0 flex-1 flex-col gap-0.5">
              <span class="text-sm leading-snug font-medium wrap-anywhere">
                {#if spool}
                  {#if spool.number !== null}<span class="font-semibold text-spool-id tabular-nums"
                      >#{spool.number}</span
                    >{' '}{/if}{spool.title}
                {:else if slot?.present}
                  <span class="text-muted-foreground"
                    >{t('need.noSpoolOfMaterial', { material: slot.material ?? '' })}</span
                  >
                {:else}
                  <span class="text-muted-foreground">{t('need.noSpool')}</span>
                {/if}
              </span>
              <span class="text-xs text-muted-foreground">
                {t('need.requires', {
                  slot: label(group.printer, c.nr),
                  grams: grams(c.need.grams),
                  material: c.need.material ?? '',
                })}
              </span>
              <span class={['inline-flex items-center gap-1 text-sm', tones[v.tone]]}>
                <Icon name={icons[v.tone]} class="size-3.5" />{v.text}
              </span>
              {#if slot?.slot_id && ['short', 'empty', 'foreign'].includes(c.verdict.kind)}
                <span class="pt-1">
                  <Button
                    size="control"
                    variant="secondary"
                    onclick={() => (picking = { deviceId: group.printer.device_id, slot })}
                  >
                    {spool ? t('need.pickOther') : t('need.pick')}
                  </Button>
                </span>
              {/if}
            </span>
            {#if spool && spool.remaining_g !== undefined && spool.remaining_g !== null}
              <span class="flex shrink-0 flex-col items-end text-end">
                <span class="text-base font-medium whitespace-nowrap tabular-nums"
                  >{grams(spool.remaining_g)}</span
                >
                <span class="text-xs text-muted-foreground">{t('need.rest')}</span>
              </span>
            {/if}
          </div>
        {/each}
        {#if many && group.checks.length > visible.length}
          <button
            type="button"
            class="flex w-full cursor-pointer items-center gap-3 px-1 py-2.5 text-start text-sm outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring pointer-coarse:min-h-touch-target"
            onclick={() => (showAll = true)}
          >
            <Icon name="check" class="size-4 text-success-text dark:text-success" />
            <span class="flex-1 font-medium">
              {t('need.collapsed', { count: group.checks.length - visible.length })}
            </span>
            <Icon name="down" />
          </button>
        {/if}
      </div>
    {/each}
    {#if shortCount > 0 || tightCount > 0}
      <p class="text-xs text-muted-foreground">{t('need.canPrint')}</p>
    {/if}
  {/if}
</section>

{#each printers as printer (printer.device_id)}
  {#if picking?.deviceId === printer.device_id}
    <SlotPicker {printer} slot={picking.slot} onclose={() => (picking = undefined)} />
  {/if}
{/each}
