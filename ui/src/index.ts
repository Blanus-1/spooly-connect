// Der Einstieg des Bündels: Connect ruft die Funktion auf, die hier exportiert
// wird, und gibt ihr das Host-Objekt. Jeder Eintrag unten steht auch unter
// ui.contributes in module.yaml, sonst lehnt Connect das Modul ab.
import { defineModule } from '@prusa/connect-ui/slots';

import DashboardCard from './dashboard-card.svelte';
import { holdDaten } from './daten.svelte';
import DeviceCard from './device-card.svelte';
import DeviceHeader from './device-header.svelte';
import DeviceRow from './device-row.svelte';
import DeviceSection from './device-section.svelte';
import DeviceTab from './device-tab.svelte';
import { holdHost } from './host';
import JobCell from './job-cell.svelte';
import JobSection from './job-section.svelte';
import PrintSection from './print-section.svelte';
import SettingsPane from './settings-pane.svelte';
import SpoolyPage from './spooly-page.svelte';
import './styles.css';
import TakeoverPage from './takeover-page.svelte';

export default defineModule((host) => {
  holdHost(host);
  holdDaten(host);

  host.register.page('spooly', SpoolyPage);
  host.register.page('uebernahme', TakeoverPage);
  host.register.settings('connect', SettingsPane);
  host.register.deviceTab('spooly', DeviceTab);
  host.register.deviceHeader('knapp', DeviceHeader);
  host.register.deviceRow('knapp', DeviceRow);
  host.register.deviceCard('wartung', DeviceCard);
  host.register.deviceSection('wartung', DeviceSection);
  host.register.jobColumn('grams', JobCell);
  host.register.jobSection('grams', JobSection);
  host.register.printSection('reicht', PrintSection);
  host.register.card('spooly', DashboardCard);
});
