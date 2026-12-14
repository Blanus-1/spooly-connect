<!--
  Die Spalte "Spooly" in der Druckliste: was Spooly für diesen Druck gebucht
  hat. Eine kurze Angabe je Zeile, die Anfragen gehen gebündelt.
-->
<script lang="ts">
  import { Skeleton } from '@prusa/connect-ui/primitives';

  import { heldDaten } from './daten.svelte';
  import { grams } from './format';
  import { heldHost } from './host';
  import { spoolyHref } from './spooly-link';
  import SpoolMark from './spool-mark.svelte';

  let { jobId }: { jobId: string } = $props();

  const t = heldHost().t;
  const daten = heldDaten();

  $effect(() => {
    daten.jobs.want(jobId);
  });

  const job = $derived(daten.jobs.cells[jobId]);
  const spools = $derived(job?.spools ?? []);

  // Solange der Druck läuft, ändert sich die Zahl.
  $effect(() => {
    if (job?.state !== 'running') return;
    const timer = setInterval(() => daten.jobs.refresh(jobId), 15_000);

    return () => clearInterval(timer);
  });

  const link = 'text-sm font-medium text-link underline-offset-4 hover:underline';
</script>

{#snippet marks()}
  <span class="inline-flex">
    {#each spools as s, i (s.id ?? i)}
      <span class={i > 0 ? '-ms-1' : ''}>
        <SpoolMark color={s.color} size={16} />
      </span>
    {/each}
  </span>
{/snippet}

{#snippet which()}
  {#if spools.length === 1 && spools[0]?.number != null}
    <span class="font-semibold text-spool-id">#{spools[0].number}</span>
  {:else if spools.length > 1}
    <span>{t('job.spools', { count: spools.length })}</span>
  {/if}
{/snippet}

{#if job === undefined}
  <Skeleton class="h-4 w-20" />
{:else if job.state === 'measured' || job.state === 'running'}
  <span class="inline-flex items-center gap-1.5 text-sm whitespace-nowrap tabular-nums">
    {@render marks()}
    <span>
      {#if job.state === 'running'}<span class="text-muted-foreground">{t('job.sofar')}</span>{' '}{/if}{grams(job.grams ?? 0)}
      {#if spools.length > 0}·{' '}{@render which()}{/if}
    </span>
  </span>
{:else if job.state === 'estimated'}
  <span class="inline-flex items-center gap-1.5 text-sm whitespace-nowrap text-muted-foreground tabular-nums">
    {@render marks()}
    {t('job.planned', { grams: grams(job.grams ?? 0) })}
  </span>
{:else}
  <a
    href={spoolyHref(daten, '/print-jobs')}
    target="_blank"
    rel="noreferrer"
    class={link}
  >
    {job.state === 'open' ? t('job.assign') : t('job.view')}
  </a>
{/if}
