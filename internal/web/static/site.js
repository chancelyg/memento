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
function submit(selector, action) {
  const form = $(selector);
  if (!form) return;
  form.onsubmit = async event => {
    event.preventDefault();
    if (form.dataset.busy) return;
    form.dataset.busy = '1';
    try { await action(form, Object.fromEntries(new FormData(form))); }
    catch (error) {
      const out = form.querySelector('output');
      if (out) out.textContent = error.message;
      else alert(error.message);
    } finally { delete form.dataset.busy; }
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
    if (res.status === 401 && url.startsWith('/private/')) location.assign('/login?next=' + location.pathname.slice(1));
    if (res.status === 403 && payload.error === 'password_change_required') location.assign('/profile');
    const msg = { 413: '图片超过 10 MiB。', 401: '验证失败。如验证码已用，请等待下一组并重新登录。', 403: '请求验证失败，请刷新页面。', 412: '记录已更新，请先核对最新内容。', 404: '记录不存在。', 409: '操作冲突，原数据未被替换。', 429: '请稍后再试。' };
    if (res.status === 409 && url === '/private/diaries' && method === 'POST') {
      throw Error(data.create_date ? data.create_date + ' 已有日记，请换一个日期。' : '无法继续推算日期，请手动选择日期。');
    }
    if (res.status === 409 && url === '/private/refresh') throw Error('刷新失败，网站仍是上一版：' + payload.error);
    throw Error(msg[res.status] || payload.error || '请求失败');
  }
  return payload.data;
}
$('#theme').onclick = () => {
  const dark = document.documentElement.classList.toggle('dark');
  try { localStorage.setItem('memento.theme', dark ? 'dark' : 'light'); } catch {}
};
function menu(open) {
  $('#nav').toggleAttribute('data-open', open);
  $('#menu').setAttribute('aria-expanded', String(open));
}
$('#menu').onclick = () => menu(!$('#nav').hasAttribute('data-open'));
$('#find').onclick = () => { $('#search').showModal(); $('#search input').focus(); };
document.addEventListener('keydown', e => {
  if (e.key === 'Escape') menu(false);
  if ((e.metaKey || e.ctrlKey) && e.key === 'k') { e.preventDefault(); $('#find').click(); }
});
const drafts = ['memento.diary.new', 'memento.diary.edit'];
if ($('#account')) {
  $('#account').onclick = () => $('#account-menu').showModal();
  $('#dismiss').onclick = () => $('#account-menu').close();
  $('#logout').onclick = async () => {
    try { await request('/session', 'DELETE'); }
    catch (e) { alert(e.message); return; }
    try { drafts.forEach(k => localStorage.removeItem(k)); }
    catch { alert('已退出，但无法清理本地草稿，请手动清除。'); }
    location.replace('/');
  };
}
window.addEventListener('pageshow', e => { if (e.persisted && document.body.dataset.csrf) location.reload(); });
let challenge;
function signedIn(session) {
  if (session.must_change_password) return location.replace('/profile');
  const next = new URLSearchParams(location.search).get('next');
  location.replace(['diary', 'profile', 'admin'].includes(next) ? '/' + next : '/admin');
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
  location.replace('/profile');
});
submit('#account-username', async (_, data) => { await account('username', 'PUT', data); location.reload(); });
submit('#totp-off', async (_, data) => { await account('totp', 'DELETE', data); location.reload(); });
let proposal;
if ($('#totp-start')) $('#totp-start').onclick = () => act(async () => {
  proposal = await account('totp', 'POST');
  $('#totp-qr').src = proposal.qr;
  $('#totp-secret').textContent = proposal.secret;
  $('#totp-start').hidden = true;
  $('#totp-on').hidden = false;
});
submit('#totp-on', async (_, data) => {
  await account('totp', 'PUT', { current: data.current, code: data.code, secret: proposal.secret });
  location.reload();
});
function once(out, label, secret) {
  out.textContent = label + '（只显示一次，请立即保存）：' + secret;
}
submit('#runtime', async (form, data) => {
  const result = await request('/private/settings/runtime', 'PUT', { ...data, ttl: Number(data.ttl) });
  form.querySelector('output').textContent = '已保存。';
  if (result.webhook) once(form.querySelector('output'), 'Webhook 密钥', result.webhook);
});
if ($('#webhook')) $('#webhook').onclick = () => act(async () => {
  if (!confirm('生成新的 Webhook 密钥？旧密钥立即失效，需要同步修改 GitHub 的设置。')) return;
  once($('#runtime output'), 'Webhook 密钥', (await request('/private/settings/webhook', 'POST')).webhook);
});
submit('#deploy-key', async (_, data) => {
  await request('/private/settings/deploy-key', 'PUT', { key: data.key });
  location.reload();
});
if ($('#deploy-key-new')) $('#deploy-key-new').onclick = () => act(async () => {
  if ($('#deploy-key-delete') && !confirm('生成新密钥？旧公钥将不再可用，需要在仓库里换成新的。')) return;
  await request('/private/settings/deploy-key', 'POST');
  location.reload();
});
if ($('#deploy-key-delete')) $('#deploy-key-delete').onclick = () => act(async () => {
  if (!confirm('删除部署密钥？SSH 仓库将改用服务账号自己的 SSH 配置。')) return;
  await request('/private/settings/deploy-key', 'DELETE');
  location.reload();
});
for (const el of all('[data-key]')) el.onclick = () => act(async () => {
  if (el.textContent === '轮换' && !confirm('生成新密钥？旧密钥立即失效。')) return;
  const result = await request('/private/settings/keys/' + el.dataset.key, 'POST');
  const label = el.closest('.paired').firstChild;
  const name = label.textContent.split(' · ')[0];
  label.textContent = name + ' · 已生成';
  once($('#keys output'), name + ' 密钥', result.key);
  el.textContent = '轮换';
});
for (const el of all('[data-revoke]')) el.onclick = () => act(async () => {
  if (!confirm('停用这把密钥？使用它的工具将无法访问。')) return;
  await request('/private/settings/keys/' + el.dataset.revoke, 'DELETE');
  location.reload();
});
submit('#unlock', async (_, data) => {
  await request(location.pathname + '/unlock', 'POST', new URLSearchParams(data));
  location.reload();
});
for (const el of all('[data-reply]')) el.onclick = () => {
  $('#comment input[name=parent]').value = el.dataset.reply;
  $('#reply').hidden = false;
  $('#reply').textContent = '回复 ' + el.dataset.author + ' · 取消';
  $('#comment textarea').focus();
};
if ($('#reply')) $('#reply').onclick = () => {
  $('#comment input[name=parent]').value = '0';
  $('#reply').hidden = true;
};
submit('#comment', async (form, data) => {
  data.parent = Number(data.parent);
  const result = await request(location.pathname + '/comments', 'POST', data);
  if (result.status === 'approved') location.reload();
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
let photoIndex = 0;
function showPhoto(index) {
  photoIndex = (index + photos.length) % photos.length;
  const photo = photos[photoIndex];
  $('#zoom img').src = photo.src;
  $('#zoom img').alt = photo.alt;
  $('#zoom figcaption').textContent = photo.title || photo.alt;
  if (!$('#zoom').open) $('#zoom').showModal();
}
if (photos.length > 1) {
  const move = delta => showPhoto(photoIndex + delta);
  $('#zoom footer').prepend(button('上一张', () => move(-1)), button('下一张', () => move(1)));
  $('#zoom').onkeydown = e => {
    if (e.key === 'ArrowLeft') move(-1);
    if (e.key === 'ArrowRight') move(1);
  };
  let start;
  $('#zoom').ontouchstart = e => { start = e.touches.length === 1 ? e.touches[0] : null; };
  $('#zoom').ontouchend = e => {
    if (!start) return;
    const dx = e.changedTouches[0].clientX - start.clientX;
    const dy = e.changedTouches[0].clientY - start.clientY;
    if (Math.abs(dx) > Math.max(55, 2 * Math.abs(dy))) move(dx < 0 ? 1 : -1);
    start = null;
  };
}
for (const img of photos) {
  if (img.title && img.parentNode.childNodes.length === 1) {
    const figure = element('figure', '');
    img.parentNode.replaceWith(figure);
    figure.append(img, element('figcaption', img.title));
  }
  img.loading = 'lazy';
  img.tabIndex = 0;
  img.onclick = () => showPhoto(photos.indexOf(img));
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
submit('#banner', async (_, data) => {
  if (!data.picture?.size || data.picture.size > 10 * 1024 * 1024) throw Error('请选择不超过 10 MiB 的图片。');
  await request('/private/settings/banner', 'PUT', data.picture);
  location.reload();
});
if ($('#restore-banner')) $('#restore-banner').onclick = () => act(async () => {
  if (!confirm('移除后台上传的图片？没有内容库图片时，首页将不显示横幅。')) return;
  await request('/private/settings/banner', 'DELETE');
  location.reload();
});
for (const radio of all('input[name="code_style"]')) radio.onchange = () => {
  document.body.dataset.code = radio.value;
};
submit('[data-settings]', async (_, data) => { await request('/private/settings/site', 'PUT', data); location.reload(); });
submit('#refresh', async () => { await request('/private/refresh', 'POST'); location.reload(); });
async function act(action) {
  try { await action(); } catch (e) { alert(e.message); }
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
  async function pending() {
    if (document.hidden) return;
    try {
      const data = await request('/private/comments/pending');
      $('#pending').textContent = data.pending ? ' · ' + data.pending : '';
      if (seen !== undefined && data.latest_id > seen && enabled && 'Notification' in window && Notification.permission === 'granted') {
        const message = new Notification('有新评论待审核', { tag: 'memento-review' });
        message.onclick = () => { window.focus(); location.hash = 'review'; location.reload(); };
      }
      seen = data.latest_id;
    } catch { $('#pending').textContent = ''; }
  }
  pending();
  window.addEventListener('focus', pending);
  function tabs() {
    const active = all('#tabs a').find(el => el.hash && el.hash === location.hash) || $('#tabs a');
    for (const link of all('#tabs a')) if (link.hash) {
      document.getElementById(link.getAttribute('aria-controls')).hidden = link !== active;
      link.dataset.variant = link === active ? 'secondary' : 'outline';
      if (link === active) link.setAttribute('aria-current', 'page');
      else link.removeAttribute('aria-current');
    }
    if ($('.pager')) $('.pager').hidden = active.hash !== '#manage';
    for (const link of all('.pager a')) link.hash = 'manage';
  }
  tabs();
  window.addEventListener('hashchange', tabs);
  for (const el of all('[data-status]')) el.onclick = () => act(async () => {
    await request('/private/comments/' + el.parentElement.dataset.comment, 'POST', { status: el.dataset.status });
    location.reload();
  });
  const form = $('#favorite');
  form.onreset = () => {
    delete form.dataset.id;
    form.elements.poster.required = true;
    form.previousElementSibling.textContent = '新增收藏';
    form.parentElement.open = false;
  };
  for (const el of all('[data-edit]')) el.onclick = () => act(async () => {
    const item = await request('/private/favorites/' + el.dataset.edit);
    form.reset();
    form.dataset.id = item.id;
    for (const [k,v] of Object.entries(item)) if (form.elements.namedItem(k)) {
      form.elements.namedItem(k).value = v == null ? '' : ['extra','genres','aka'].includes(k) ? JSON.stringify(v) : v;
    }
    form.elements.poster.required = false;
    form.previousElementSibling.textContent = '编辑收藏';
    form.parentElement.open = true;
    form.scrollIntoView();
  });
  for (const el of all('[data-delete]')) el.onclick = () => act(async () => {
    if (!confirm('永久删除收藏和海报？')) return;
    await request('/private/favorites/' + el.dataset.delete, 'DELETE');
    location.reload();
  });
  submit('#favorite', async (form, data) => {
    const id = form.dataset.id;
    if (data.poster.size) {
      if (data.poster.size > 10 * 1024 * 1024) throw Error('图片不能超过 10 MiB');
      data.image_base64 = await new Promise((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(reader.result);
        reader.onerror = reject;
        reader.readAsDataURL(data.poster);
      });
    }
    delete data.poster;
    for (const k of ['aka','genres','extra']) data[k] = data[k] ? JSON.parse(data[k]) : null;
    data.rating = data.rating ? Number(data.rating) : null;
    if (!data.sort_date) delete data.sort_date;
    await request('/private/favorites' + (id ? '/' + id : ''), id ? 'PUT' : 'POST', data);
    location.reload();
  });
}
