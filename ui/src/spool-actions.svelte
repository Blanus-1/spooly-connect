<!--
  Die Wege nach Spooly an einer Spule: Nachkaufen, wenn sie knapp ist, und
  Etikett drucken, wenn es noch kein Etikett gibt. Die Links liegen über der
  Zeile, die als Ganzes etwas anderes öffnet.
-->
<script lang="ts">
  import { ABOVE_ROW_LINK } from '@prusa/connect-ui/primitives';

  import type { FillLevel } from './api';
  import { heldDaten } from './daten.svelte';
  import { isLowLevel } from './format';
  import { heldHost } from './host';
  import { spoolyHref } from './spooly-link';

  let {
    spool,
    always = false,
  }: {
    spool: {
      id: string;
      fill_level?: FillLevel | undefined;
      label_printed?: boolean | undefined;
    };
    /** Etikett drucken auch dann anbieten, wenn eins gedruckt ist. */
    always?: boolean;
  } = $props();

  const t = heldHost().t;
  const daten = heldDaten();

  const rebuy = $derived(isLowLevel(spool.fill_level));
  const label = $derived(always || spool.label_printed === false);

  const link =
    'inline-flex items-center text-xs font-medium text-link underline-offset-4 hover:underline pointer-coarse:min-h-touch-target';
</script>

{#if rebuy || label}
  <span class="flex flex-wrap gap-x-4">
    {#if rebuy}
      <a
        href={spoolyHref(daten, '/shopping-list')}
        target="_blank"
        rel="noreferrer"
        class={[ABOVE_ROW_LINK, link]}>{t('spool.rebuy')}</a
      >
    {/if}
    {#if label}
      {#if spool.label_printed === false}
        <span class="inline-flex items-center text-xs text-muted-foreground">{t('spool.noLabel')}</span>
      {/if}
      <a
        href={spoolyHref(daten, `/labels?spool=${encodeURIComponent(spool.id)}`)}
        target="_blank"
        rel="noreferrer"
        class={[ABOVE_ROW_LINK, link]}>{t('spool.printLabel')}</a
      >
    {/if}
  </span>
{/if}
