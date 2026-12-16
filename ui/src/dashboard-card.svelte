<!--
  Die Karte "Spooly" im Dashboard: bis zu drei knappe Spulen mit "N weitere",
  der Verbrauch dieses Monats und der Weg nach Spooly. Sie liest einmal, wenn sie
  gezeichnet wird, und fragt nicht im Takt. Beim Bearbeiten des Dashboards sind
  Links nur Text, ein Klick dort verschiebt die Karte.
-->
<script lang="ts">
  import { formatDate } from '@prusa/connect-ui/i18n';
  import type { CardProps } from '@prusa/connect-ui/slots';

  import { heldDaten } from './daten.svelte';
  import { fillPercent, grams, money } from './format';
  import { heldHost } from './host';
  import { spoolyHref } from './spooly-link';
  import SpoolMark from './spool-mark.svelte';

  let { title, editing }: CardProps = $props();

  const t = heldHost().t;
  const daten = heldDaten();

  $effect(() => {
    void daten.card.ensure(30_000);
  });

  const card = $derived(daten.card.value);
  const low = $derived(card?.low ?? []);
  const more = $derived((card?.low_count ?? 0) - low.length);
  const month = $derived(card?.month);

  const monthName = $derived(
    month ? formatDate(new Date(month.year, month.month - 1, 1), { month: 'long' }) : '',
  );
  const usage = $derived(
    month
      ? [grams(month.grams), month.cost !== null ? money(month.cost, month.currency) : '']
          .filter(Boolean)
          .join(' · ')
      : '',
  );

  const link = 'font-medium text-link underline-offset-4 hover:underline';
</script>

{#snippet row(s: (typeof low)[number])}
  <SpoolMark
    color={s.color}
    percent={fillPercent(s)}
    size={22}
    low={s.fill_level}
    finish={s.finish ?? ''}
  />
  <span class="min-w-0 flex-1 text-sm leading-snug wrap-anywhere">
    {#if s.number !== null}<span class="font-semibold text-spool-id tabular-nums"
        >#{s.number}</span
      >{' '}{/if}{s.title}
  </span>
  {#if s.remaining_g !== null}
    <span class="shrink-0 text-sm font-medium whitespace-nowrap tabular-nums"
      >{grams(s.remaining_g)}</span
    >
  {/if}
{/snippet}

<div class="flex h-full flex-col gap-3 overflow-hidden p-4">
  <div class="flex flex-wrap items-baseline justify-between gap-x-3">
    <h2 class="text-base font-semibold">{title || 'Spooly'}</h2>
    {#if card && card.low_count > 0}
      <span class="text-sm font-semibold text-warning-text dark:text-warning"
        >{t('card.lowCount', { count: card.low_count })}</span
      >
    {/if}
  </div>

  {#if card === undefined}
    <p class="text-sm text-muted-foreground">{t('common.loading')}</p>
  {:else if card.spooly !== 'ok'}
    <p class="text-sm text-muted-foreground">{t(`card.reach.${card.spooly}`)}</p>
  {:else}
    {#if low.length > 0}
      <ul class="flex flex-col">
        {#each low as s (s.id)}
          <li>
            {#if editing}
              <span class="flex items-center gap-2 py-1.5">{@render row(s)}</span>
            {:else}
              <a
                href={spoolyHref(daten, `/inventory/${encodeURIComponent(s.id)}`)}
                target="_blank"
                rel="noreferrer"
                class="flex items-center gap-2 rounded-sm py-1.5 outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring pointer-coarse:min-h-touch-target"
              >
                {@render row(s)}
              </a>
            {/if}
          </li>
        {/each}
      </ul>
      {#if more > 0}
        <p class="text-xs">
          {#if editing}
            <span class={link}>{t('card.more', { count: more })}</span>
          {:else}
            <a
              href={spoolyHref(daten, '/inventory')}
              target="_blank"
              rel="noreferrer"
              class={link}>{t('card.more', { count: more })}</a
            >
          {/if}
        </p>
      {/if}
    {:else}
      <p class="text-sm text-muted-foreground">{t('card.none')}</p>
    {/if}

    {#if month}
      <div class="flex items-baseline justify-between gap-3 border-t border-border pt-3 text-sm">
        <span class="text-muted-foreground">{t('card.month', { month: monthName })}</span>
        <span class="font-semibold tabular-nums">{usage}</span>
      </div>
    {/if}
  {/if}

  <p class="mt-auto text-sm">
    {#if editing}
      <span class={link}>{t('common.openInSpooly')}</span>
    {:else}
      <a href={spoolyHref(daten, '/inventory')} target="_blank" rel="noreferrer" class={link}
        >{t('common.openInSpooly')}</a
      >
    {/if}
  </p>
</div>
