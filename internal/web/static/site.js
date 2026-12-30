'use strict';
const $ = s => document.querySelector(s);
const all = s => Array.from(document.querySelectorAll(s));
function element(tag, text) {
  const el = document.createElement(tag);
  el.textContent = text;
  return el;
}
function button(text, action, variant = 'ghost') {
  const el = element('button', text);
  el.className = 'btn';
  el.type = 'button';
  el.dataset.variant = variant;
  el.onclick = action;
  return el;
}
function selection(el, selected) {
  el.dataset.variant = selected ? 'secondary' : 'ghost';
  el.setAttribute('aria-pressed', String(selected));
}
// submit handles every form matching selector; each reports in its own output.
function submit(selector, action) {
  for (const form of all(selector)) handle(form, action);
}
function handle(form, action) {
  form.onsubmit = async event => {
    event.preventDefault();
    if (form.dataset.busy) return;
    form.dataset.busy = '1';
    const done = busy(event.submitter || form.querySelector('button:not([type]), button[type=submit]'));
    try { await action(form, Object.fromEntries(new FormData(form))); }
    catch (error) {
      const out = form.querySelector('output');
      if (out) out.textContent = error.message;
      else alert(error.message);
    } finally { delete form.dataset.busy; done(); }
  };
}
// busy shows a spinner on the button while its request runs. The page keeps
// it when the request ends in a reload, so the button never flashes back.
let reloading = false;
function reload() {
  reloading = true;
  location.reload();
}
function busy(el) {
  if (!el) return () => {};
  const disabled = el.disabled;
  const icon = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  icon.setAttribute('class', 'spinner');
  icon.setAttribute('viewBox', '0 0 24 24');
  icon.setAttribute('aria-hidden', 'true');
  const arc = document.createElementNS('http://www.w3.org/2000/svg', 'path');
  arc.setAttribute('d', 'M21 12a9 9 0 1 1-6.2-8.6');
  arc.setAttribute('fill', 'none');
  arc.setAttribute('stroke', 'currentColor');
  arc.setAttribute('stroke-width', '2.5');
  arc.setAttribute('stroke-linecap', 'round');
  icon.append(arc);
  el.prepend(icon);
  el.disabled = true;
  el.setAttribute('aria-busy', 'true');
  return () => {
    if (reloading) return;
    icon.remove();
    el.disabled = disabled;
    el.removeAttribute('aria-busy');
  };
}
async function request(url, method = 'GET', data, headers = {}) {
  const opts = { method, headers: { ...headers, 'X-CSRF-Token': document.body.dataset.csrf } };
  if (data instanceof URLSearchParams || data instanceof File) opts.body = data;
  else if (data !== undefined) {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(data);
  }
  let res, payload;
  try {
    res = await fetch(url, opts);
    if (res.status === 204) return;
    payload = await res.json();
  } catch {
    throw Error(method === 'GET' ? '读取失败。' : '写入结果未知，请先核实记录，不要直接重试。');
  }
  if (!res.ok) {
    // The count refreshes on public pages too; an expired session must not take the reader away.
    const background = url === '/private/comments/pending' && !$('#tabs');
    if (res.status === 401 && url.startsWith('/private/') && !background) location.assign('/login?next=' + location.pathname.slice(1));
    if (res.status === 403 && payload.error === 'password_change_required') location.assign('/admin');
    const msg = { 413: '图片超过 10 MiB。', 401: '验证失败。如验证码已用，请等待下一组并重新登录。', 403: '请求验证失败，请刷新页面。', 412: '记录已更新，请先核对最新内容。', 404: '记录不存在。', 409: '操作冲突，原数据未被替换。', 429: '请稍后再试。' };
    if (res.status === 409 && url === '/private/diaries' && method === 'POST') {
      throw Error(data.create_date ? data.create_date + ' 已有日记，请换一个日期。' : '无法继续推算日期，请手动选择日期。');
    }
    if (payload.error && [400, 409].includes(res.status) && url.startsWith('/private/phrases')) throw Error(payload.error);
    if (res.status === 409 && url === '/private/refresh') throw Error('刷新失败，网站仍是上一版：' + payload.error);
    throw Error(msg[res.status] || payload.error || '请求失败');
  }
  return payload.data;
}
$('#theme').onclick = () => {
  const dark = document.documentElement.classList.toggle('dark');
  try { localStorage.setItem('memento.theme', dark ? 'dark' : 'light'); } catch {}
};
$('#find').onclick = () => { $('#search').showModal(); $('#search input').focus(); };
document.addEventListener('keydown', e => {
  if ((e.metaKey || e.ctrlKey) && e.key === 'k') { e.preventDefault(); $('#find').click(); }
});
// pending refreshes every count of comments to moderate. Pages arrive with the
// current count, so a failure leaves the last known one in place.
async function pending() {
  const data = await request('/private/comments/pending');
  for (const el of all('[data-pending]')) {
    el.textContent = data.pending || '';
    el.hidden = !data.pending;
  }
  return data;
}
const drafts = ['memento.diary.new', 'memento.diary.edit', 'memento.phrase'];
if ($('#account')) {
  // Opens on hover where there is a pointer, and on click, tap or keyboard everywhere.
  const root = $('#account-menu'), trigger = $('#account'), panel = root.querySelector('[data-popover]');
  const items = () => all('#account-items [role=menuitem]');
  let timer;
  const show = open => {
    clearTimeout(timer);
    trigger.setAttribute('aria-expanded', String(open));
    panel.setAttribute('aria-hidden', String(!open));
    panel.inert = !open;
  };
  show(false);
  // Touch sends no hover; a tap goes through the click handler.
  root.addEventListener('pointerenter', e => { if (e.pointerType === 'mouse') show(true); });
  root.addEventListener('pointerleave', e => {
    if (e.pointerType === 'mouse' && !root.contains(document.activeElement)) timer = setTimeout(() => show(false), 200);
  });
  trigger.onclick = () => show(trigger.getAttribute('aria-expanded') !== 'true');
  root.addEventListener('keydown', e => {
    const list = items(), at = list.indexOf(document.activeElement);
    if (e.key === 'Escape' && trigger.getAttribute('aria-expanded') === 'true') { e.stopPropagation(); show(false); trigger.focus(); }
    else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      show(true);
      const step = e.key === 'ArrowDown' ? 1 : -1;
      list[at < 0 ? (step > 0 ? 0 : list.length - 1) : (at + step + list.length) % list.length].focus();
    }
  });
  root.addEventListener('focusout', e => { if (!root.contains(e.relatedTarget)) show(false); });
  document.addEventListener('click', e => { if (!root.contains(e.target)) show(false); });
  // Entries of the page already open only change its hash.
  for (const link of all('#account-items a')) link.addEventListener('click', () => show(false));
  // The administration page also notifies, and a temporary password may not read the count.
  if ($('[data-pending]') && !$('#tabs') && !$('#account-password')) window.addEventListener('focus', () => {
    if (!document.hidden) pending().catch(() => {});
  });
  $('#logout').onclick = async () => {
    try { await request('/session', 'DELETE'); }
    catch (e) { alert(e.message); return; }
    try { drafts.forEach(k => localStorage.removeItem(k)); }
    catch { alert('已退出，但无法清理本地草稿，请手动清除。'); }
    location.replace('/');
  };
}
window.addEventListener('pageshow', e => { if (e.persisted && document.body.dataset.csrf) reload(); });
let challenge;
function signedIn(session) {
  if (session.must_change_password) return location.replace('/admin');
  const next = new URLSearchParams(location.search).get('next');
  location.replace(['diary', 'profile', 'admin', 'phrases'].includes(next) ? '/' + next : '/admin');
}
submit('#password', async (form, data) => {
  const result = await request('/session', 'POST', data);
  if (!result.challenge) return signedIn(result);
  challenge = result.challenge;
  form.reset();
  form.hidden = true;
  $('#otp').hidden = false;
  $('#otp input').focus();
});
submit('#otp', async (form, data) => {
  signedIn(await request('/session', 'POST', { ...data, challenge }));
});
// Credential changes sign this browser in again; other devices are signed out.
async function account(path, method, data) {
  try { return await request('/private/account/' + path, method, data); }
  catch (e) { throw Error(e.message === 'Bad Request' ? '验证失败：请核对当前密码、验证码或输入格式。验证码用过后需等下一组。' : e.message); }
}
submit('#account-password', async (form, data) => {
  if (data.password !== data.confirm) throw Error('两次输入的新密码不一致。');
  await account('password', 'PUT', { current: data.current, password: data.password });
  if ($('#tabs')) reload(); else location.replace('/admin');
});
// The login name and password unlock only after the current password checks out.
if ($('#credentials')) {
  const form = $('#credentials'), current = form.elements.current, check = $('#credentials-verify');
  const out = form.querySelector('output');
  const verify = () => act(async () => {
    if (!current.value) return current.focus();
    out.textContent = '';
    try { await account('verify', 'POST', { current: current.value }); }
    catch { out.textContent = '当前密码不正确。'; return current.select(); }
    current.readOnly = true;
    check.disabled = true;
    check.textContent = '已验证';
    for (const el of form.querySelectorAll(':disabled:not(#credentials-verify)')) el.disabled = false;
    form.elements.username.focus();
  }, check);
  check.onclick = verify;
  current.onkeydown = event => {
    if (event.key === 'Enter' && !current.readOnly) { event.preventDefault(); verify(); }
  };
  handle(form, async (_, data) => {
    if (data.password !== data.confirm) throw Error('两次输入的新密码不一致。');
    await account('login', 'PUT', { current: data.current, username: data.username, password: data.password });
    reload();
  });
}
// Two-step verification goes one step at a time: password, code, done.
if ($('#totp')) {
  const card = $('#totp'), footer = card.querySelector('footer'), steps = card.querySelector('section');
  const show = form => {
    for (const el of card.querySelectorAll('form')) el.hidden = el !== form;
    steps.hidden = !form;
    footer.hidden = !!form;
    if (form) form.querySelector('input').focus();
  };
  for (const form of card.querySelectorAll('form')) form.onreset = () => show(null);
  let current, proposal;
  if ($('#totp-start')) $('#totp-start').onclick = () => show($('#totp-password'));
  if ($('#totp-off-start')) $('#totp-off-start').onclick = () => show($('#totp-off'));
  submit('#totp-password', async (_, data) => {
    proposal = await account('totp', 'POST', { current: data.current });
    current = data.current;
    $('#totp-qr').src = proposal.qr;
    $('#totp-secret').textContent = proposal.secret;
    show($('#totp-on'));
  });
  submit('#totp-on', async (_, data) => {
    await account('totp', 'PUT', { current, code: data.code, secret: proposal.secret });
    reload();
  });
  submit('#totp-off', async (_, data) => { await account('totp', 'DELETE', data); reload(); });
}
function once(out, label, secret) {
  out.textContent = label + '（只显示一次，请立即保存）：' + secret;
}
function saved(form) {
  const out = form.querySelector('output');
  out.textContent = '已保存';
  setTimeout(() => { if (out.textContent === '已保存') out.textContent = ''; }, 2400);
}
if ($('#about-form')) {
  const form = $('#about-form'), out = form.querySelector('output'), article = $('#about-preview article');
  const show = view => {
    for (const el of all('#about-form [data-view]')) selection(el, el.dataset.view === view);
    $('#about-write').hidden = view !== 'write';
    $('#about-preview').hidden = view !== 'preview';
  };
  $('#about-form [data-view=write]').onclick = () => { show('write'); form.elements.body.focus(); };
  $('#about-form [data-view=preview]').onclick = async event => {
    out.textContent = '';
    const body = form.elements.body.value;
    if (!body.trim()) {
      article.replaceChildren(element('p', '还没有内容，不显示关于页面。'));
      return show('preview');
    }
    const done = busy(event.currentTarget);
    try {
      const { html } = await request('/private/settings/about/preview', 'POST', { body });
      // Rendered by the server exactly like the public page, which drops raw HTML.
      article.replaceChildren(...new DOMParser().parseFromString(html, 'text/html').body.childNodes);
      show('preview');
    } catch (error) { out.textContent = error.message; } finally { done(); }
  };
  submit('#about-form', async (_, data) => {
    await request('/private/settings/about', 'PUT', data);
    // The navigation link appears or goes with the text.
    reload();
  });
}
// Runtime cards send only their own fields.
submit('[data-runtime]', async (form, data) => {
  for (const key of ['ttl', 'permit_days']) if (key in data) data[key] = Number(data[key]);
  const result = await request('/private/settings/runtime', 'PUT', data);
  if (result.webhook) {
    once(form.querySelector('output'), 'Webhook 密钥', result.webhook);
    form.querySelector('output').append(' ', button('完成', () => reload(), 'outline'));
  } else if ('repository' in data) reload();
  else saved(form);
});
if ($('#webhook')) $('#webhook').onclick = () => act(async () => {
  if (!confirm('生成新的 Webhook 密钥？旧密钥立即失效，需要同步修改 GitHub 的设置。')) return;
  once($('#webhook').parentElement.querySelector('output'), 'Webhook 密钥', (await request('/private/settings/webhook', 'POST')).webhook);
});
if ($('#deploy-key-new')) $('#deploy-key-new').onclick = event => act(async () => {
  if ('replace' in event.currentTarget.dataset && !confirm('重新生成密钥？旧公钥立即失效，需要在仓库里换成新的。')) return;
  await request('/private/settings/deploy-key', 'POST');
  reload();
}, event.currentTarget);
submit('#new-key', async (form, data) => {
  const result = await request('/private/keys', 'POST', { name: data.name, days: Number(data.days) });
  form.reset();
  once(form.querySelector('output'), data.name.trim() + ' 密钥', result.key);
  form.querySelector('output').append(' ', button('完成', () => reload(), 'outline'));
});
for (const el of all('[data-delete-key]')) el.onclick = () => act(async () => {
  if (!confirm('删除密钥「' + el.dataset.name + '」？使用它的工具将立即无法访问。')) return;
  await request('/private/keys/' + el.dataset.deleteKey, 'DELETE');
  el.closest('tr').remove();
});
submit('#unlock', async (_, data) => {
  await request(location.pathname + '/unlock', 'POST', new URLSearchParams(data));
  reload();
});
for (const el of all('[data-reply]')) el.onclick = () => {
  $('#comment input[name=parent]').value = el.dataset.reply;
  $('#reply').hidden = false;
  $('#comment h3').textContent = '回复 ' + el.dataset.author;
  $('#comment textarea').focus();
};
if ($('#reply')) $('#reply').onclick = () => {
  $('#comment input[name=parent]').value = '0';
  $('#reply').hidden = true;
  $('#comment h3').textContent = '发表留言';
};
submit('#comment', async (form, data) => {
  data.parent = Number(data.parent);
  const result = await request(location.pathname + '/comments', 'POST', data);
  if (result.status === 'approved') reload();
  form.reset();
  $('#reply').click();
  form.querySelector('output').textContent = '已提交，等待审核。';
});
for (const pre of all('.prose pre')) {
  pre.classList.add('scrollbar', 'scrollbar-thin');
  const code = pre.querySelector('code') || pre;
  const wrap = element('div', '');
  wrap.className = 'snippet';
  const head = element('div', '');
  head.className = 'heading';
  const status = element('output', '');
  status.setAttribute('aria-live', 'polite');
  const copy = button('', async () => {
    try { await navigator.clipboard.writeText(code.textContent); status.textContent = '已复制'; }
    catch {
      const range = document.createRange();
      range.selectNodeContents(code);
      getSelection().removeAllRanges();
      getSelection().addRange(range);
      status.textContent = '已选中，请手动复制';
    }
    setTimeout(() => { status.textContent = ''; }, 2200);
  });
  copy.dataset.size = 'icon';
  copy.setAttribute('aria-label', '复制代码');
  copy.title = '复制代码';
  copy.append($('#copy-icon').content.cloneNode(true));
  const actions = element('div', '');
  actions.className = 'row-actions';
  actions.append(status, copy);
  head.append(element('small', code.className.replace(/^language-/, '') || 'Text'), actions);
  pre.replaceWith(wrap);
  wrap.append(head, pre);
}
for (const table of all('.prose table')) {
  const wrap = element('div', '');
  wrap.className = 'table-container scrollbar scrollbar-thin';
  table.className = 'table';
  table.replaceWith(wrap);
  wrap.append(table);
}
const photos = all('.prose img');
// The viewer opens at a size that fits the window. Zooming changes the image's
// width; panning is the figure's own scrolling, which mouse dragging also drives.
const openPhoto = photos.length ? photoViewer() : null;
function photoViewer() {
  const viewer = $('#zoom'), stage = $('#zoom figure'), image = $('#zoom img');
  let index = 0, scale = 1, fitted = true;
  const fit = () => Math.min(1, stage.clientWidth / image.naturalWidth, stage.clientHeight / image.naturalHeight);
  const limit = () => Math.max(2, fit() * 4);
  // Keeps the image point under (x, y) in place; the window centre by default.
  function zoom(value, x, y) {
    if (!image.naturalWidth) return;
    const least = fit(), box = stage.getBoundingClientRect();
    x ??= box.left + box.width / 2;
    y ??= box.top + box.height / 2;
    const before = image.getBoundingClientRect();
    const across = (x - before.left) / before.width, down = (y - before.top) / before.height;
    scale = Math.min(limit(), Math.max(least, value));
    fitted = scale <= least * 1.001;
    image.width = Math.max(1, Math.floor(image.naturalWidth * scale));
    const after = image.getBoundingClientRect();
    stage.scrollLeft += after.left + across * after.width - x;
    stage.scrollTop += after.top + down * after.height - y;
    viewer.toggleAttribute('data-zoomed', !fitted);
    $('#zoom-scale').textContent = Math.round(scale * 100) + '%';
    $('#zoom-out').disabled = fitted;
    $('#zoom-in').disabled = scale >= limit() * .999;
  }
  function show(next) {
    index = (next + photos.length) % photos.length;
    const photo = photos[index];
    image.hidden = true;
    image.src = photo.src;
    image.alt = photo.alt;
    $('#zoom-caption').textContent = photo.title || photo.alt;
    $('#zoom-count').textContent = index + 1 + ' / ' + photos.length;
    if (!viewer.open) viewer.showModal();
  }
  image.onload = () => { image.hidden = false; zoom(0); };
  image.onerror = () => { image.hidden = false; $('#zoom-caption').textContent = '图片加载失败'; };
  $('#zoom-previous').hidden = $('#zoom-next').hidden = photos.length < 2;
  $('#zoom-previous').onclick = () => show(index - 1);
  $('#zoom-next').onclick = () => show(index + 1);
  $('#zoom-in').onclick = () => zoom(scale * 1.5);
  $('#zoom-out').onclick = () => zoom(scale / 1.5);
  $('#zoom-scale').onclick = () => zoom(0);
  viewer.onkeydown = e => {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    if (e.key === 'ArrowLeft') show(index - 1);
    else if (e.key === 'ArrowRight') show(index + 1);
    else if (e.key === '+' || e.key === '=') zoom(scale * 1.5);
    else if (e.key === '-') zoom(scale / 1.5);
    else if (e.key === '0') zoom(0);
    else return;
    e.preventDefault();
  };
  viewer.onclose = () => { photos[index].focus({ preventScroll: true }); photos[index].scrollIntoView({ block: 'nearest' }); };
  window.addEventListener('resize', () => { if (viewer.open) zoom(fitted ? 0 : scale); });
  stage.addEventListener('wheel', e => {
    e.preventDefault();
    const lines = e.deltaMode === WheelEvent.DOM_DELTA_LINE ? 30 : 1;
    const delta = Math.max(-150, Math.min(150, e.deltaY * lines));
    zoom(scale * Math.exp(-delta * (e.ctrlKey ? .01 : .002)), e.clientX, e.clientY);
  }, { passive: false });
  // Mouse: drag to pan, click the image to zoom, click beside it to close.
  let drag, moved = false;
  stage.onpointerdown = e => {
    moved = false;
    if (e.pointerType !== 'mouse' || e.button || fitted) return;
    e.preventDefault();
    drag = { x: e.clientX, y: e.clientY, left: stage.scrollLeft, top: stage.scrollTop };
    stage.setPointerCapture(e.pointerId);
  };
  stage.onpointermove = e => {
    if (!drag) return;
    const dx = e.clientX - drag.x, dy = e.clientY - drag.y;
    if (Math.hypot(dx, dy) > 4) { moved = true; viewer.toggleAttribute('data-dragging', true); }
    stage.scrollTo(drag.left - dx, drag.top - dy);
  };
  stage.onpointerup = stage.onpointercancel = () => { drag = null; viewer.removeAttribute('data-dragging'); };
  stage.onclick = e => {
    // The second click of a double click must not undo the first.
    if (moved || e.detail > 1) return;
    const box = image.getBoundingClientRect();
    const inside = e.clientX >= box.left && e.clientX <= box.right && e.clientY >= box.top && e.clientY <= box.bottom;
    if (inside) zoom(fitted ? scale * 2.5 : 0, e.clientX, e.clientY);
    else viewer.close();
  };
  // Touch: one finger scrolls, or swipes between fitted images; two pinch.
  let swipe, pinch;
  const span = e => Math.hypot(e.touches[0].clientX - e.touches[1].clientX, e.touches[0].clientY - e.touches[1].clientY);
  stage.addEventListener('touchstart', e => {
    swipe = e.touches.length === 1 && fitted ? e.touches[0] : null;
    pinch = e.touches.length === 2 ? { span: span(e), scale } : null;
  }, { passive: true });
  stage.addEventListener('touchmove', e => {
    if (!pinch || e.touches.length !== 2) return;
    e.preventDefault();
    zoom(pinch.scale * span(e) / pinch.span, (e.touches[0].clientX + e.touches[1].clientX) / 2, (e.touches[0].clientY + e.touches[1].clientY) / 2);
  }, { passive: false });
  stage.addEventListener('touchend', e => {
    if (e.touches.length < 2) pinch = null;
    if (!swipe || e.touches.length) return;
    const dx = e.changedTouches[0].clientX - swipe.clientX;
    const dy = e.changedTouches[0].clientY - swipe.clientY;
    if (Math.abs(dx) > Math.max(55, 2 * Math.abs(dy))) show(index + (dx < 0 ? 1 : -1));
    swipe = null;
  }, { passive: true });
  return show;
}
for (const img of photos) {
  if (img.title && img.parentNode.childNodes.length === 1) {
    const figure = element('figure', '');
    img.parentNode.replaceWith(figure);
    figure.append(img, element('figcaption', img.title));
  }
  img.loading = 'lazy';
  img.tabIndex = 0;
  img.onclick = () => openPhoto(photos.indexOf(img));
  img.onkeydown = e => { if (e.key === 'Enter') img.click(); };
}
const outline = $('#outline');
if (outline) {
  const headings = all('.reading .prose :is(h1,h2,h3,h4,h5,h6)[id]');
  const sections = all('.contents a');
  let last;
  function markSection(force = false) {
    const active = headings.findLast(el => el.getBoundingClientRect().top <= 90) || headings[0];
    if (!active || (last === active && !force)) return;
    last = active;
    for (const link of sections) {
      if (link.hash.slice(1) !== active.id) {
        link.removeAttribute('aria-current');
        continue;
      }
      link.setAttribute('aria-current', 'location');
      const list = link.closest('.contents');
      if (link.offsetWidth) {
        const item = link.getBoundingClientRect(), box = list.getBoundingClientRect();
        if (item.top < box.top || item.bottom > box.bottom)
          list.scrollTop += item.top - box.top - list.clientHeight / 3;
      }
    }
  }
  $('.floating-index').hidden = false;
  $('.floating-index button').onclick = () => { outline.showModal(); markSection(true); };
  for (const link of sections) link.addEventListener('click', () => {
    if (outline.open) outline.close();
  });
  window.addEventListener('scroll', () => markSection(), { passive: true });
  window.addEventListener('resize', () => markSection(true));
  markSection();
}
// draw reads a picture the browser can open, turns it upright and scales it
// down to fit within size pixels. JPEG has no transparency, so it gets white.
async function draw(file, size, type) {
  let bitmap;
  try { bitmap = await createImageBitmap(file, { imageOrientation: 'from-image' }); }
  catch { throw Error('浏览器无法读取这张图片，请换成 JPEG、PNG 或 WebP。'); }
  const scale = Math.min(1, size / Math.max(bitmap.width, bitmap.height));
  const canvas = document.createElement('canvas');
  canvas.width = Math.max(1, Math.round(bitmap.width * scale));
  canvas.height = Math.max(1, Math.round(bitmap.height * scale));
  const context = canvas.getContext('2d');
  if (type === 'image/jpeg') {
    context.fillStyle = 'white';
    context.fillRect(0, 0, canvas.width, canvas.height);
  }
  context.imageSmoothingQuality = 'high';
  context.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
  bitmap.close();
  return canvas;
}
// A picture card shows the current picture; choosing a file uploads it.
for (const card of all('[data-picture]')) {
  const input = card.querySelector('input[type=file]'), out = card.querySelector('output');
  const pick = card.querySelector('[data-pick]'), drop = card.querySelector('[data-drop]');
  const send = async (el, action) => {
    const done = busy(el);
    out.textContent = '';
    try { await action(); reload(); } catch (error) { out.textContent = error.message; } finally { done(); }
  };
  pick.onclick = () => input.click();
  input.onchange = () => {
    const file = input.files[0], { picture, size, type } = card.dataset;
    input.value = '';
    if (file) send(pick, async () => {
      const canvas = await draw(file, Number(size), type);
      const blob = await new Promise(resolve => canvas.toBlob(resolve, type, .9));
      if (!blob) throw Error('图片处理失败，请换一张。');
      await request(picture, 'PUT', new File([blob], 'picture', { type }));
    });
  };
  if (drop) drop.onclick = () => {
    if (confirm(drop.dataset.drop)) send(drop, () => request(card.dataset.picture, 'DELETE'));
  };
}
for (const radio of all('input[name="code_style"]')) radio.onchange = () => {
  document.body.dataset.code = radio.value;
};
submit('[data-settings]', async (form, data) => {
  // An unchecked switch is absent from the form data.
  if (form.elements.csp) data.csp = form.elements.csp.checked ? 'on' : 'off';
  await request('/private/settings/site', 'PUT', data);
  if ('nickname' in data || 'name' in data) reload();
  else saved(form);
});
// Analytics: say at once when the policy would block the script. The server
// checks again on saving.
if ($('#analytics-form')) {
  const { beacon, csp } = $('#analytics-form').elements;
  const check = () => {
    let src = beacon.value.trim(), external = false;
    if (src.startsWith('<')) src = new DOMParser().parseFromString(src, 'text/html').querySelector('script')?.getAttribute('src') || '';
    try { external = src !== '' && new URL(src, location.origin).origin !== location.origin; } catch {}
    $('#csp-blocked').hidden = !external || !csp.checked;
    $('#csp-risk').hidden = csp.checked;
  };
  beacon.oninput = csp.onchange = check;
  check();
}
// Navigation: switches choose the entries, the arrows their order.
if ($('#navigation-form')) {
  const editor = $('#navigation-form .nav-editor');
  const ends = () => {
    const rows = all('#navigation-form [data-key]');
    rows.forEach((row, i) => {
      row.querySelector('[data-move="-1"]').disabled = i === 0;
      row.querySelector('[data-move="1"]').disabled = i === rows.length - 1;
    });
  };
  ends();
  for (const el of all('#navigation-form [data-move]')) el.onclick = () => {
    const row = el.closest('[data-key]');
    const target = el.dataset.move === '-1' ? row.previousElementSibling : row.nextElementSibling;
    if (!target) return;
    if (el.dataset.move === '-1') editor.insertBefore(row, target);
    else editor.insertBefore(target, row);
    ends();
    (el.disabled ? el.parentElement.querySelector('button:not(:disabled)') : el).focus();
  };
  submit('#navigation-form', async form => {
    const keys = all('#navigation-form [data-key]').filter(row => row.querySelector('input').checked).map(row => row.dataset.key);
    // An empty value would bring the default navigation back.
    if (!keys.length) throw Error('至少保留一项。');
    await request('/private/settings/site', 'PUT', { navigation: keys.join(' ') });
    reload();
  });
}
submit('#refresh', async form => {
  // Publishing reports no steps; show that it is running and for how long.
  const out = form.querySelector('output'), started = Date.now();
  const tick = () => { out.textContent = '正在拉取并发布… ' + Math.round((Date.now() - started) / 1000) + ' 秒'; };
  tick();
  const timer = setInterval(tick, 1000);
  try {
    const result = await request('/private/refresh', 'POST');
    out.textContent = '已发布 ' + result.count + ' 篇';
    reload();
  } finally { clearInterval(timer); }
});
// Notes open on hover as well; the button itself serves touch and keyboard.
for (const el of all('[popovertarget]')) {
  const note = document.getElementById(el.getAttribute('popovertarget'));
  let timer;
  for (const part of [el, note]) {
    part.addEventListener('pointerenter', e => {
      if (e.pointerType !== 'mouse') return;
      clearTimeout(timer);
      if (!note.matches(':popover-open')) note.showPopover({ source: el });
    });
    part.addEventListener('pointerleave', e => {
      if (e.pointerType === 'mouse') timer = setTimeout(() => note.hidePopover(), 200);
    });
  }
}
async function act(action, el = document.activeElement) {
  const done = busy(el instanceof HTMLButtonElement ? el : null);
  try { await action(); } catch (e) { alert(e.message); } finally { done(); }
}
if ($('#tabs')) {
  let seen;
  const notify = $('#notify');
  let enabled = false;
  try { enabled = localStorage.getItem('memento.notify') === 'yes'; } catch {}
  function notificationControl() {
    notify.hidden = !('Notification' in window) || Notification.permission === 'denied';
    notify.textContent = enabled ? '关闭通知' : '开启通知';
  }
  notificationControl();
  notify.onclick = async () => {
    enabled = !enabled && await Notification.requestPermission() === 'granted';
    try { localStorage.setItem('memento.notify', enabled ? 'yes' : 'no'); } catch {}
    notificationControl();
  };
  async function watch() {
    if (document.hidden) return;
    try {
      const data = await pending();
      if (seen !== undefined && data.latest_id > seen && enabled && 'Notification' in window && Notification.permission === 'granted') {
        const message = new Notification('有新留言待审核', { tag: 'memento-review' });
        message.onclick = () => { window.focus(); history.replaceState(null, '', '/admin#review'); reload(); };
      }
      seen = data.latest_id;
    } catch {}
  }
  watch();
  window.addEventListener('focus', watch);
  function tabs() {
    // Addresses from before the redesign still land on their settings.
    const moved = { '#manage': '#favorites', '#settings': '#site', '#runtime': '#publish', '#content': '#publish' };
    const hash = moved[location.hash] || location.hash;
    const active = all('#tabs a').find(el => el.hash === hash) || $('#tabs a[href="#review"]');
    for (const link of all('#tabs a')) {
      document.getElementById(link.getAttribute('aria-controls')).hidden = link !== active;
      link.dataset.variant = link === active ? 'secondary' : 'ghost';
      if (link === active) link.setAttribute('aria-current', 'page');
      else link.removeAttribute('aria-current');
    }
    if ($('.pager')) $('.pager').hidden = active.hash !== '#favorites';
    for (const link of all('.pager a')) link.hash = 'favorites';
  }
  tabs();
  window.addEventListener('hashchange', tabs);
  for (const el of all('[data-status]')) el.onclick = () => act(async () => {
    // Pressing the current choice again takes it back.
    const status = el.getAttribute('aria-pressed') === 'true' ? 'pending' : el.dataset.status;
    await request('/private/comments/' + el.parentElement.dataset.comment, 'POST', { status });
    reload();
  });
  const form = $('#favorite');
  // poster is what saving sends: undefined keeps the current one, null
  // removes it, a data URL replaces it.
  let poster;
  function showPoster(src = '', value) {
    poster = value;
    $('#poster').hidden = $('#poster-drop').hidden = !src;
    $('#poster-none').hidden = Boolean(src);
    if (src) $('#poster').src = src; else $('#poster').removeAttribute('src');
    $('#poster-pick').textContent = src ? '更换' : '上传';
  }
  $('#poster-pick').onclick = () => $('#poster-file').click();
  $('#poster-file').onchange = async () => {
    const file = $('#poster-file').files[0], out = form.querySelector('output');
    $('#poster-file').value = '';
    if (!file) return;
    out.textContent = '';
    let url;
    const done = busy($('#poster-pick'));
    try { url = (await draw(file, 1200, 'image/jpeg')).toDataURL('image/jpeg', .9); }
    catch (error) { out.textContent = error.message; }
    finally { done(); }
    if (url) showPoster(url, url);
  };
  $('#poster-drop').onclick = () => showPoster('', form.dataset.id ? null : undefined);
  form.onreset = () => {
    delete form.dataset.id;
    showPoster();
    form.querySelector('output').textContent = '';
    form.querySelector('h3').textContent = '新增收藏';
    form.hidden = true;
    $('#favorite-new').hidden = false;
  };
  $('#favorite-new').onclick = () => {
    form.hidden = false;
    $('#favorite-new').hidden = true;
    form.elements.name.focus();
  };
  for (const el of all('[data-edit]')) el.onclick = () => act(async () => {
    const item = await request('/private/favorites/' + el.dataset.edit);
    form.reset();
    form.dataset.id = item.id;
    for (const [k,v] of Object.entries(item)) if (form.elements.namedItem(k)) {
      form.elements.namedItem(k).value = v == null ? '' : ['extra','genres','aka'].includes(k) ? JSON.stringify(v) : v;
    }
    form.elements.sort_date.dispatchEvent(new Event('change', { bubbles: true }));
    showPoster(item.has_image ? item.image_url : '');
    form.querySelector('h3').textContent = '编辑收藏';
    form.hidden = false;
    $('#favorite-new').hidden = true;
    form.scrollIntoView({ block: 'start' });
  });
  for (const el of all('[data-delete]')) el.onclick = () => act(async () => {
    if (!confirm('永久删除收藏和海报？')) return;
    await request('/private/favorites/' + el.dataset.delete, 'DELETE');
    reload();
  });
  submit('#favorite', async (form, data) => {
    const id = form.dataset.id;
    if (!id && !poster) throw Error('请先上传海报。');
    if (poster !== undefined) data.image_base64 = poster;
    for (const k of ['aka','genres','extra']) data[k] = data[k] ? JSON.parse(data[k]) : null;
    data.rating = data.rating ? Number(data.rating) : null;
    if (!data.sort_date) delete data.sort_date;
    await request('/private/favorites' + (id ? '/' + id : ''), id ? 'PUT' : 'POST', data);
    reload();
  });
}
if ($('#phrases')) {
  const listed = 'list' in $('#phrases').dataset;
  const values = form => ({ body: form.elements.body.value, source: form.elements.source.value, private: form.elements.private.checked });
  // The text is written at about the size it will be printed. The server, which
  // parses the Markdown, has the final say; see render in the phrase package.
  const scale = form => {
    const body = form.elements.body.value.trim();
    const structured = /^ {0,3}(#{1,6}\s|>|[-+*]\s|\d{1,9}[.)]\s|```|~~~|\|)/m.test(body);
    const length = Array.from(body.replace(/\[([^\]]*)\]\([^)]*\)/g, '$1').replace(/\*\*|~~|`/g, '')).length;
    form.dataset.scale = structured ? 'text' : length <= 40 ? 'large' : length <= 120 ? 'medium' : 'text';
  };
  const fill = (form, item) => {
    form.elements.body.value = item.body;
    form.elements.source.value = item.source;
    form.elements.private.checked = item.private;
    scale(form);
  };
  const shortcut = form => form.addEventListener('keydown', e => {
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); form.requestSubmit(); }
  });
  const leave = () => { reloading = true; location.assign('/phrases'); };
  // Without scripts long phrases simply show in full.
  if (listed) for (const text of all('.phrase .prose')) {
    text.classList.add('excerpt');
    if (text.scrollHeight <= text.clientHeight + 1) { text.classList.remove('excerpt'); continue; }
    const more = button('展开', () => {
      const folded = text.classList.toggle('excerpt');
      more.textContent = folded ? '展开' : '收起';
      more.setAttribute('aria-expanded', String(!folded));
    }, 'outline');
    more.dataset.size = 'sm';
    more.setAttribute('aria-expanded', 'false');
    const footer = text.nextElementSibling || document.createElement('footer');
    footer.prepend(more);
    text.after(footer);
  }
  // What is being written survives an expired session or an unknown result.
  const form = $('#phrase-new form'), key = drafts[2];
  if (form) {
    try { const draft = JSON.parse(localStorage.getItem(key)); if (draft) fill(form, draft); } catch {}
    form.oninput = () => {
      scale(form);
      const draft = values(form);
      try {
        if (draft.body || draft.source) localStorage.setItem(key, JSON.stringify(draft));
        else localStorage.removeItem(key);
      } catch { form.querySelector('output').textContent = '本地草稿存储失败，请检查浏览器设置。'; }
    };
    shortcut(form);
    handle(form, async () => {
      form.querySelector('output').textContent = '';
      await request('/private/phrases', 'POST', values(form));
      form.reset();
      try { localStorage.removeItem(key); } catch {}
      leave();
    });
  }
  for (const el of all('[data-phrase-edit]')) el.onclick = () => act(async () => {
    const path = '/private/phrases/' + el.dataset.phraseEdit, body = el.closest('.phrase > div');
    const item = await request(path);
    const edit = $('#phrase-edit').content.cloneNode(true).querySelector('form');
    fill(edit, item);
    edit.oninput = () => scale(edit);
    edit.onreset = () => { edit.remove(); body.hidden = false; el.focus(); };
    shortcut(edit);
    handle(edit, async () => {
      edit.querySelector('output').textContent = '';
      await request(path, 'PUT', values(edit));
      reload();
    });
    const remove = edit.querySelector('[data-phrase-delete]');
    remove.onclick = () => act(async () => {
      if (!confirm('永久删除这条片语？')) return;
      await request(path, 'DELETE');
      if (listed) reload(); else leave();
    }, remove);
    body.hidden = true;
    body.after(edit);
    edit.elements.body.focus();
  }, el);
}
