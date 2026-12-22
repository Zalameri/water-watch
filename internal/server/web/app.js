'use strict';
// Water Watch UI. Everything user-supplied is inserted with textContent (never innerHTML).

const $ = (id) => document.getElementById(id);
const nf = new Intl.NumberFormat('ar-SA-u-nu-latn', { maximumFractionDigits: 3 });
const ERRORS = {
  bad_date: 'اكتبي التاريخ بشكل صحيح.',
  future_date: 'التاريخ في المستقبل.',
  bad_value: 'القراءة لازم تكون رقم من 0 إلى 10,000,000.',
  not_monotone: 'العداد يزيد دائماً: هذي القراءة ما تتناسب مع القراءات اللي قبلها وبعدها.',
  duplicate: 'عندك قراءة بنفس التاريخ.',
  bad_row: 'السطر لازم يحتوي تاريخاً وقراءة.',
  bad_json: 'ما قدرت أقرأ البيانات.',
  not_empty: 'البيانات التجريبية تتحمّل فقط إذا ما عندك قراءات.',
};

async function api(method, path, body) {
  const res = await fetch(path, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  });
  if (res.status === 204) return null;
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw Object.assign(new Error(data.error || 'error'), { code: data.code });
  return data;
}

function el(tag, text, cls) {
  const e = document.createElement(tag);
  if (text !== undefined) e.textContent = text;
  if (cls) e.className = cls;
  return e;
}

const iso = (d) => `\u2066${d}\u2069`; // keep dates left-to-right inside Arabic text

function findingText(f) {
  switch (f.type) {
    case 'spike':
      return {
        title: 'يوم أو فترة استهلاك مرتفع',
        body: `بين ${iso(f.from)} و${iso(f.to)} كان الاستهلاك ${nf.format(f.perDay)} م³ باليوم، والمعتاد عندك ${nf.format(f.baseline)}. ` +
          'إذا كان عندك ضيوف أو غسيل كثير فهذا طبيعي، وإلا راجعي الصنابير والخزان.',
        warn: true,
      };
    case 'sustained_rise':
      return {
        title: 'ارتفاع مستمر: احتمال تسريب',
        body: `من ${iso(f.from)} والاستهلاك ثابت على ${nf.format(f.perDay)} م³ باليوم، والمعتاد قبلها ${nf.format(f.baseline)}. ` +
          'الاستهلاك اللي يبقى مرتفع بدون ما ينزل علامة على تسريب (حنفية تقطر أو سيفون يسرّب). اقفلي كل الصنابير وشوفي هل العداد يتحرك.' +
          (f.extraMonthly > 0 ? ` لو استمر هالارتفاع فهو يزيد حوالي ${nf.format(f.extraMonthly)} م³ على فاتورة الشهر.` : ''),
        warn: true,
      };
    default:
      return { title: 'ملاحظة', body: '', warn: false };
  }
}

function renderSummary(a, price) {
  const box = $('summary');
  box.replaceChildren();
  const cards = [
    ['متوسط اليوم', a.summary.avgPerDay ? `${nf.format(a.summary.avgPerDay)} م³` : '—'],
    ['تقدير الشهر', a.summary.monthlyEstimate ? `${nf.format(a.summary.monthlyEstimate)} م³` : '—'],
  ];
  if (a.monthlyCost !== undefined && price) cards.push(['تكلفة الشهر التقريبية', nf.format(a.monthlyCost)]);
  for (const [label, value] of cards) {
    const c = el('div', undefined, 'card');
    c.append(el('b', value), el('span', label));
    box.append(c);
  }
}

function renderFindings(a) {
  const ul = $('findings');
  ul.replaceChildren();
  if (!a.enough) {
    const need = a.minReadings;
    ul.append(el('li', `أحتاج ${need} قراءات على الأقل عشان أحكم (عندك ${a.summary.readings}).`));
    return;
  }
  if (a.findings.length === 0) {
    ul.append(el('li', 'استهلاكك ثابت ومرتّب، ما لقيت شي غريب. ✅'));
    return;
  }
  for (const f of a.findings) {
    const t = findingText(f);
    const li = el('li', undefined, t.warn ? 'warn' : '');
    li.append(el('strong', t.title), el('span', t.body));
    ul.append(li);
  }
}

function renderChart(a) {
  const box = $('chart');
  box.replaceChildren();
  const iv = a.intervals;
  if (iv.length === 0) { box.append(el('p', 'الرسم يظهر بعد قراءتين.')); return; }
  const W = 360, H = 180, padL = 8, padB = 22, padT = 8;
  const max = Math.max(...iv.map((x) => x.perDay)) || 1;
  const bw = (W - padL * 2) / iv.length;
  const NS = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(NS, 'svg');
  svg.setAttribute('viewBox', `0 0 ${W} ${H}`);
  svg.setAttribute('role', 'img');
  svg.setAttribute('aria-label', 'أعمدة الاستهلاك اليومي بين القراءات');
  const flagged = (x) => a.findings.some((f) => x.from >= f.from && x.to <= f.to);
  iv.forEach((x, i) => {
    const h = ((H - padB - padT) * x.perDay) / max;
    const r = document.createElementNS(NS, 'rect');
    r.setAttribute('x', String(padL + i * bw + 1));
    r.setAttribute('y', String(H - padB - h));
    r.setAttribute('width', String(Math.max(bw - 2, 1)));
    r.setAttribute('height', String(h));
    r.setAttribute('class', flagged(x) ? 'bar alert' : 'bar');
    const title = document.createElementNS(NS, 'title');
    title.textContent = `${x.from} → ${x.to}: ${nf.format(x.perDay)} م³/يوم`;
    r.append(title);
    svg.append(r);
  });
  if (a.summary.baseline > 0) {
    // dashed line at the usual daily use, so a flagged bar is visibly above "normal"
    const by = H - padB - ((H - padB - padT) * a.summary.baseline) / max;
    const base = document.createElementNS(NS, 'line');
    base.setAttribute('x1', '0'); base.setAttribute('x2', String(W));
    base.setAttribute('y1', String(by)); base.setAttribute('y2', String(by));
    base.setAttribute('class', 'baseline');
    base.setAttribute('data-testid', 'baseline');
    svg.append(base);
  }
  const axis = document.createElementNS(NS, 'line');
  axis.setAttribute('x1', '0'); axis.setAttribute('x2', String(W));
  axis.setAttribute('y1', String(H - padB)); axis.setAttribute('y2', String(H - padB));
  axis.setAttribute('class', 'axis');
  svg.append(axis);
  for (const [txt, x, anchor] of [[iv[0].from, padL, 'start'], [iv[iv.length - 1].to, W - padL, 'end']]) {
    const t = document.createElementNS(NS, 'text');
    t.setAttribute('x', String(x)); t.setAttribute('y', String(H - 6));
    t.setAttribute('text-anchor', anchor); t.setAttribute('class', 'tick');
    t.textContent = txt;
    svg.append(t);
  }
  box.append(svg);
  if (a.summary.baseline > 0) {
    const cap = el('p', `الخط المتقطع = استهلاكك المعتاد (${nf.format(a.summary.baseline)} م³ باليوم). الأعمدة الحمراء أعلى منه بشكل غير عادي.`, 'chart-note');
    cap.dir = 'rtl';
    box.append(cap);
  }
}

function renderReadings(list) {
  const ul = $('readings');
  ul.replaceChildren();
  if (list.length === 0) { ul.append(el('li', 'ما في قراءات بعد.')); return; }
  for (const r of [...list].reverse()) {
    const li = el('li');
    li.append(el('span', `${iso(r.date)}  —  ${nf.format(r.value)} م³${r.demo ? ' (تجريبي)' : ''}`));
    const b = el('button', '✕', 'del');
    b.type = 'button';
    b.setAttribute('aria-label', `احذفي قراءة ${r.date}`);
    b.addEventListener('click', async () => { await api('DELETE', `/api/readings/${r.id}`); refresh(); });
    li.append(b);
    ul.append(li);
  }
}

function getPrice() {
  const v = parseFloat($('price').value);
  return Number.isFinite(v) && v > 0 ? v : 0;
}

async function refresh() {
  try {
    const price = getPrice();
    const [a, list] = await Promise.all([api('GET', '/api/analysis' + (price ? `?price=${price}` : '')), api('GET', '/api/readings')]);
    $('offline').hidden = true;
    $('demo-banner').hidden = !a.demo;
    $('load-demo').hidden = list.length > 0;
    renderSummary(a, price);
    renderFindings(a);
    renderChart(a);
    renderReadings(list);
  } catch (e) {
    $('offline').hidden = false;
  }
}

$('add-form').addEventListener('submit', async (ev) => {
  ev.preventDefault();
  const msg = $('form-msg');
  msg.textContent = '';
  const date = $('date').value;
  const value = parseFloat($('value').value);
  if (!date || !Number.isFinite(value)) { msg.textContent = 'اكتبي التاريخ والقراءة.'; return; }
  try {
    await api('POST', '/api/readings', { date, value });
    $('value').value = '';
    refresh();
  } catch (e) {
    msg.textContent = ERRORS[e.code] || 'صار خطأ، جرّبي مرة ثانية.';
  }
});

$('load-demo').addEventListener('click', async () => { try { await api('POST', '/api/demo'); } catch (e) { $('form-msg').textContent = ERRORS[e.code] || ''; } refresh(); });
$('clear-demo').addEventListener('click', async () => { await api('DELETE', '/api/demo'); refresh(); });
$('csv-file').addEventListener('change', async (ev) => {
  const file = ev.target.files[0];
  const msg = $('import-msg');
  msg.textContent = '';
  if (!file) return;
  try {
    const res = await fetch('/api/readings/import', { method: 'POST', headers: { 'Content-Type': 'text/csv' }, body: await file.text() });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) { msg.textContent = data.code === 'too_big' || data.code === 'too_many_rows' ? 'الملف كبير: الحد 256 كيلوبايت و5000 سطر.' : 'ما قدرت أستورد الملف.'; return; }
    const lines = data.skippedRows.map((r) => `سطر ${r.line}: ${ERRORS[r.code] || 'سطر غير صالح.'}`);
    msg.textContent = `تم استيراد ${data.imported} قراءة` + (data.skipped ? `، وتخطّيت ${data.skipped}. ${lines.join(' ')}` : '.');
    refresh();
  } catch (e) {
    msg.textContent = 'ما قدرت أستورد الملف.';
  } finally {
    ev.target.value = '';
  }
});
$('price').addEventListener('change', () => { try { localStorage.setItem('ww-price', $('price').value); } catch (e) { /* storage may be blocked */ } refresh(); });

(function init() {
  $('date').value = new Date().toLocaleDateString('en-CA'); // YYYY-MM-DD in local time
  try { const p = localStorage.getItem('ww-price'); if (p) $('price').value = p; } catch (e) { /* ignore */ }
  if ('serviceWorker' in navigator) navigator.serviceWorker.register('/sw.js').catch(() => {});
  refresh();
})();

// Night test: stateless, nothing is saved. Two meter readings with every tap closed.
const NIGHT = {
  none: { warn: false, text: () => 'العداد ما تحرّك. ما فيه علامة على تسريب في هذي الفترة.' },
  slight: { warn: false, text: (r) => `تحرّك قليلاً (${nf.format(r.litres)} لتر). غالباً تقريب العداد أو سيفون يستقر، أعيدي الاختبار لفترة أطول للتأكد.` },
  possible_leak: { warn: true, text: (r) => `العداد تحرّك ${nf.format(r.litres)} لتر (${nf.format(r.litresPerHour)} لتر بالساعة) والصنابير مقفلة. افحصي السيفونات والحنفيات وعوامة الخزان. لو استمر هذا الجريان شهر كامل يضيع حوالي ${nf.format(r.monthlyWasteM3)} م³.` },
  likely_leak: { warn: true, text: (r) => `جريان واضح: ${nf.format(r.litresPerHour)} لتر بالساعة بدون استخدام. غالباً تسريب أو عوامة خزان عالقة. لو استمر شهر كامل يضيع حوالي ${nf.format(r.monthlyWasteM3)} م³.` },
};
const CHECKS = {
  toilet: 'السيفون: ضعي نقطة لون أكل في خزان السيفون وانتظري 15 دقيقة بدون ما تسحبين؛ لو اللون نزل للمرحاض فيه تسريب.',
  tank_float: 'عوامة خزان الماء (السطح أو الأرضي): لو ما تقفل والماء يفيض أو يعبّي باستمرار فهي عالقة.',
  taps: 'الحنفيات والخراطيم: افحصي قطرات تحت الأحواض ووصلات الغسالة وسخان الماء.',
  outdoor: 'خارج البيت: خرطوم الحديقة، حنفية الغسيل، المسبح أو أنبوب ظاهر تحت الأرض (رطوبة أو بقعة خضراء بدون سبب).',
};
function renderChecks(out, checks) {
  if (!checks || !checks.length) return;
  const ul = document.createElement('ul');
  for (const c of checks) {
    if (!CHECKS[c]) continue;
    const li = document.createElement('li');
    li.textContent = CHECKS[c];
    ul.appendChild(li);
  }
  out.appendChild(ul);
}
$('night-form').addEventListener('submit', async (ev) => {
  ev.preventDefault();
  const out = $('night-result');
  const body = { start: $('night-start').valueAsNumber, end: $('night-end').valueAsNumber, hours: $('night-hours').valueAsNumber };
  out.hidden = false;
  out.className = 'notice';
  if (![body.start, body.end, body.hours].every(Number.isFinite)) { out.textContent = 'اكتبي القراءتين وعدد الساعات.'; return; }
  try {
    const r = await api('POST', '/api/night-test', body);
    const info = NIGHT[r.status];
    out.textContent = info.text(r);
    renderChecks(out, r.checks);
    out.className = info.warn ? 'notice warn' : 'notice';
  } catch (e) {
    out.className = 'notice warn';
    out.textContent = e.code === 'bad_night_test'
      ? 'القراءة الثانية لازم تكون أكبر أو تساوي الأولى، والفترة بين ساعة و24 ساعة.'
      : 'ما قدرت أفحص، جرّبي مرة ثانية.';
  }
});
