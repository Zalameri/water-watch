// Browser smoke test at phone width (360 px), against the real Go server with a throw-away database.
// Run from the project folder: npm ci && npx playwright install chromium && npm run e2e   (needs Go too)
import { spawn, execFileSync } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import net from 'node:net';
import assert from 'node:assert/strict';
import { chromium } from 'playwright';

const tmp = mkdtempSync(join(tmpdir(), 'waterwatch-e2e-'));
const bin = join(tmp, 'water-watch');
execFileSync('go', ['build', '-o', bin, './cmd/water-watch'], { stdio: 'inherit' });

const port = await new Promise((resolve) => {
  const s = net.createServer();
  s.listen(0, '127.0.0.1', () => { const p = s.address().port; s.close(() => resolve(p)); });
});
const url = `http://127.0.0.1:${port}/`;
const server = spawn(bin, ['-addr', `127.0.0.1:${port}`, '-db', join(tmp, 'e2e.db')], { stdio: 'inherit' });
for (let i = 0; ; i++) {
  try { if ((await fetch(url)).ok) break; } catch { /* not up yet */ }
  if (i > 50) throw new Error('server did not start');
  await new Promise((r) => setTimeout(r, 100));
}

const browser = await chromium.launch(process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH, args: ['--no-sandbox'] } : {});
const page = await (await browser.newContext({ viewport: { width: 360, height: 800 } })).newPage();
const errors = [];
page.on('pageerror', (e) => errors.push(e.message));
page.on('console', (m) => { if (m.type() === 'error' && !m.text().includes('status of 422')) errors.push(m.text()); }); // 422 = backwards reading, refused on purpose

let failed = false;
try {
  await page.goto(url);
  assert.ok(await page.locator('h1').innerText(), 'the page has a title');

  // 1. Demo data produces a chart and at least one finding.
  await page.getByRole('button', { name: 'جرّبي ببيانات تجريبية' }).click();
  await page.locator('#demo-banner').waitFor({ state: 'visible' });
  assert.ok((await page.locator('#findings li').count()) >= 1, 'demo data shows at least one finding');
  assert.ok((await page.locator('#readings .del').count()) > 30, 'demo readings are listed');

  // 2. No sideways scrolling at 360 px.
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  assert.ok(overflow <= 0, `page scrolls sideways by ${overflow}px at 360px`);

  // 3. Clearing demo data empties the list again.
  await page.locator('#clear-demo').click();
  await page.locator('#demo-banner').waitFor({ state: 'hidden' });
  await page.locator('#readings .del').first().waitFor({ state: 'detached' });
  assert.equal(await page.locator('#readings .del').count(), 0, 'demo rows are removed');

  // 4. A real reading is saved, survives a reload, and a backwards reading is refused.
  await page.locator('#date').fill('2026-01-01');
  await page.locator('#value').fill('100.500');
  await page.getByRole('button', { name: 'حفظ القراءة' }).click();
  await page.locator('#readings .del').first().waitFor();
  await page.reload();
  assert.equal(await page.locator('#readings .del').count(), 1, 'the saved reading survives a reload');
  await page.locator('#date').fill('2026-01-05');
  await page.locator('#value').fill('90');
  await page.getByRole('button', { name: 'حفظ القراءة' }).click();
  await page.waitForFunction(() => document.getElementById('form-msg').textContent.trim().length > 0);
  assert.equal(await page.locator('#readings .del').count(), 1, 'a backwards meter reading is not saved');

  // 5. The night test answers (about 25 L/h is clearly a leak) and lists where to look first.
  await page.locator('#night-start').fill('100');
  await page.locator('#night-end').fill('100.2');
  await page.locator('#night-hours').fill('8');
  await page.locator('#night-form button[type=submit]').click();
  await page.locator('#night-result li').first().waitFor();
  assert.ok((await page.locator('#night-result').innerText()).length > 10, 'night test shows a result');
  assert.ok((await page.locator('#night-result li').count()) >= 1, 'a leak result lists where to look first');

  assert.deepEqual(errors, [], `browser errors: ${errors.join(' | ')}`);
  console.log('e2e smoke test passed');
} catch (e) {
  failed = true;
  console.error(e);
} finally {
  await browser.close();
  server.kill();
  rmSync(tmp, { recursive: true, force: true });
}
process.exit(failed ? 1 : 0);
