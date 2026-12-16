<!--
  Die Spalte "Spooly" in der Druckliste: was Spooly für diesen Druck gebucht
  hat, mit Pro auch, was er gekostet hat. Eine kurze Angabe je Zeile, die
  Anfragen gehen gebündelt. Ohne Pro steht genau einmal "Kosten mit Pro" in der
  Liste, in der ersten Zeile mit Gramm.
-->
<script lang="ts">
  import { Skeleton } from '@prusa/connect-ui/primitives';

  import { heldDaten } from './daten.svelte';
  import { grams, money } from './format';
  import { heldHost } from './host';
  import { spoolyHref } from './spooly-link';
  import SpoolMark from './spool-mark.svelte';

  let { jobId }: { jobId: string } = $props();

  const t = heldHost().t;
  const daten = heldDaten();

  $effect(() => {
    daten.jobs.want(jobId);
  });
  $effect(() => {
    void daten.account.ensure(60_000);
  });

  const job = $derived(daten.jobs.cells[jobId]);
  const spools = $derived(job?.spools ?? []);
  const withGrams = $derived(
    job?.state === 'measured' || job?.state === 'estimated' || job?.state === 'running',
  );
  const plan = $derived(daten.account.value?.plan);
  const free = $derived(plan === 'free');

  // Solange der Druck läuft, ändert sich die Zahl.
  $effect(() => {
    if (job?.state !== 'running') return;
    const timer = setInterval(() => daten.jobs.refresh(jobId), 15_000);

    return () => clearInterval(timer);
  });

  // Der Hinweis "Kosten mit Pro" steht nur in einer Zeile. Wer ihn hält, gibt ihn beim Verschwinden zurück.
  $effect(() => {
    if (free && withGrams && daten.proHint.owner === undefined) daten.proHint.owner = jobId;
  });
  $effect(() => () => {
    if (daten.proHint.owner === jobId) daten.proHint.owner = undefined;
  });
  const hint = $derived(free && withGrams && daten.proHint.owner === jobId);

  // Mit Pro die Kosten, und bei Spulen ohne Preis ein "ohne #91" dahinter.
  const costText = $derived.by(() => {
    if (plan === undefined || free || !job) return '';
    const parts: string[] = [];
    if (job.cost !== null && job.cost !== undefined) {
      parts.push(`${job.state === 'estimated' ? '≈ ' : ''}${money(job.cost, job.currency)}`);
    }
    const missing = spools.filter((s) => (s.cost === null || s.cost === undefined) && s.number !== null);
    if (missing.length > 0) {
      parts.push(t('job.without', { spools: missing.map((s) => `#${s.number}`).join(', ') }));
    }

    return parts.join(' ');
  });

  const link = 'text-sm font-medium text-link underline-offset-4 hover:underline';
  const small = 'text-xs font-medium text-link underline-offset-4 hover:underline';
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

{#snippet proHint()}
  {#if hint}
    <a href={spoolyHref(daten, '/pricing')} target="_blank" rel="noreferrer" class={small}>
      {t('job.costWithPro')}
    </a>
  {/if}
{/snippet}

{#if job === undefined}
  <Skeleton class="h-4 w-20" />
{:else if job.state === 'measured' || job.state === 'running'}
  <span class="inline-flex flex-col gap-0.5">
    <span class="inline-flex items-center gap-1.5 text-sm whitespace-nowrap tabular-nums">
      {@render marks()}
      <span>
        {#if job.state === 'running'}<span class="text-muted-foreground">{t('job.sofar')}</span>{' '}{/if}{grams(job.grams ?? 0)}
        {#if spools.length > 0}·{' '}{@render which()}{/if}
        {#if costText}·{' '}{costText}{/if}
      </span>
    </span>
    {@render proHint()}
  </span>
{:else if job.state === 'estimated'}
  <span class="inline-flex flex-col gap-0.5">
    <span class="inline-flex items-center gap-1.5 text-sm whitespace-nowrap text-muted-foreground tabular-nums">
      {@render marks()}
      {t('job.planned', { grams: grams(job.grams ?? 0) })}{#if costText}{' '}·{' '}{costText}{/if}
    </span>
    {@render proHint()}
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
