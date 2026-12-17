'use strict';
let requestNumber = 0, latestDate, oldestDate, editing, saving = false;
const editor = $('#editor'), field = $('#editor textarea'), entryDate = $('#entry');
const today = () => document.body.dataset.today;
const notice = text => { $('#saved').hidden = false; $('#saved').textContent = text; };
function pager(nav, length, size, page, change) {
  nav.replaceChildren();
  const total = Math.ceil(length / size);
  if (total <= 1) return;
  const numbers = element('div', '');
  numbers.className = 'row-actions';
  function add(label, n) {
    const control = button(label, () => change(n));
    control.disabled = n < 0 || n >= total;
    if (n === page) {
      control.setAttribute('aria-current', 'page');
      control.removeAttribute('data-variant');
    }
    numbers.append(control);
  }
  add('‹ 上一页', page - 1);
  for (let n = 0; n < total; n++) {
    if (n === 0 || n === total - 1 || Math.abs(n - page) <= 1) add(String(n + 1), n);
    else if (Math.abs(n - page) === 2) numbers.append(element('span', '…'));
  }
  add('下一页 ›', page + 1);
  nav.append(element('small', '共 ' + length + ' 篇 · 第 ' + (page + 1) + ' / ' + total + ' 页'), numbers);
}

function shift(day, delta) {
  const date = new Date(day + 'T00:00:00Z');
  date.setUTCDate(date.getUTCDate() + delta);
  return date.toISOString().slice(0, 10);
}
let mode = 'all';
let month = 1;
let diaryPage = 0;
const pad = n => String(n).padStart(2, '0');

function setDate(id, value) {
  const input = $('#' + id);
  input.value = value;
  input.dispatchEvent(new Event('change', { bubbles: true }));
}
for (const clear of all('[data-clear]')) {
  clear.onclick = () => setDate(clear.dataset.clear, '');
}
function yearOption(year) {
  const option = element('div', year + ' 年');
  option.setAttribute('role', 'option');
  option.dataset.value = String(year).padStart(4, '0');
  return option;
}
function seedDates() {
  const latest = latestDate || today();
  const current = Number(today().slice(0, 4));
  const year = Number(latest.slice(0, 4));
  const oldest = Number(oldestDate?.slice(0, 4) || year);
  $('#year-options').replaceChildren();
  for (let y = Math.max(year, current) + 1; y >= oldest - 1; y--) {
    $('#year-options').append(yearOption(y));
  }
  $('#year').value = String(year);
  $('#year-select').refresh?.();
  month = Number(latest.slice(5, 7));
  setDate('day', latest);
}
function bounds() {
  const year = $('#year').value;
  const day = $('#day').validity.valid ? $('#day').value : '';
  if (mode === 'year') return [year + '-01-01', year + '-12-31'];
  if (mode === 'month') {
    const first = year + '-' + pad(month) + '-01';
    const last = month === 12 ? year + '-12-31' : shift(year + '-' + pad(month + 1) + '-01', -1);
    return [first, last];
  }
  if (mode === 'week' && day) {
    const weekday = new Date(day + 'T00:00:00Z').getUTCDay() || 7;
    const monday = shift(day, 1 - weekday);
    return [monday, shift(monday, 6)];
  }
  if (mode === 'day') return [day, day];
  if (mode === 'custom') return [$('#start').value, $('#end').value];
  return ['', ''];
}
function moveDate(step) {
  if (mode === 'week' || mode === 'day') {
    const day = $('#day');
    setDate('day', shift(day.validity.valid && day.value || today(), step * (mode === 'week' ? 7 : 1)));
  } else {
    const select = $('#year');
    let year = Number(select.value);
    if (mode === 'year') year += step;
    else {
      month += step;
      if (month > 12) { month = 1; year++; }
      if (month < 1) { month = 12; year--; }
    }
    const value = String(year).padStart(4, '0');
    const list = $('#year-options');
    if (year > Number(list.firstElementChild.dataset.value)) list.prepend(yearOption(year));
    if (year < Number(list.lastElementChild.dataset.value)) list.append(yearOption(year));
    select.value = value;
    $('#year-select').refresh();
  }
  refreshDiary();
}
$('#previous').onclick = () => moveDate(-1);
$('#following').onclick = () => moveDate(1);
for (const control of all('#range button')) {
  control.onclick = () => { mode = control.dataset.mode; refreshDiary(); };
}
for (let i = 1; i <= 12; i++) {
  $('#months').append(button(i + ' 月', () => { month = i; refreshDiary(); }));
}
function refreshDiary() {
  diaryPage = 0;
  journal();
}
// Match SQLite lower()/instr(): a literal, case-insensitive ASCII substring.
function markedText(content, query) {
  const p = element('p', '');
  const fold = s => s.replace(/[A-Z]/g, c => c.toLowerCase());
  const term = fold(query.trim());
  if (!term) { p.textContent = content; return p; }
  const haystack = fold(content);
  let pos = 0;
  for (let at = haystack.indexOf(term); at !== -1; at = haystack.indexOf(term, pos)) {
    p.append(content.slice(pos, at), element('mark', content.slice(at, at + term.length)));
    pos = at + term.length;
  }
  p.append(content.slice(pos));
  return p;
}
async function journal() {
  const seq = ++requestNumber;
  const unit = {year: '年', month: '个月', week: '周', day: '天'}[mode];
  for (const control of all('#range button')) selection(control, control.dataset.mode === mode);
  $('#interval').hidden = !unit;
  if (unit) {
    $('#previous').textContent = mode === 'day' ? '‹ 前一天' : '‹ 上' + unit;
    $('#following').textContent = mode === 'day' ? '后一天 ›' : '下' + unit + ' ›';
  }
  $('#year-field').hidden = !['year', 'month'].includes(mode);
  $('#months').hidden = mode !== 'month';
  all('#months button').forEach((control, i) => selection(control, i + 1 === month));
  $('#anchor-field').hidden = !['day', 'week'].includes(mode);
  $('#week-hint').hidden = mode !== 'week';
  $('#custom').hidden = mode !== 'custom';
  const [start, end] = bounds();
  $('#journal').replaceChildren();
  $('#diary-pages').replaceChildren();
  $('#previous').disabled = start <= '0001-01-01' && Boolean(start);
  $('#following').disabled = end >= '9999-12-31' || end.startsWith('+');
  if (start && end && start > end) {
    $('#count').textContent = '开始日期不能晚于结束日期。';
    return;
  }
  if ((mode === 'day' || mode === 'week') && !start) {
    $('#count').textContent = '请选择日期。';
    return;
  }

  const size = 12;
  const params = new URLSearchParams({ q: $('#query').value, sort: $('#sort').value, page: diaryPage + 1, per_page: size });
  if (start) params.set('start_date', start);
  if (end) params.set('end_date', end);
  try {
    const { items, total } = await request('/private/diaries?' + params);
    if (seq !== requestNumber) return;
    if (!items.length && diaryPage > 0) { diaryPage--; return journal(); }
    const span = mode === 'day' ? start : start || end ? (start || '最早') + ' 至 ' + (end || '最新') : '全部日期';
    $('#count').textContent = span + ' · ' + total + ' 篇';
    if (!total) $('#journal').textContent = '没有符合条件的日记。';
    pager($('#diary-pages'), total, size, diaryPage, n => { diaryPage = n; journal(); $('#count').scrollIntoView(); });
    for (const entry of items) {
      const row = element('section', '');
      const head = element('div', '');
      head.className = 'heading';
      const actions = element('div', '');
      actions.className = 'row-actions';
      actions.append(button('编辑', () => edit(entry), 'outline'), button('删除', () => removeEntry(entry), 'destructive'));
      head.append(element('time', entry.create_date), actions);
      row.append(head, markedText(entry.content, params.get('q')));
      $('#journal').append(row);
    }
  } catch (e) { if (seq === requestNumber) $('#count').textContent = e.message; }
}
$('#period').oninput = refreshDiary;
$('#period').onchange = refreshDiary;
function resetPeriod() {
  mode = 'all';
  $('#query').value = '';
  $('#sort-select').select('desc');
  setDate('start', '');
  setDate('end', '');
  seedDates();
  refreshDiary();
}
$('#clear').onclick = resetPeriod;
submit('#period', refreshDiary);

async function dates() {
  const [latest, oldest] = await Promise.all(['desc','asc'].map(sort => request('/private/diaries?per_page=1&sort=' + sort)));
  latestDate = latest.items[0]?.create_date;
  oldestDate = oldest.items[0]?.create_date;
}
const cache = [null,null];
function store(index, value) {
  cache[index] = value;
  $('#resume').hidden = !cache[1];
  try {
    if (value) localStorage.setItem(drafts[index], JSON.stringify(value));
    else localStorage.removeItem(drafts[index]);
  } catch { notice('本地草稿存储失败，请检查浏览器设置。'); }
}
function countWords() {
  const length = Array.from(field.value.trim()).length;
  $('#words').textContent = length + ' / 10000';
  editor.querySelector('[type="submit"]').disabled = saving || !length || length > 10000;
  $('#entry-choice button').disabled = saving;
  $('#auto-date').disabled = saving || !entryDate.value;
}
function showEntryDate() {
  const next = latestDate === '9999-12-31' ? '' : latestDate ? shift(latestDate, 1) : today();
  $('#entry-summary').textContent = editing?.create_date ||
    (entryDate.value ? '日记正文' : next ? '自动续写 · ' + next : '请选择日期');
}
function edit(entry) {
  if (saving) return;
  if (entry && cache[1] && entry.id !== cache[1].id) {
    if (!confirm('放弃另一篇的编辑草稿？')) return;
    store(1, null);
  }
  editing = entry ? cache[1] || entry : null;
  $('#entry-choice').hidden = Boolean(editing);
  setDate('entry', editing ? '' : cache[0]?.create_date || '');
  showEntryDate();
  field.value = (editing || cache[0])?.content || '';
  editor.hidden = false;
  countWords();
  field.focus();
}
function saveDraft() {
  countWords();
  const draft = editing || { create_date: entryDate.value };
  store(editing ? 1 : 0, { ...draft, content: field.value });
}
field.oninput = saveDraft;
entryDate.oninput = () => {
  showEntryDate();
  saveDraft();
};
$('#auto-date').onclick = () => {
  setDate('entry', '');
  showEntryDate();
  saveDraft();
};
$('#write').onclick = () => edit(null);
$('#resume').onclick = () => edit(cache[1]);
editor.onreset = e => {
  e.preventDefault();
  if (saving || !confirm('放弃当前草稿？')) return;
  store(editing ? 1 : 0, null);
  editor.hidden = true;
};
async function removeEntry(entry) {
  if (saving || !confirm('删除后不再显示，正文仍保留，暂无恢复入口。确定删除？')) return;
  saving = true;
  field.readOnly = true;
  countWords();
  try {
    await request('/private/diaries/' + entry.id, 'DELETE', undefined, { 'If-Match': '"' + entry.version + '"' });
    if (cache[1]?.id === entry.id) store(1, null);
    if (editing?.id === entry.id) editor.hidden = true;
    notice('已删除，不再显示。正文保留，暂无恢复入口。');
    await dates();
    showEntryDate();
    await journal();
  } catch (e) { notice(e.message); }
  finally { saving = false; field.readOnly = false; countWords(); }
}
submit('#editor', async () => {
  if (saving) return;
  saving = true;
  field.readOnly = true;
  countWords();
  try {
    const item = await request('/private/diaries' + (editing ? '/' + editing.id : ''), editing ? 'PATCH' : 'POST',
      { content: field.value, create_date: editing ? undefined : entryDate.value }, editing ? { 'If-Match': '"' + editing.version + '"' } : {});
    store(editing ? 1 : 0, null);
    editor.hidden = true;
    notice('已保存 · ' + item.create_date);
    await dates();
    resetPeriod();
  } catch (e) { notice(e.message); }
  finally { saving = false; field.readOnly = false; countWords(); }
});
async function initDiary() {
  await dates();
  seedDates();
  await journal();
  try { drafts.forEach((k,i) => { cache[i] = JSON.parse(localStorage.getItem(k)); }); }
  catch { notice('无法读取本地草稿。'); }
  $('#resume').hidden = !cache[1];
  if (cache[0]) edit(null);
  else if (cache[1]) edit(cache[1]);
}
initDiary().catch(e => notice(e.message));
