<!--
  Übernahme aus Materials in drei Schritten: Vorschau, Gratis-Konto (nur wenn
  nicht alles hineinpasst), Fertig. Zuerst kommt immer die Vorschau von
  Spooly (dry_run), dann erst die echte Übernahme.
-->
<script lang="ts">
  import { ApiError } from '@prusa/connect';
  import { describeFault, formatNumber } from '@prusa/connect-ui/i18n';
  import {
    Alert,
    AlertDescription,
    AlertTitle,
    Button,
    Card,
    CardContent,
    Checkbox,
    EmptyState,
    FaultAlert,
    PageHeader,
    Skeleton,
  } from '@prusa/connect-ui/primitives';

  import type { MaterialsSpool, Takeover } from './api';
  import { heldDaten } from './daten.svelte';
  import { grams, lowState } from './format';
  import { heldHost } from './host';
  import ExtLink from './ext-link.svelte';
  import Icon from './icon.svelte';
  import { slotLabel } from './slot-label';
  import { spoolyHref } from './spooly-link';
  import SpoolMark from './spool-mark.svelte';

  const host = heldHost();
  const t = host.t;
  const daten = heldDaten();

  type Step = 'preview' | 'limit' | 'done';

  let step = $state<Step>('preview');
  let preview = $state.raw<Takeover | undefined>(undefined);
  let result = $state.raw<Takeover | undefined>(undefined);
  let chosen = $state.raw<ReadonlySet<string>>(new Set());
  let busy = $state(false);
  let fault = $state.raw<unknown>(undefined);

  const stock = $derived(daten.materials.value);
  const status = $derived(new Map((preview?.spools ?? []).map((r) => [r.materials_id, r.status])));
  const fresh = $derived((stock?.spools ?? []).filter((s) => status.get(s.materials_id) !== 'schon_da'));

  // Vorschau und Plätze laden, sobald die Seite offen ist.
  $effect(() => {
    void daten.placement.load();
    void daten.materials.load();
  });
  $effect(() => {
    if (stock?.available !== true || preview !== undefined) return;
    void daten.routes
      .takeover({ dry_run: true, only_fitting: false })
      .then((r) => {
        preview = r;
        chosen = new Set(
          r.spools.filter((x) => x.status !== 'schon_da').map((x) => x.materials_id),
        );
      })
      .catch((thrown: unknown) => (fault = thrown));
  });

  const printerName = (m: MaterialsSpool): string => {
    const p = daten.placement.value?.printers.find((x) => x.key === m.printer_key);
    if (!p || m.platz === null) return '';

    return `${p.name}, ${slotLabel(t, p, m.platz)}`;
  };

  const fullName = (m: MaterialsSpool): string => {
    const name = m.name.toLowerCase().includes(m.brand.toLowerCase()) ? m.name : `${m.brand} ${m.name}`;

    return name.trim() || m.material;
  };

  const meta = (m: MaterialsSpool): string =>
    [m.material, m.location, printerName(m)].filter(Boolean).join(' · ');

  const toggle = (id: string, on: boolean): void => {
    const next = new Set(chosen);
    if (on) next.add(id);
    else next.delete(id);
    chosen = next;
  };

  const allChosen = $derived(fresh.length > 0 && fresh.every((s) => chosen.has(s.materials_id)));
  const toggleAll = (on: boolean): void => {
    chosen = on ? new Set(fresh.map((s) => s.materials_id)) : new Set();
  };

  /** Fragt Spooly, was von der Auswahl hineinpasst, und übernimmt, wenn alles passt. */
  const proceed = async (): Promise<void> => {
    busy = true;
    fault = undefined;
    const ids = [...chosen];
    try {
      const dry = await daten.routes.takeover({ dry_run: true, only_fitting: false, ids });
      preview = dry;
      if (dry.new > dry.fit && !dry.pro) {
        step = 'limit';

        return;
      }
      await finish(false, ids);
    } catch (thrown) {
      fault = thrown;
    } finally {
      busy = false;
    }
  };

  const finish = async (onlyFitting: boolean, ids: string[]): Promise<void> => {
    try {
      result = await daten.routes.takeover({ dry_run: false, only_fitting: onlyFitting, ids });
      step = 'done';
      host.store.set('takeover-done', '1');
      void daten.spools.load();
      void daten.placement.load();
    } catch (thrown) {
      // Das Limit hat sich seit der Vorschau geändert: noch einmal fragen.
      if (thrown instanceof ApiError && thrown.code === 'FILAMENT_LIMIT_REACHED') {
        preview = await daten.routes.takeover({ dry_run: true, only_fitting: false, ids });
        step = 'limit';

        return;
      }
      throw thrown;
    }
  };

  const onlyFitting = async (): Promise<void> => {
    busy = true;
    fault = undefined;
    try {
      await finish(true, [...chosen]);
    } catch (thrown) {
      fault = thrown;
    } finally {
      busy = false;
    }
  };

  const steps = $derived<Step[]>(
    preview?.pro === false ? ['preview', 'limit', 'done'] : ['preview', 'done'],
  );
  const current = $derived(steps.indexOf(step));

  const withTag = $derived(
    fresh.filter((s) => chosen.has(s.materials_id) && s.tag_uid !== null).length,
  );
</script>

{#snippet listLink({ props }: { props: Record<string, unknown> })}
  <a {...props} href={host.pageHref('spooly')}>{t('takeover.toSpools')}</a>
{/snippet}
{#snippet backLink({ props }: { props: Record<string, unknown> })}
  <a {...props} href={host.pageHref('spooly')}>{t('common.cancel')}</a>
{/snippet}

<div class="flex flex-col gap-5">
  <PageHeader title={t('takeover.title')} />

  <ol class="m-0 flex list-none flex-wrap gap-x-6 gap-y-2 p-0 text-sm">
    {#each steps as name, i (name)}
      <li
        class={[
          'inline-flex items-center gap-2',
          i === current ? 'font-medium' : i < current ? '' : 'text-muted-foreground',
        ]}
        aria-current={i === current ? 'step' : undefined}
      >
        <span
          class={[
            'grid size-5.5 place-items-center rounded-full border text-xs',
            i < current ? 'border-primary bg-primary text-primary-foreground' : '',
            i === current ? 'border-primary text-link' : '',
            i > current ? 'border-border' : '',
          ]}
        >
          {#if i < current}<Icon name="check" class="size-3" />{:else}{formatNumber(i + 1)}{/if}
        </span>
        {t(`takeover.step.${name}`)}
      </li>
    {/each}
  </ol>

  {#if fault}
    <FaultAlert fault={describeFault(fault)} />
  {/if}

  {#if stock && !stock.available}
    <Card>
      <CardContent>
        <EmptyState
          heading={t('takeover.noMaterialsTitle')}
          headingLevel="h2"
          description={t('takeover.noMaterialsText')}
        />
      </CardContent>
    </Card>
  {:else if step === 'preview'}
    {#if preview === undefined}
      {#if !fault}<Skeleton class="h-64 w-full" />{/if}
    {:else}
      <Card>
        <CardContent class="flex flex-col gap-3.5 pt-6">
          <div>
            <p class="text-2xl font-semibold tabular-nums">
              {t('takeover.found', { count: preview.found })}
            </p>
            <p class="text-sm text-muted-foreground tabular-nums">
              {t('takeover.foundSplit', { new: preview.new, existing: preview.existing })}
            </p>
          </div>
          <p class="text-sm text-muted-foreground">{t('takeover.what')}</p>
          {#if stock?.truncated}
            <Alert variant="info">
              <Icon name="info" />
              <AlertDescription>{t('takeover.truncated')}</AlertDescription>
            </Alert>
          {/if}
          {#if fresh.length > 0}
            <label class="flex cursor-pointer items-center gap-3 px-2 py-1.5 pointer-coarse:min-h-touch-target">
              <Checkbox checked={allChosen} onCheckedChange={(on: boolean) => toggleAll(on)} />
              <span class="text-sm text-muted-foreground">
                {t('takeover.chosen', { chosen: chosen.size, total: fresh.length })}
              </span>
            </label>
          {/if}
          <div>
            {#each stock?.spools ?? [] as m (m.materials_id)}
              {@const known = status.get(m.materials_id) === 'schon_da'}
              <label
                class={[
                  'flex items-center gap-3 border-b border-border px-2 py-2.5 last:border-b-0 pointer-coarse:min-h-touch-target',
                  known ? 'opacity-55' : 'cursor-pointer hover:bg-accent',
                ]}
              >
                {#if known}
                  <span class="size-4 shrink-0"></span>
                {:else}
                  <Checkbox
                    checked={chosen.has(m.materials_id)}
                    onCheckedChange={(on: boolean) => toggle(m.materials_id, on)}
                    aria-label={t('takeover.pick', { name: fullName(m) })}
                  />
                {/if}
                <SpoolMark
                  color={m.color ?? undefined}
                  percent={m.full_g ? (m.remaining_g / m.full_g) * 100 : 100}
                  low={lowState(m.remaining_g)}
                  size={28}
                />
                <span class="flex min-w-0 flex-1 flex-col gap-0.5">
                  <span class="text-sm leading-snug font-medium wrap-anywhere">{fullName(m)}</span>
                  <span class="text-xs wrap-anywhere text-muted-foreground">
                    {known ? t('takeover.known') : meta(m)}
                  </span>
                </span>
                <span class="shrink-0 text-base font-medium whitespace-nowrap tabular-nums">
                  {grams(m.remaining_g)}
                </span>
              </label>
            {/each}
          </div>
        </CardContent>
      </Card>
      <div class="flex flex-wrap justify-end gap-2">
        <Button variant="secondary" child={backLink} />
        <Button disabled={chosen.size === 0} pending={busy} onclick={proceed}>
          {t('takeover.go', { count: chosen.size })}
        </Button>
      </div>
    {/if}
  {:else if step === 'limit' && preview}
    <Card>
      <CardContent class="flex max-w-2xl flex-col gap-3.5 pt-6">
        <p class="text-2xl font-semibold tabular-nums">{t('takeover.fits', { count: preview.fit })}</p>
        <p class="text-sm">{t('takeover.limitText', { chosen: preview.new, fit: preview.fit })}</p>
        <p class="text-sm text-muted-foreground">
          {t('takeover.limitHint', { fit: preview.fit, rest: Math.max(0, preview.new - preview.fit) })}
        </p>
        <div class="flex flex-wrap justify-end gap-2">
          <Button variant="secondary" pending={busy} onclick={onlyFitting}>
            {t('takeover.onlyFit', { count: preview.fit })}
          </Button>
          <ExtLink href={spoolyHref(daten, '/benefits')}>{t('takeover.pro')}</ExtLink>
        </div>
      </CardContent>
    </Card>
  {:else if step === 'done' && result}
    {@const left = Math.max(0, (preview?.new ?? 0) - result.created)}
    <Card>
      <CardContent class="flex max-w-2xl flex-col gap-3.5 pt-6">
        <p class="text-2xl font-semibold tabular-nums">{t('takeover.done', { count: result.created })}</p>
        <p class="text-sm">{t('takeover.doneText')}</p>
        <dl class="m-0 grid grid-cols-label-field gap-x-4 gap-y-2 text-sm">
          <dt class="text-muted-foreground">{t('takeover.slotsFilled')}</dt>
          <dd class="m-0 tabular-nums">{formatNumber(result.assigned)}</dd>
          <dt class="text-muted-foreground">{t('takeover.withTag')}</dt>
          <dd class="m-0 tabular-nums">{t('takeover.withTagCount', { count: withTag })}</dd>
          {#if left > 0}
            <dt class="text-muted-foreground">{t('takeover.stillThere')}</dt>
            <dd class="m-0 tabular-nums">{t('takeover.stillThereCount', { count: left })}</dd>
          {/if}
        </dl>
        <div class="flex flex-wrap justify-end gap-2">
          <Button child={listLink} />
        </div>
      </CardContent>
    </Card>
  {/if}
</div>
