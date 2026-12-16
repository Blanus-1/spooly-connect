<!--
  Unter dem Kopf der Druckerseite: ein ruhiger Hinweis, wenn in diesem Drucker
  eine Spule knapp ist, mit dem Weg zur Einkaufsliste. Ist keine knapp, zeichnet
  die Fläche nichts.
-->
<script lang="ts">
  import { formatList } from '@prusa/connect-ui/i18n';

  import { heldDaten } from './daten.svelte';
  import { heldHost } from './host';
  import { lowSlots } from './low-spools';
  import { slotLabel } from './slot-label';
  import { spoolyHref } from './spooly-link';
  import SpoolMark from './spool-mark.svelte';

  let { deviceId }: { deviceId: string } = $props();

  const t = heldHost().t;
  const daten = heldDaten();

  $effect(() => {
    void daten.placement.ensure(15_000);
  });

  const printer = $derived(daten.placement.value?.printers.find((p) => p.device_id === deviceId));
  const low = $derived(lowSlots(printer));

  const text = $derived.by(() => {
    if (!printer || low.length === 0) return '';
    const first = low[0];
    if (low.length === 1 && first?.spool) {
      const spool = first.spool.number === null ? first.spool.title : `#${first.spool.number} ${first.spool.title}`;

      return t('device.lowOne', { slot: slotLabel(t, printer, first.nr), spool });
    }

    return t('device.lowMany', {
      count: low.length,
      where: formatList(
        low.map((s) => slotLabel(t, printer, s.nr)),
        'conjunction',
      ),
    });
  });
</script>

{#if low.length > 0}
  <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
    <span class="inline-flex">
      {#each low as s, i (s.nr)}
        <span class={i > 0 ? '-ms-1' : ''}>
          <SpoolMark color={s.spool?.color} size={18} low={s.spool?.fill_level ?? 'ok'} />
        </span>
      {/each}
    </span>
    <span class="min-w-0 text-warning-text wrap-anywhere dark:text-warning">{text}</span>
    <a
      href={spoolyHref(daten, '/shopping-list')}
      target="_blank"
      rel="noreferrer"
      class="inline-flex items-center text-sm font-medium text-link underline-offset-4 hover:underline pointer-coarse:min-h-touch-target"
      >{t('spool.rebuy')}</a
    >
  </div>
{/if}
