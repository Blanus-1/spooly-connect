<!--
  Am Ende jedes Druckers in der Liste: ein kleiner Link "1 Spule knapp" zum
  Reiter Spooly des Druckers. Ist keine Spule knapp, bleibt die Stelle leer.
-->
<script lang="ts">
  import { heldDaten } from './daten.svelte';
  import { heldHost } from './host';
  import { lowSlots } from './low-spools';
  import SpoolMark from './spool-mark.svelte';

  let { deviceId }: { deviceId: string } = $props();

  const host = heldHost();
  const t = host.t;
  const daten = heldDaten();

  $effect(() => {
    void daten.placement.ensure(15_000);
  });

  const printer = $derived(daten.placement.value?.printers.find((p) => p.device_id === deviceId));
  const low = $derived(lowSlots(printer));
</script>

{#if low.length > 0}
  <a
    href={`/printers/${encodeURIComponent(deviceId)}/${host.namespace}.spooly`}
    class="inline-flex items-center gap-1.5 rounded-sm text-sm font-semibold text-warning-text outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring dark:text-warning pointer-coarse:min-h-touch-target"
  >
    <SpoolMark size={14} color={low[0]?.spool?.color} low={low[0]?.spool?.fill_level ?? 'ok'} />
    {t('device.lowCount', { count: low.length })}
  </a>
{/if}
