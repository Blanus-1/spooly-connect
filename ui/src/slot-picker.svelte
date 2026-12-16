<!--
  "Spule wählen" für einen Platz samt allem, was danach kommt: einsetzen oder
  leeren mit Rückgängig in der Meldung, die Rückfrage bei anderer Farbe und das
  Anlegen einer neuen Spule. Der Reiter am Drucker und der Druckdialog nutzen
  dieselbe Fläche.
-->
<script lang="ts">
  import { ApiError } from '@prusa/connect';
  import { describeFault } from '@prusa/connect-ui/i18n';
  import { ConfirmDialog, toast } from '@prusa/connect-ui/primitives';

  import type { NewSpoolResult, PrinterSlots, Slot, Spool } from './api';
  import ChooseSpoolDialog from './choose-spool-dialog.svelte';
  import { heldDaten } from './daten.svelte';
  import { heldHost } from './host';
  import { slotLabel } from './slot-label';

  let {
    printer,
    slot,
    onclose,
    onfault,
  }: {
    printer: PrinterSlots;
    /** Der Platz, für den gewählt wird. Ohne Platz ist die Fläche zu. */
    slot: Slot | undefined;
    onclose: () => void;
    /** Ein Fehler, den die Fläche nicht selbst zeigt. Ohne Angabe kommt eine Meldung. */
    onfault?: ((thrown: unknown) => void) | undefined;
  } = $props();

  const t = heldHost().t;
  const daten = heldDaten();

  let colorAsk = $state.raw<{ slot: Slot; spool: Spool } | undefined>(undefined);

  const fail = (thrown: unknown): void => {
    if (onfault) onfault(thrown);
    else toast.error(describeFault(thrown).title);
  };

  const spoolName = (number: number | null | undefined, title: string): string =>
    number === null || number === undefined ? title : `#${number} ${title}`;

  const reload = async (): Promise<void> => {
    await Promise.all([daten.placement.load(), daten.spools.load()]);
  };

  const put = async (target: Slot, spool: Spool | null, confirm = false): Promise<void> => {
    const id = target.slot_id;
    if (!id) return;
    const before = target.spool;
    const label = slotLabel(t, printer, target.nr);
    onclose();
    try {
      if (spool) await daten.routes.assign(id, spool.id, confirm);
      else await daten.routes.empty(id);
      await reload();
    } catch (thrown) {
      // Die Farbe passt nicht zur Meldung des Druckers: erst fragen.
      if (spool && thrown instanceof ApiError && thrown.code === 'andere_farbe') {
        colorAsk = { slot: target, spool };
      } else {
        fail(thrown);
      }

      return;
    }
    toast.success(
      spool
        ? t('toast.assigned', { spool: spoolName(spool.number, spool.title), slot: label })
        : t('toast.emptied', { slot: label }),
      {
        action: {
          label: t('common.undo'),
          onClick: () => void undo(id, before, label),
        },
      },
    );
  };

  const undo = async (id: string, before: Slot['spool'], label: string): Promise<void> => {
    try {
      if (before) await daten.routes.assign(id, before.id, true);
      else await daten.routes.empty(id);
      await reload();
      toast.success(t('toast.undone', { slot: label }));
    } catch (thrown) {
      fail(thrown);
    }
  };

  const created = (result: NewSpoolResult): void => {
    const label = slot ? slotLabel(t, printer, slot.nr) : '';
    onclose();
    const name = spoolName(result.number, result.title ?? '');
    if (result.assigned) toast.success(t('toast.created', { spool: name, slot: label }));
    else toast.warning(t('toast.createdNotAssigned', { spool: name }));
  };
</script>

<ChooseSpoolDialog
  {printer}
  {slot}
  {onclose}
  onpick={(spool: Spool | null) => slot && void put(slot, spool)}
  oncreated={created}
/>

<ConfirmDialog
  variant="confirm"
  open={colorAsk !== undefined}
  onOpenChange={(open: boolean) => {
    if (!open) colorAsk = undefined;
  }}
  title={t('color.title')}
  description={t('color.text', { material: colorAsk?.slot.material ?? '' })}
  confirmLabel={t('color.confirm')}
  onConfirm={() => {
    const ask = colorAsk;
    colorAsk = undefined;
    if (ask) void put(ask.slot, ask.spool, true);
  }}
/>
