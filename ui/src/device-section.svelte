<!--
  Am Fuß der Druckerseite (Reiter Status): die nächsten Wartungen aus dem
  Wartungsbuch von Spooly, fällige zuerst. Überfällig trägt einen gelben Kopf
  und einen Knopf "Erledigt". Erledigt landet mit Rückgängig in der Meldung.
  Connect kennt keine Druckstunden des Druckers, Spooly zählt sie ab dem ersten
  Druck, den es von hier bekommt.
-->
<script lang="ts">
  import { describeFault, formatNumber } from '@prusa/connect-ui/i18n';
  import { Button, Card, CardContent, toast } from '@prusa/connect-ui/primitives';

  import type { MaintTask } from './api';
  import { heldDaten } from './daten.svelte';
  import { heldHost } from './host';
  import ExtLink from './ext-link.svelte';
  import Icon from './icon.svelte';
  import { spoolyHref } from './spooly-link';
  import SpoolMark from './spool-mark.svelte';

  let { deviceId }: { deviceId: string } = $props();

  const t = heldHost().t;
  const daten = heldDaten();

  // Wie viele Aufgaben die Fläche zeigt, der Rest steht in Spooly.
  const SHOWN = 4;

  $effect(() => {
    void daten.maintenance.ensure(15_000);
  });

  const entry = $derived(daten.maintenance.value?.printers[deviceId]);
  const tasks = $derived(entry?.tasks ?? []);
  const overdue = $derived(tasks.filter((x) => x.status === 'due'));
  const shown = $derived(tasks.slice(0, SHOWN));
  const firstDue = $derived(shown.find((x) => x.status === 'due')?.id);

  let busy = $state<string | undefined>(undefined);

  // "3 Druckstunden": die Einheit trägt das Maß der Aufgabe.
  const unit = (task: MaintTask, value: number): string =>
    t(`maint.unit.${task.metric}`, { count: Math.max(0, Math.ceil(Math.abs(value))) });

  const when = (task: MaintTask): string => {
    if (task.remaining < 0) return t('maint.overdue', { amount: unit(task, task.remaining) });
    if (task.status === 'ok') return t('maint.in', { amount: unit(task, task.remaining) });

    return t('maint.dueIn', { amount: unit(task, task.remaining) });
  };

  const done = async (task: MaintTask): Promise<void> => {
    if (busy) return;
    busy = task.id;
    try {
      const result = await daten.routes.done(task.id);
      await daten.maintenance.load();
      toast.success(t('maint.doneToast', { name: task.name }), {
        action: {
          label: t('common.undo'),
          onClick: () => void undo(result.change_id),
        },
      });
    } catch (thrown) {
      toast.error(describeFault(thrown).title);
    } finally {
      busy = undefined;
    }
  };

  const undo = async (changeId: number): Promise<void> => {
    try {
      await daten.routes.undoChange(changeId);
      await daten.maintenance.load();
      toast.success(t('maint.undone'));
    } catch (thrown) {
      toast.error(describeFault(thrown).title);
    }
  };
</script>

{#if entry}
  <Card>
    <CardContent class="flex flex-col gap-4 pt-6">
      {#if overdue.length > 0}
        <div
          class="flex items-center gap-2 rounded-sm bg-warning px-3 py-2 text-sm font-semibold text-warning-foreground"
        >
          <Icon name="alert" />
          {overdue.length === 1 && overdue[0]
            ? t('maint.headOne', { name: overdue[0].name })
            : t('maint.headMany', { count: overdue.length })}
        </div>
      {/if}

      <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <span class="inline-flex items-center gap-2 text-base font-semibold">
          <SpoolMark empty size={22} />
          {t('maint.title')}
        </span>
        <ExtLink href={spoolyHref(daten, '/maintenance')}>{t('maint.open')}</ExtLink>
      </div>

      {#if !entry.has_plan}
        <p class="text-sm">{t('maint.noPlan')}</p>
        <div><ExtLink href={spoolyHref(daten, '/maintenance')}>{t('maint.createPlan')}</ExtLink></div>
      {:else}
        <div>
          {#each shown as task (task.id)}
            <div
              class="flex items-center gap-3 border-b border-border px-1 py-2.5 last:border-b-0 pointer-coarse:min-h-touch-target"
            >
              <span class="flex min-w-0 flex-1 flex-col gap-0.5">
                <span class="text-sm leading-snug font-medium wrap-anywhere">{task.name}</span>
                <span class="text-xs text-muted-foreground">
                  {t('maint.every', { amount: unit(task, task.interval) })}
                </span>
              </span>
              <span
                class={[
                  'shrink-0 text-end text-sm',
                  task.status === 'due' && 'font-semibold text-warning-text dark:text-warning',
                  task.status === 'soon' && 'font-semibold',
                  task.status === 'ok' && 'text-muted-foreground',
                ]}>{when(task)}</span
              >
              {#if task.status !== 'ok'}
                <Button
                  size="control"
                  variant={task.id === firstDue ? 'default' : 'secondary'}
                  pending={busy === task.id}
                  onclick={() => void done(task)}>{t('maint.done')}</Button
                >
              {/if}
            </div>
          {/each}
        </div>
        {#if tasks.length > SHOWN}
          <p class="text-xs text-muted-foreground">
            {t('maint.more', { count: tasks.length - SHOWN })}
          </p>
        {/if}

        <div class="flex items-baseline justify-between gap-3 border-t border-border pt-3 text-sm">
          <span class="text-muted-foreground">
            {entry.hours_confirmed ? t('maint.hours') : t('maint.hoursSince')}
          </span>
          <span class="font-semibold tabular-nums"
            >{t('maint.hoursValue', { hours: formatNumber(entry.hours, { maximumFractionDigits: 0 }) })}</span
          >
        </div>
        <p class="text-xs text-muted-foreground">
          {entry.hours_confirmed ? t('maint.hoursNoteConfirmed') : t('maint.hoursNote')}
          <ExtLink href={spoolyHref(daten, '/maintenance')}>{t('maint.hoursSet')}</ExtLink>
        </p>
      {/if}
    </CardContent>
  </Card>
{/if}
