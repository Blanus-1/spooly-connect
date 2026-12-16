<!--
  Reiter "Spooly" am Drucker: die Plätze mit ihren Spulen. Zuordnen, Tauschen
  und Leeren gehen auch mitten im Druck, mit Rückgängig in der Meldung.
-->
<script lang="ts">
  import { describeFault, formatDuration } from '@prusa/connect-ui/i18n';
  import {
    Alert,
    AlertDescription,
    AlertTitle,
    Card,
    CardContent,
    FaultAlert,
    Progress,
    Skeleton,
  } from '@prusa/connect-ui/primitives';

  import type { Slot } from './api';
  import { heldDaten } from './daten.svelte';
  import { grams } from './format';
  import { heldHost } from './host';
  import ExtLink from './ext-link.svelte';
  import Icon from './icon.svelte';
  import SlotPicker from './slot-picker.svelte';
  import SlotRow from './slot-row.svelte';
  import { hasHeads } from './slot-label';
  import { spoolyHref } from './spooly-link';
  import SpoolMark from './spool-mark.svelte';

  let { deviceId }: { deviceId: string } = $props();

  const t = heldHost().t;
  const daten = heldDaten();

  $effect(() => daten.placement.poll(10_000));
  $effect(() => {
    void daten.spools.load();
  });

  const placement = $derived(daten.placement.value);
  const printer = $derived(placement?.printers.find((p) => p.device_id === deviceId));
  const spools = $derived(new Map((daten.spools.value?.spools ?? []).map((s) => [s.id, s])));

  let picking = $state.raw<Slot | undefined>(undefined);
  let fault = $state.raw<unknown>(undefined);

  const reachNotice = $derived.by(() => {
    switch (placement?.spooly) {
      case 'unpaired':
      case 'waiting':
        return 'unpaired';
      case 'reconnect':
        return 'reconnect';
      case 'not_enabled':
        return 'notEnabled';
      case 'unreachable':
        return 'unreachable';
      default:
        return undefined;
    }
  });
</script>

<Card>
  <CardContent class="flex flex-col gap-4 pt-6">
    <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
      <span class="inline-flex items-center gap-2 text-base font-semibold">
        <SpoolMark empty size={22} />
        Spooly
      </span>
      <ExtLink href={spoolyHref(daten, '/inventory')}>{t('common.openInSpooly')}</ExtLink>
    </div>

    {#if reachNotice}
      <Alert variant={reachNotice === 'unreachable' ? 'warning' : 'info'}>
        <Icon name={reachNotice === 'unreachable' ? 'alert' : 'info'} />
        <AlertTitle>{t(`reach.${reachNotice}.title`)}</AlertTitle>
        <AlertDescription>{t(`reach.${reachNotice}.text`)}</AlertDescription>
      </Alert>
    {/if}

    {#if fault}
      <FaultAlert fault={describeFault(fault)} />
    {/if}

    {#if placement === undefined}
      {#if daten.placement.fault}
        <FaultAlert fault={describeFault(daten.placement.fault)} />
      {:else}
        <div class="flex flex-col gap-2" aria-busy="true">
          <Skeleton class="h-14 w-full" />
          <Skeleton class="h-14 w-full" />
        </div>
      {/if}
    {:else if printer === undefined}
      <p class="text-sm text-muted-foreground">{t('device.notKnown')}</p>
    {:else}
      {#if printer.print}
        <div class="flex flex-col gap-1.5 rounded-sm bg-surface px-3.5 py-3">
          <span class="font-mono text-sm wrap-anywhere">{printer.print.file}</span>
          <div class="flex items-center gap-2">
            <Progress value={printer.print.progress} />
            <span class="text-sm tabular-nums">{Math.round(printer.print.progress)} %</span>
          </div>
          {#if printer.print.grams !== undefined}
            <div class="flex flex-wrap items-baseline gap-x-3 text-sm">
              <span class="text-base font-medium tabular-nums">{grams(printer.print.grams)}</span>
              <span class="text-muted-foreground">
                {printer.print.planned !== undefined
                  ? t('device.soFarPlanned', {
                      planned: grams(printer.print.planned),
                      remaining: formatDuration(printer.print.remain_minutes * 60),
                    })
                  : t('device.soFarRemaining', {
                      remaining: formatDuration(printer.print.remain_minutes * 60),
                    })}
              </span>
            </div>
          {/if}
          {#if printer.print.planned === undefined}
            <p class="text-xs text-muted-foreground">{t('device.needUnknown')}</p>
          {/if}
        </div>
      {/if}

      <div>
        <div class="flex flex-wrap items-baseline gap-x-3 border-b border-border pb-1.5">
          <span class="text-sm font-semibold">
            {hasHeads(printer)
              ? t('device.groupHeads', { count: printer.slots.length })
              : t('device.groupSlots', { count: printer.slots.length })}
          </span>
        </div>
        {#each printer.slots as slot (slot.nr)}
          <SlotRow
            {printer}
            {slot}
            full={slot.spool ? spools.get(slot.spool.id) : undefined}
            onpick={() => (picking = slot)}
          />
        {/each}
        {#if !printer.linked}
          <p class="pt-3 text-sm text-muted-foreground">{t('device.unlinked')}</p>
        {/if}
      </div>

      <p class="text-xs text-muted-foreground">
        {printer.measured
          ? t('device.footMeasured', { firmware: printer.firmware ?? '' })
          : t('device.footPlan', { firmware: printer.firmware ?? '' })}
      </p>
    {/if}
  </CardContent>
</Card>

{#if printer}
  <SlotPicker
    {printer}
    slot={picking}
    onclose={() => (picking = undefined)}
    onfault={(thrown: unknown) => (fault = thrown)}
  />
{/if}
