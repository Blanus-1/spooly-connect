<!--
  Ein Platz eines Druckers: Spule mit #ID und Rest, leer, oder vom Drucker
  gemeldet, aber in Spooly noch ohne Spule. Antippen öffnet "Spule wählen",
  wenn Spooly den Platz ändern lässt. Nachkaufen und Etikett drucken liegen
  über der Zeile.
-->
<script lang="ts">
  import { LINKED_ROW, ROW_LINK } from '@prusa/connect-ui/primitives';

  import type { PrinterSlots, Slot, Spool } from './api';
  import { fillOf, fillPercent, grams, isLowLevel } from './format';
  import { heldHost } from './host';
  import { slotLabel } from './slot-label';
  import SpoolActions from './spool-actions.svelte';
  import SpoolMark from './spool-mark.svelte';

  let {
    printer,
    slot,
    full,
    onpick,
  }: {
    printer: PrinterSlots;
    slot: Slot;
    /** Die Spule aus der Liste, mit Rest, Füllstand und Etikett-Stand, falls geladen. */
    full: Spool | undefined;
    onpick: () => void;
  } = $props();

  const t = heldHost().t;
  const label = $derived(slotLabel(t, printer, slot.nr));
  const printing = $derived(printer.print !== undefined && slot.active);
  const editable = $derived(slot.slot_id !== undefined && slot.slot_id !== '');
  const spool = $derived(slot.spool);
  const rest = $derived(spool?.remaining_g ?? full?.remaining_g ?? null);
  const level = $derived(spool?.fill_level ?? full?.fill_level);

  const context = $derived.by(() => {
    const via = slot.nfc ? t('slot.viaNfc') : t('slot.assigned');
    if (spool) return [label, spool.material ?? slot.material, via];
    if (!slot.present) return [label, editable ? t('slot.assignHint') : ''];

    return [label, slot.material ?? '', slot.nfc ? t('slot.nfcUnknown') : ''];
  });
</script>

<div
  class={[
    'flex w-full items-center gap-3 border-b border-border px-2 py-2.5 text-start last:border-b-0 pointer-coarse:min-h-touch-target',
    editable && [LINKED_ROW, 'hover:bg-accent'],
    printing && 'bg-state-printing/40',
  ]}
>
  {#if spool}
    <SpoolMark
      color={spool.color ?? slot.color}
      percent={full ? fillPercent(full) : 100}
      low={fillOf(level)}
      finish={full?.finish ?? ''}
    />
  {:else if slot.present}
    <SpoolMark color={slot.color} percent={100} />
  {:else}
    <SpoolMark empty />
  {/if}

  <span class="flex min-w-0 flex-1 flex-col gap-0.5">
    <svelte:element
      this={editable ? 'button' : 'span'}
      type={editable ? 'button' : undefined}
      onclick={editable ? onpick : undefined}
      class={[
        'text-start text-sm leading-snug wrap-anywhere outline-none',
        editable && ROW_LINK,
        spool || slot.present ? 'font-medium' : 'text-muted-foreground',
      ]}
    >
      {#if spool}
        {#if spool.number !== null}<span class="font-semibold text-spool-id tabular-nums"
            >#{spool.number}</span
          >{' '}{/if}{spool.title}
      {:else if slot.present}
        {t('slot.unassigned')}
      {:else}
        {t('slot.empty')}
      {/if}
    </svelte:element>
    <span class="flex flex-wrap items-center gap-x-1.5 text-xs text-muted-foreground">
      {#each context.filter(Boolean) as part, i (i)}
        {#if i > 0}<span aria-hidden="true">·</span>{/if}
        <span>{part}</span>
        {#if i === 0 && printing}
          <span aria-hidden="true">·</span>
          <span class="font-semibold text-foreground">{t('slot.printing')}</span>
        {/if}
      {/each}
    </span>
    {#if spool}
      <SpoolActions
        spool={{ id: spool.id, fill_level: level, label_printed: full?.label_printed }}
      />
    {/if}
  </span>

  {#if spool && rest !== null}
    <span class="flex shrink-0 flex-col items-end text-end">
      <span class="text-base font-medium whitespace-nowrap tabular-nums">{grams(rest)}</span>
      {#if printing && printer.print?.grams !== undefined}
        <span class="text-xs text-muted-foreground"
          >{t('slot.soFar', { grams: grams(printer.print.grams) })}</span
        >
      {:else if isLowLevel(level)}
        <span class="text-xs font-semibold text-warning-text dark:text-warning"
          >{t('spool.low')}</span
        >
      {/if}
    </span>
  {/if}
</div>
