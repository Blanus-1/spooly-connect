// Bedient die Spooly-Oberfläche in Connect wie eine Person: einen leeren Platz
// antippen und eine Spule wählen, eine neue Spule anlegen (einmal gelingt es,
// einmal scheitert es am Gratis-Limit), eine Wartung erledigen und wieder
// zurücknehmen. Was bei Fake-Spooly ankommt, prüft danach pruefen.sh am
// Protokoll. Läuft nur in der CI (Workflow nightly.yml).
// Umgebung: CONNECT_URL, FAKE_URL, NS, USER_NAME, PASS, OUT.
const fs = require('node:fs');
const path = require('node:path');
const pw = require('playwright');

const base = process.env.CONNECT_URL;
const fake = process.env.FAKE_URL;
const ns = process.env.NS;
const out = process.env.OUT || 'screens';
fs.mkdirSync(out, { recursive: true });

// Alle Drucker aus der Antwort von /api/v1/devices, egal wie sie verpackt ist.
function drucker(baum, liste = []) {
  if (Array.isArray(baum)) baum.forEach((x) => drucker(x, liste));
  else if (baum && typeof baum === 'object') {
    if (baum.kind === 'printer' && baum.id) liste.push(baum);
    else Object.values(baum).forEach((x) => drucker(x, liste));
  }
  return liste;
}

const schritte = [];
async function schritt(page, name, tun) {
  console.log(`-- ${name}`);
  try {
    await tun();
    schritte.push({ name, ok: true });
  } catch (e) {
    schritte.push({ name, ok: false, fehler: String(e.message || e).slice(0, 600) });
    console.error(`FEHLER in "${name}": ${e.message}`);
    await page.screenshot({ path: path.join(out, `fehler-${name.replace(/\W+/g, '-')}.png`) }).catch(() => {});
    // Ein offener Dialog stört den nächsten Schritt.
    await page.keyboard.press('Escape').catch(() => {});
  }
}

async function konto(context, plan, limit) {
  const r = await context.request.post(`${fake}/fake/konto`, { data: { plan, limit } });
  if (!r.ok()) throw new Error(`Konto setzen: ${r.status()}`);
}

(async () => {
  const browser = await pw.chromium.launch();
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: 'dark', locale: 'en-US' });
  await context.addInitScript(() => localStorage.setItem('theme', 'dark'));
  const login = await context.request.post(base + '/api/v1/auth/login', {
    data: { username: process.env.USER_NAME, password: process.env.PASS },
  });
  if (!login.ok()) throw new Error('Login: ' + login.status());
  const liste = drucker(await (await context.request.get(base + '/api/v1/devices')).json());
  const mmu = liste.find((d) => /mk4s/i.test(d.model || '') || /mk4s/i.test(d.name || ''));
  if (!mmu) throw new Error('Kein MK4S unter den Druckern');

  const page = await context.newPage();
  const tab = `${base}/printers/${mmu.id}/${ns}.spooly`;
  const warten = { timeout: 20000 };

  await schritt(page, 'leeren-platz-antippen', async () => {
    await page.goto(tab, { waitUntil: 'domcontentloaded' });
    await page.getByText('#48').first().waitFor(warten);
    await page.getByRole('button', { name: 'Empty', exact: true }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByText('Spool for Slot 5').waitFor(warten);
    await page.screenshot({ path: path.join(out, 'dialog-spule-waehlen-leer.png') });
    await dialog.getByRole('button', { name: /#61/ }).click();
    await page.getByText(/is now in Slot 5/).waitFor(warten);
    await page.getByText('Prusament PLA Lipstick Red').first().waitFor(warten);
  });

  await schritt(page, 'neue-spule-anlegen', async () => {
    await page.goto(tab, { waitUntil: 'domcontentloaded' });
    await page.getByText('#61').first().waitFor(warten);
    await page.getByRole('button', { name: 'Spool not assigned in Spooly' }).first().click();
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('button', { name: /Create a new spool/ }).click();
    await dialog.getByLabel('Name', { exact: true }).fill('E2E Spule');
    await dialog.getByRole('button', { name: 'Red', exact: true }).click();
    await dialog.getByLabel('Remaining weight').fill('700');
    await page.screenshot({ path: path.join(out, 'dialog-neue-spule.png') });
    await dialog.getByRole('button', { name: 'Create and put in' }).click();
    await page.getByText(/is now in Slot 3/).waitFor(warten);
  });

  await schritt(page, 'gratis-limit', async () => {
    // Das Gratis-Konto ist voll: Anlegen scheitert, die Fläche zeigt es als eigenen Zustand.
    await konto(context, 'free', 6);
    await page.goto(tab, { waitUntil: 'domcontentloaded' });
    await page.getByText('#63').first().waitFor(warten);
    await page.getByRole('button', { name: 'Spool not assigned in Spooly' }).first().click();
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('button', { name: /Create a new spool/ }).click();
    await dialog.getByRole('button', { name: 'Blue', exact: true }).click();
    await dialog.getByLabel('Remaining weight').fill('300');
    await dialog.getByRole('button', { name: 'Create and put in' }).click();
    await dialog.getByText(/Free account full, 6 of 6/).waitFor(warten);
    await page.screenshot({ path: path.join(out, 'dialog-gratis-voll.png') });
    await page.keyboard.press('Escape');
  });
  await konto(context, 'pro', 20).catch((e) => console.error(e.message));

  await schritt(page, 'wartung-erledigt-und-zurueck', async () => {
    await page.goto(`${base}/printers/${mmu.id}`, { waitUntil: 'domcontentloaded' });
    await page.getByText('Riemen spannen').first().waitFor(warten);
    await page.getByRole('button', { name: 'Done', exact: true }).first().click();
    await page.getByText(/Riemen spannen is done/).waitFor(warten);
    await page.getByRole('button', { name: 'Undo', exact: true }).click();
    await page.getByText('The task is open again').waitFor(warten);
  });

  fs.writeFileSync(path.join(out, 'bedienen.json'), JSON.stringify(schritte, null, 2));
  await browser.close();
  const schlecht = schritte.filter((s) => !s.ok);
  if (schlecht.length) {
    console.error('Gescheitert: ' + schlecht.map((s) => s.name).join(', '));
    process.exit(1);
  }
  console.log(`${schritte.length} Schritte ok`);
})().catch((e) => {
  console.error(e);
  process.exit(1);
});
