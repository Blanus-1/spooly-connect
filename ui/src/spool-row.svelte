<!--
  Eine Spule als Zeile: Marke, #ID und voller Name (nie abgeschnitten), eine
  Zeile mit Material und Ort, rechts der Rest in Gramm. Mit onclick ist die
  ganze Zeile ein Knopf, mit href ein Link nach Spooly und darunter stehen
  Nachkaufen und Etikett drucken.
-->
<script lang="ts">
  import { LINKED_ROW, ROW_LINK } from '@prusa/connect-ui/primitives';
  import type { Snippet } from 'svelte';

  import type { Spool } from './api';
  import { fillOf, fillPercent, grams, isLowLevel } from './format';
  import { heldHost } from './host';
  import Icon from './icon.svelte';
  import SpoolActions from './spool-actions.svelte';
  import SpoolMark from './spool-mark.svelte';

  let {
    spool,
    meta,
    selected = false,
    size = 32,
    onclick,
    href,
    end,
  }: {
    spool: Spool;
    meta: string;
    selected?: boolean;
    size?: number;
    onclick?: (() => void) | undefined;
    /** Die Spule in Spooly. Die ganze Zeile öffnet sie, die Links darunter liegen darüber. */
    href?: string | undefined;
    end?: Snippet;
  } = $props();

  const t = heldHost().t;
  const frame =
    'flex w-full items-center gap-3 border-b border-border px-2 py-2.5 text-start last:border-b-0 pointer-coarse:min-h-touch-target';
</script>

{#snippet marke()}
  <SpoolMark
    color={spool.color}
    percent={fillPercent(spool)}
    {size}
    low={fillOf(spool.fill_level)}
    finish={spool.finish ?? ''}
  />
{/snippet}

{#snippet name()}
  {#if spool.number !== null}<span class="font-semibold text-spool-id tabular-nums"
      >#{spool.number}</span
    >{' '}{/if}{spool.title}
{/snippet}

{#snippet rest()}
  {#if spool.remaining_g !== null}
    <span class="flex shrink-0 flex-col items-end text-end">
      <span class="text-base font-medium whitespace-nowrap tabular-nums"
        >{grams(spool.remaining_g)}</span
      >
      {#if isLowLevel(spool.fill_level)}
        <span class="text-xs font-semibold text-warning-text dark:text-warning"
          >{t('spool.low')}</span
        >
      {/if}
    </span>
  {/if}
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
    {@render marke()}
    <span class="flex min-w-0 flex-1 flex-col gap-0.5">
      <span class="text-sm leading-snug font-medium wrap-anywhere">{@render name()}</span>
      {#if meta}<span class="text-xs wrap-anywhere text-muted-foreground">{meta}</span>{/if}
    </span>
    {@render rest()}
    {#if selected}<Icon name="check" class="size-4.5" />{/if}
    {@render end?.()}
  </button>
{:else}
  <div class={[frame, href && [LINKED_ROW, 'hover:bg-accent']]}>
    {@render marke()}
    <span class="flex min-w-0 flex-1 flex-col gap-0.5">
      <span class="text-sm leading-snug font-medium wrap-anywhere">
        {#if href}
          <a
            {href}
            target="_blank"
            rel="noreferrer"
            class={[ROW_LINK, 'outline-none']}>{@render name()}</a
          >
        {:else}
          {@render name()}
        {/if}
      </span>
      {#if meta}<span class="text-xs wrap-anywhere text-muted-foreground">{meta}</span>{/if}
      {#if href}<SpoolActions {spool} />{/if}
    </span>
    {@render rest()}
    {@render end?.()}
  </div>
{/if}
