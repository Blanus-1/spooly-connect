<!--
  Eine Spule als Zeile: Marke, #ID und voller Name (nie abgeschnitten), eine
  Zeile mit Material und Ort, rechts der Rest in Gramm. Mit onclick ist die
  ganze Zeile ein Knopf.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';

  import type { Spool } from './api';
  import { fillPercent, grams, isLow, lowState } from './format';
  import { heldHost } from './host';
  import Icon from './icon.svelte';
  import SpoolMark from './spool-mark.svelte';

  let {
    spool,
    meta,
    selected = false,
    size = 32,
    onclick,
    end,
  }: {
    spool: Spool;
    meta: string;
    selected?: boolean;
    size?: number;
    onclick?: (() => void) | undefined;
    end?: Snippet;
  } = $props();

  const t = heldHost().t;
  const frame =
    'flex w-full items-center gap-3 border-b border-border px-2 py-2.5 text-start last:border-b-0 pointer-coarse:min-h-touch-target';
</script>

{#snippet inhalt()}
  <SpoolMark
    color={spool.color}
    percent={fillPercent(spool)}
    {size}
    low={lowState(spool.remaining_g)}
    finish={spool.finish ?? ''}
  />
  <span class="flex min-w-0 flex-1 flex-col gap-0.5">
    <span class="text-sm leading-snug font-medium wrap-anywhere">
      {#if spool.number !== null}<span class="font-semibold text-spool-id tabular-nums"
          >#{spool.number}</span
        >{' '}{/if}{spool.title}
    </span>
    {#if meta}<span class="text-xs wrap-anywhere text-muted-foreground">{meta}</span>{/if}
  </span>
  {#if spool.remaining_g !== null}
    <span class="flex shrink-0 flex-col items-end text-end">
      <span class="text-base font-medium whitespace-nowrap tabular-nums"
        >{grams(spool.remaining_g)}</span
      >
      {#if isLow(spool.remaining_g)}
        <span class="text-xs font-semibold text-warning-text dark:text-warning"
          >{t('spool.low')}</span
        >
      {/if}
    </span>
  {/if}
  {#if selected}<Icon name="check" class="size-4.5" />{/if}
  {@render end?.()}
{/snippet}

{#if onclick}
  <button
    type="button"
    {onclick}
    class={[
      frame,
      'cursor-pointer outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset',
      selected ? 'bg-selected text-selected-foreground' : 'hover:bg-accent',
    ]}
  >
    {@render inhalt()}
  </button>
{:else}
  <div class={frame}>
    {@render inhalt()}
  </div>
{/if}
