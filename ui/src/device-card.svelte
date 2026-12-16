<!--
  Eine Zeile an der Druckerkarte in der Liste: eine überfällige Wartung aus dem
  Wartungsbuch von Spooly. Connect schneidet nach einer Zeile ab, deshalb steht
  das Wichtige vorn. Ist nichts überfällig, zeichnet die Fläche nichts.
-->
<script lang="ts">
  import { heldDaten } from './daten.svelte';
  import { heldHost } from './host';

  let { deviceId }: { deviceId: string } = $props();

  const t = heldHost().t;
  const daten = heldDaten();

  $effect(() => {
    void daten.maintenance.ensure(30_000);
  });

  const overdue = $derived(
    (daten.maintenance.value?.printers[deviceId]?.tasks ?? []).filter((x) => x.status === 'due'),
  );
</script>

{#if overdue.length > 0}
  <span class="block truncate text-xs font-semibold text-warning-text dark:text-warning">
    {overdue.length === 1 && overdue[0]
      ? t('maint.cardOne', { name: overdue[0].name })
      : t('maint.cardMany', { count: overdue.length })}
  </span>
{/if}
