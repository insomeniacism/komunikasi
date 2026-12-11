// Shared client runtime: one small module, bundled and cached by Astro.

export const $ = (id) => document.getElementById(id);

// Marks requests from this web app; other clients get the Mastodon API on shared paths.
export const CLIENT = { 'X-Komunikasi-Client': 'web' };

export async function api(path, { method = 'GET', body } = {}) {
  const res = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers: body ? { 'Content-Type': 'application/json', ...CLIENT } : CLIENT,
    body: body ? JSON.stringify(body) : undefined,
  });
  let data = {};
  try {
    data = await res.json();
  } catch (_) {}
  if (!res.ok) {
    const err = new Error(data.error || 'Request failed (' + res.status + ')');
    err.status = res.status;
    throw err;
  }
  return data;
}

// Fetched once per page load and shared by the shell and the page scripts.
export const me = api('/api/v1/auth/me').then((d) => d.user || null, () => null);
export const instance = api('/api/v1/instance').catch(() => ({}));

const ESC = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
export const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ESC[c]);

const PALETTE = ['#0284c7', '#7c3aed', '#059669', '#d97706', '#e11d48', '#2563eb', '#0d9488'];
export function colorFor(str) {
  let hash = 0;
  for (const ch of str || '') hash = ch.charCodeAt(0) + ((hash << 5) - hash);
  return PALETTE[Math.abs(hash) % PALETTE.length];
}

const safeImg = (u) => (/^https:\/\//i.test(u || '') || (u || '').startsWith(location.origin + '/') ? u : '');

/** Fill an avatar element with the image (when set) or a coloured initial. */
export function avatar(el, key, url = '') {
  const src = safeImg(url);
  el.style.background = colorFor(key);
  if (src) {
    el.innerHTML = '<img src="' + esc(src) + '" alt="" loading="lazy" referrerpolicy="no-referrer">';
  } else {
    el.textContent = (String(key || '?').replace(/^@/, '') || '?')[0].toUpperCase();
  }
}

/** Avatar markup for an author: tag is "a" (with href) or "span". */
export function avatarHTML(a, cls = 'avatar', href = '') {
  const src = safeImg(a.avatar);
  const inner = src
    ? '<img src="' + esc(src) + '" alt="" loading="lazy" referrerpolicy="no-referrer">'
    : esc((a.username || '?')[0].toUpperCase());
  const style = ' style="background:' + colorFor(a.acct) + '"';
  return href
    ? '<a class="' + cls + '" href="' + href + '"' + style + ' aria-hidden="true" tabindex="-1">' + inner + '</a>'
    : '<span class="' + cls + '"' + style + '>' + inner + '</span>';
}

/** Media grid for a status; sensitive media stays hidden until revealed. */
function mediaHTML(s) {
  const list = (s.attachments || []).filter((m) => safeImg(m.url));
  if (!list.length) return '';
  const items = list
    .map((m) => {
      const url = esc(m.url);
      const alt = esc(m.description || '');
      const ratio = m.width && m.height ? ' style="aspect-ratio:' + m.width + '/' + m.height + '"' : '';
      if (m.content_type.startsWith('image/')) {
        return '<a class="media-item" href="' + url + '" target="_blank" rel="noopener noreferrer"' + ratio + '><img src="' + url + '" alt="' + alt + '" title="' + alt + '" loading="lazy" referrerpolicy="no-referrer"></a>';
      }
      if (m.content_type.startsWith('video/')) {
        return '<div class="media-item"' + ratio + '><video src="' + url + '" controls preload="none" playsinline title="' + alt + '"></video></div>';
      }
      if (m.content_type.startsWith('audio/')) {
        return '<div class="media-item media-audio"><audio src="' + url + '" controls preload="none" title="' + alt + '"></audio></div>';
      }
      return '<a class="media-item media-file" href="' + url + '" target="_blank" rel="noopener noreferrer">' + (alt || 'Attachment') + ' ↗</a>';
    })
    .join('');
  const hide = s.sensitive ? '<button type="button" class="media-reveal" data-act="reveal">Sensitive media: show</button>' : '';
  return '<div class="media-grid count-' + Math.min(list.length, 4) + (s.sensitive ? ' is-sensitive' : '') + '">' + items + hide + '</div>';
}

let toastTimer;
export function toast(msg) {
  const el = $('toast');
  if (!el) return;
  el.textContent = msg;
  el.classList.remove('hidden');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => el.classList.add('hidden'), 2200);
}

export function relTime(iso) {
  const sec = Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 1000));
  if (sec < 60) return sec < 10 ? 'now' : sec + 's';
  const min = Math.floor(sec / 60);
  if (min < 60) return min + 'm';
  const hr = Math.floor(min / 60);
  if (hr < 24) return hr + 'h';
  const day = Math.floor(hr / 24);
  if (day < 7) return day + 'd';
  return new Date(iso).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
}

export function goLogin() {
  location.href = '/login/?next=' + encodeURIComponent(location.pathname + location.search);
}

// "@user@domain" or "user@domain" → { user, domain } (null if not a handle).
export function parseAcct(q) {
  const m = /^@?([A-Za-z0-9_.-]{1,64})@([A-Za-z0-9.-]{1,253}(?::\d{1,5})?)$/.exec((q || '').trim());
  return m ? { user: m[1], domain: m[2].toLowerCase() } : null;
}

// Where a search query should go: a profile path, or null if it is not an account.
export function searchTarget(q) {
  const acct = parseAcct(q);
  if (acct) return '/@' + acct.user + '@' + acct.domain;
  const local = /^@?([A-Za-z0-9_]{2,32})$/.exec((q || '').trim());
  return local ? '/@' + local[1] : null;
}

// ---- statuses ---------------------------------------------------------------

const safeURL = (u) => (/^https?:\/\//i.test(u || '') ? u : '');

/** Profile path for an author: /@user (local) or /@user@domain (remote). */
export const profilePath = (a) => '/@' + (a.acct || a.username).split('@').map(encodeURIComponent).join('@');

/** In-app link to a status. */
export const statusPath = (s) =>
  s.local && s.id ? '/@' + encodeURIComponent(s.author.username) + '/' + encodeURIComponent(s.id) : '/notes/?uri=' + encodeURIComponent(s.uri);

const ICONS = {
  reply: '<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/>',
  boost: '<path d="m17 2 4 4-4 4"/><path d="M3 11v-1a4 4 0 0 1 4-4h14"/><path d="m7 22-4-4 4-4"/><path d="M21 13v1a4 4 0 0 1-4 4H3"/>',
  like: '<path d="M19 14c1.49-1.46 3-3.21 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.76 0-3 .5-4.5 2-1.5-1.5-2.74-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4.05 3 5.5l7 7Z"/>',
  link: '<path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/>',
  user: '<path d="M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2"/><circle cx="12" cy="7" r="4"/>',
  bookmark: '<path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>',
  pin: '<path d="M12 17v5"/><path d="M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z"/>',
  edit: '<path d="M12 20h9"/><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z"/>',
  trash: '<path d="M3 6h18"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/>',
};
export const icon = (name) =>
  '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
  ICONS[name] + '</svg>';

const URL_RE = /https?:\/\/[^\s<>"']+/g;
const TAG_RE = /(^|[^\p{L}\p{N}_&\/#])#([\p{L}\p{N}_]{1,64})/gu;
const MENTION_RE = /(^|[\s(])@([A-Za-z0-9_][A-Za-z0-9_.-]*[A-Za-z0-9_])(?:@([A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*(?::\d{1,5})?))?/g;

function linkWords(escaped, bareMentions) {
  return escaped
    .replace(TAG_RE, (m, pre, tag) => (/^\d+$/.test(tag) ? m : pre + '<a class="hashtag" href="/tags/?tag=' + encodeURIComponent(tag.toLowerCase()) + '">#' + tag + '</a>'))
    .replace(MENTION_RE, (m, pre, user, domain) =>
      !domain && !bareMentions ? m : pre + '<a class="mention" href="/@' + encodeURIComponent(user) + (domain ? '@' + encodeURIComponent(domain) : '') + '">@' + user + (domain ? '@' + domain : '') + '</a>');
}

/**
 * Escape text and link URLs, #hashtags and @mentions. Bare "@user" is only linked
 * for local text: remote HTML drops the server of the mentioned account.
 */
export function richText(text, bareMentions = true) {
  const src = String(text ?? '');
  let out = '';
  let last = 0;
  for (const m of src.matchAll(URL_RE)) {
    out += linkWords(esc(src.slice(last, m.index)), bareMentions);
    out += '<a href="' + esc(m[0]) + '" target="_blank" rel="nofollow noopener noreferrer">' + esc(m[0]) + '</a>';
    last = m.index + m[0].length;
  }
  return out + linkWords(esc(src.slice(last)), bareMentions);
}

function count(n) {
  return n > 0 ? '<span>' + n + '</span>' : '';
}

const QUICK_EMOJI = ['👍', '❤️', '😆', '😮', '😢', '🎉', '🙏'];

function reactionsHTML(s) {
  const chips = (s.reactions || [])
    .map((r) => '<button type="button" class="reaction-chip' + (r.me ? ' is-on' : '') + '" data-act="react" data-emoji="' + esc(r.emoji) + '" aria-pressed="' + r.me + '">' +
      '<span>' + esc(r.emoji) + '</span> ' + r.count + '</button>')
    .join('');
  const picker = '<div class="react-picker hidden">' + QUICK_EMOJI.map((e) => '<button type="button" data-act="react" data-emoji="' + e + '">' + e + '</button>').join('') + '</div>';
  return '<div class="reactions">' + chips + '</div>' + picker;
}

function pollHTML(s, own) {
  const p = s.poll;
  if (!p) return '';
  const total = p.multiple ? Math.max(p.voters_count, 1) : Math.max(p.options.reduce((n, o) => n + o.votes, 0), 1);
  const ends = p.expires_at ? (p.expired ? 'Closed' : 'Ends ' + new Date(p.expires_at).toLocaleString()) : '';
  const meta = '<div class="poll-meta muted">' + p.voters_count + ' voter' + (p.voters_count === 1 ? '' : 's') + (ends ? ' · ' + esc(ends) : '') + '</div>';
  if (p.voted || p.expired || own) {
    const max = Math.max(...p.options.map((o) => o.votes));
    return '<div class="poll">' + p.options.map((o, i) => {
      const pct = Math.round((o.votes / total) * 100);
      return '<div class="poll-result' + (o.votes === max && max > 0 ? ' is-top' : '') + '"><span class="poll-bar" style="width:' + pct + '%"></span>' +
        '<span class="poll-label">' + esc(o.title) + ((p.own_votes || []).includes(i) ? ' ✓' : '') + '</span><span class="poll-pct">' + pct + '%</span></div>';
    }).join('') + meta + '</div>';
  }
  const type = p.multiple ? 'checkbox' : 'radio';
  const name = 'poll-' + esc(s.id || s.uri);
  return '<div class="poll">' + p.options.map((o, i) =>
    '<label class="poll-option"><input type="' + type + '" name="' + name + '" value="' + i + '"> ' + esc(o.title) + '</label>').join('') +
    '<div class="poll-foot"><button type="button" class="btn-outline btn-xs" data-act="vote">Vote</button>' + meta + '</div></div>';
}

function statusHTML(s, { large = false, viewer = null, showPinned = false } = {}) {
  const a = s.author;
  const own = viewer && a.local && a.username === viewer.username;
  const pinnedTag = showPinned && s.pinned ? '<div class="boost-tag">' + icon('pin') + 'Pinned</div>' : '';
  const edited = s.edited_at
    ? '<button type="button" class="post-edited" data-act="history" title="Edited ' + esc(new Date(s.edited_at).toLocaleString()) + '">· edited</button>'
    : '';
  const vis = s.visibility !== 'public' ? '<span class="vis-pill vis-' + esc(s.visibility) + '">' + esc(s.visibility === 'direct' ? 'direct message' : s.visibility) + '</span>' : '';
  const booster = s.boosted_by
    ? '<a class="boost-tag" href="' + profilePath(s.boosted_by) + '">' + icon('boost') + esc(s.boosted_by.display_name || s.boosted_by.username) + ' boosted</a>'
    : '';
  const reply = s.in_reply_to ? '<a class="reply-tag" href="/notes/?uri=' + encodeURIComponent(s.in_reply_to) + '">Replying to a note</a>' : '';
  const text = '<p class="post-text">' + richText(s.content, s.local) + '</p>';
  const body = s.content_warning ? '<details class="cw"><summary>' + esc(s.content_warning) + '</summary>' + text + mediaHTML({ ...s, sensitive: false }) + '</details>' : text;
  const canBoost = s.visibility === 'public' || s.visibility === 'unlisted';
  return (
    '<article class="post-card' + (large ? ' is-large' : '') + '" data-uri="' + esc(s.uri) + '">' +
    pinnedTag + booster +
    '<div class="post-row">' + avatarHTML(a, 'avatar', profilePath(a)) +
    '<div class="post-main"><div class="post-head">' +
    '<a class="post-author" href="' + profilePath(a) + '">' + esc(a.display_name || a.username) + '</a>' +
    '<span class="post-handle">@' + esc(a.acct) + '</span>' +
    '<a class="post-time" href="' + statusPath(s) + '" title="' + esc(new Date(s.created_at).toLocaleString()) + '">· ' + esc(relTime(s.created_at)) + '</a>' +
    edited + vis + '</div>' + reply + body + (s.content_warning ? '' : mediaHTML(s)) + pollHTML(s, own) + reactionsHTML(s) +
    '<div class="post-actions">' +
    '<button type="button" class="action-btn" data-act="reply" aria-label="Reply">' + icon('reply') + count(s.replies) + '</button>' +
    '<button type="button" class="action-btn act-boost' + (s.boosted ? ' is-on' : '') + '" data-act="boost" aria-label="Boost" aria-pressed="' + s.boosted + '"' + (canBoost ? '' : ' disabled') + '>' + icon('boost') + count(s.boosts) + '</button>' +
    '<button type="button" class="action-btn act-like' + (s.liked ? ' is-on' : '') + '" data-act="like" aria-label="Like" aria-pressed="' + s.liked + '">' + icon('like') + count(s.likes) + '</button>' +
    '<button type="button" class="action-btn act-react" data-act="react-open" aria-label="React" title="React">☺+</button>' +
    '<button type="button" class="action-btn act-bookmark' + (s.bookmarked ? ' is-on' : '') + '" data-act="bookmark" aria-label="Bookmark" title="Bookmark" aria-pressed="' + !!s.bookmarked + '">' + icon('bookmark') + '</button>' +
    '<button type="button" class="action-btn" data-act="copy" aria-label="Copy link">' + icon('link') + '</button>' +
    (own && canBoost ? '<button type="button" class="action-btn act-pin' + (s.pinned ? ' is-on' : '') + '" data-act="pin" aria-label="' + (s.pinned ? 'Unpin from profile' : 'Pin to profile') + '" title="' + (s.pinned ? 'Unpin from profile' : 'Pin to profile') + '" aria-pressed="' + !!s.pinned + '">' + icon('pin') + '</button>' : '') +
    (own && s.id ? '<button type="button" class="action-btn" data-act="edit" aria-label="Edit" title="Edit">' + icon('edit') + '</button>' : '') +
    (own ? '<button type="button" class="action-btn act-delete" data-act="delete" aria-label="Delete">' + icon('trash') + '</button>' : '') +
    (!s.local && safeURL(s.url) ? '<a class="action-btn" href="' + esc(safeURL(s.url)) + '" target="_blank" rel="noopener noreferrer nofollow" title="Open original">↗</a>' : '') +
    '</div></div></div></article>'
  );
}

export function emptyState(container, text) {
  container.innerHTML = '<div class="empty-state">' + esc(text) + '</div>';
}

/**
 * Render statuses and wire their actions. Options:
 *  empty, large, append, onReply(status); default opens the composer on home.
 */
export async function renderStatuses(container, statuses, opts = {}) {
  const viewer = await me;
  if (!opts.append && (!statuses || statuses.length === 0)) {
    emptyState(container, opts.empty || 'Nothing here yet.');
    return;
  }
  const html = statuses.map((s) => statusHTML(s, { large: opts.large, viewer, showPinned: opts.showPinned })).join('');
  if (opts.append) container.insertAdjacentHTML('beforeend', html);
  else container.innerHTML = html;

  const byURI = container._statuses || new Map();
  statuses.forEach((s) => byURI.set(s.uri, s));
  container._statuses = byURI;
  container.onclick = async (e) => {
    const btn = e.target.closest('button[data-act]');
    if (!btn) return;
    const card = btn.closest('.post-card');
    const s = byURI.get(card?.dataset.uri);
    if (!s) return;
    const act = btn.dataset.act;
    if (act === 'reveal') {
      btn.parentElement.classList.remove('is-sensitive');
      btn.remove();
      return;
    }
    if (act === 'history') {
      const open = card.querySelector('.edit-history');
      if (open) return open.remove();
      try {
        const { items } = await api('/api/v1/statuses/history?uri=' + encodeURIComponent(s.uri));
        const box = document.createElement('div');
        box.className = 'edit-history';
        box.innerHTML = '<div class="edit-history-title">Edit history</div>' + items.slice().reverse().map((v, i) =>
          '<div class="edit-version"><div class="muted">' + (i === 0 ? 'Current · ' : '') + esc(new Date(v.created_at).toLocaleString()) + '</div>' +
          (v.content_warning ? '<div class="muted">CW: ' + esc(v.content_warning) + '</div>' : '') +
          '<p class="post-text">' + richText(v.content, s.local) + '</p></div>').join('');
        card.querySelector('.post-main').appendChild(box);
      } catch (err) {
        toast(err.message);
      }
      return;
    }
    if (act === 'copy') {
      const url = s.local ? location.origin + statusPath(s) : s.url;
      try {
        await navigator.clipboard.writeText(url);
        toast('Link copied');
      } catch (_) {
        toast(url);
      }
      return;
    }
    if (!(await me)) return goLogin();
    if (act === 'reply') {
      if (opts.onReply) opts.onReply(s);
      else location.href = '/?reply=' + encodeURIComponent(s.uri) + '&to=' + encodeURIComponent(s.author.acct) + (s.visibility === 'direct' ? '&visibility=direct' : '');
      return;
    }
    const refresh = async (status) => {
      Object.assign(s, status);
      const fresh = document.createElement('div');
      fresh.innerHTML = statusHTML(s, { large: opts.large, viewer: await me, showPinned: opts.showPinned });
      card.replaceWith(fresh.firstChild);
    };
    if (act === 'react-open') {
      card.querySelector('.react-picker')?.classList.toggle('hidden');
      return;
    }
    if (act === 'react' || act === 'vote') {
      btn.disabled = true;
      try {
        let res;
        if (act === 'react') {
          const mine = (s.reactions || []).some((r) => r.emoji === btn.dataset.emoji && r.me);
          res = await api('/api/v1/statuses/react?uri=' + encodeURIComponent(s.uri) + '&emoji=' + encodeURIComponent(btn.dataset.emoji), { method: mine ? 'DELETE' : 'POST' });
        } else {
          const choices = [...card.querySelectorAll('.poll input:checked')].map((i) => Number(i.value));
          if (!choices.length) {
            btn.disabled = false;
            return toast('Choose an option first');
          }
          res = await api('/api/v1/statuses/vote?uri=' + encodeURIComponent(s.uri), { method: 'POST', body: { choices } });
        }
        await refresh(res.status);
      } catch (err) {
        toast(err.message);
        btn.disabled = false;
      }
      return;
    }
    if (act === 'edit') {
      if (card.querySelector('.edit-form')) return;
      const form = document.createElement('form');
      form.className = 'edit-form';
      form.innerHTML = '<input class="field-input" name="cw" maxlength="200" placeholder="Content warning (optional)">' +
        '<textarea class="field-input" name="content" rows="4" maxlength="5000"></textarea>' +
        '<div class="edit-form-actions"><button type="button" class="btn-outline btn-xs" data-cancel>Cancel</button>' +
        '<button type="submit" class="btn-pill btn-sm">Save</button></div>';
      form.cw.value = s.content_warning || '';
      form.content.value = s.content || '';
      const textEl = card.querySelector('.post-text, details.cw');
      textEl?.classList.add('hidden');
      textEl?.after(form);
      form.content.focus();
      form.querySelector('[data-cancel]').onclick = () => {
        form.remove();
        textEl?.classList.remove('hidden');
      };
      form.onsubmit = async (ev) => {
        ev.preventDefault();
        const save = form.querySelector('button[type=submit]');
        save.disabled = true;
        try {
          await api('/api/v1/posts/' + encodeURIComponent(s.id), {
            method: 'PUT',
            body: { content: form.content.value, content_warning: form.cw.value, sensitive: !!s.sensitive },
          });
          const { status } = await api('/api/v1/statuses?uri=' + encodeURIComponent(s.uri));
          await refresh(status);
          toast('Note updated');
        } catch (err) {
          toast(err.message);
          save.disabled = false;
        }
      };
      return;
    }
    if (act === 'bookmark' || act === 'pin') {
      const on = act === 'pin' ? s.pinned : s.bookmarked;
      btn.disabled = true;
      try {
        const { status } = await api('/api/v1/statuses/' + act + '?uri=' + encodeURIComponent(s.uri), { method: on ? 'DELETE' : 'POST' });
        await refresh(status);
        toast(act === 'pin' ? (on ? 'Unpinned' : 'Pinned to profile') : on ? 'Bookmark removed' : 'Bookmarked');
      } catch (err) {
        toast(err.message);
        btn.disabled = false;
      }
      return;
    }
    if (act === 'delete') {
      if (!confirm('Delete this note?')) return;
      try {
        await api('/api/v1/posts/' + encodeURIComponent(s.id), { method: 'DELETE' });
        card.remove();
        toast('Note deleted');
      } catch (err) {
        toast(err.message);
      }
      return;
    }
    const on = act === 'like' ? s.liked : s.boosted;
    btn.disabled = true;
    try {
      const { status } = await api('/api/v1/statuses/' + act + '?uri=' + encodeURIComponent(s.uri), { method: on ? 'DELETE' : 'POST' });
      Object.assign(s, { liked: status.liked, boosted: status.boosted, likes: status.likes, boosts: status.boosts });
      const fresh = document.createElement('div');
      fresh.innerHTML = statusHTML(s, { large: opts.large, viewer: await me });
      card.replaceWith(fresh.firstChild);
    } catch (err) {
      toast(err.message);
      btn.disabled = false;
    }
  };
}

/** "Load more" button that calls loadPage(before) until it returns no items. */
export function pager(container, loadPage) {
  const btn = document.createElement('button');
  btn.type = 'button';
  btn.className = 'load-more';
  btn.textContent = 'Load more';
  container.after(btn);
  let last = null;
  const set = (items) => {
    last = items && items.length ? items[items.length - 1] : null;
    btn.classList.toggle('hidden', !last || items.length < 20);
  };
  btn.onclick = async () => {
    if (!last) return;
    btn.disabled = true;
    try {
      set(await loadPage(last));
    } finally {
      btn.disabled = false;
    }
  };
  return { set, reset: () => btn.classList.add('hidden') };
}
