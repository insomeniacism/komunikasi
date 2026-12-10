// Shared client runtime: one small module, bundled and cached by Astro.

export const $ = (id) => document.getElementById(id);

export async function api(path, { method = 'GET', body } = {}) {
  const res = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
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

export function avatar(el, username) {
  el.textContent = (username || '?')[0].toUpperCase();
  el.style.background = colorFor(username);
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

export const profilePath = (u) => '/@' + encodeURIComponent(u);
export const notePath = (p) => profilePath(p.author_username) + '/' + encodeURIComponent(p.id);

const ICON_REPLY =
  '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/></svg>';
const ICON_LINK =
  '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/></svg>';

function postHTML(p, large) {
  const u = p.author_username;
  const vis = p.visibility && p.visibility !== 'public' ? '<span class="vis-pill">' + esc(p.visibility) + '</span>' : '';
  const reply = p.reply_to_id
    ? '<a class="reply-tag" href="/notes/' + encodeURIComponent(p.reply_to_id) + '">Replying to a note</a>'
    : '';
  return (
    '<article class="post-card' + (large ? ' is-large' : '') + '" data-id="' + esc(p.id) + '">' +
    '<a class="avatar" href="' + profilePath(u) + '" style="background:' + colorFor(u) + '" aria-hidden="true" tabindex="-1">' +
    esc((u || '?')[0].toUpperCase()) + '</a>' +
    '<div class="post-main"><div class="post-head">' +
    '<a class="post-author" href="' + profilePath(u) + '">' + esc(p.author_name || u) + '</a>' +
    '<span class="post-handle">@' + esc(u) + '</span>' +
    '<a class="post-time" href="' + notePath(p) + '" title="' + esc(new Date(p.created_at).toLocaleString()) + '">· ' +
    esc(relTime(p.created_at)) + '</a>' + vis + '</div>' + reply +
    '<p class="post-text">' + esc(p.content) + '</p>' +
    '<div class="post-actions">' +
    '<button type="button" class="action-btn" data-act="reply">' + ICON_REPLY + '<span>Reply</span></button>' +
    '<button type="button" class="action-btn" data-act="copy">' + ICON_LINK + '<span>Copy link</span></button>' +
    '</div></div></article>'
  );
}

export function emptyState(container, text) {
  container.innerHTML = '<div class="empty-state">' + esc(text) + '</div>';
}

/**
 * Render posts into container. onReply(post) is called for Reply clicks;
 * by default it opens the composer on the home page.
 */
export function renderPosts(container, posts, { empty = 'No notes yet.', large = false, onReply } = {}) {
  if (!posts || posts.length === 0) {
    emptyState(container, empty);
    return;
  }
  container.innerHTML = posts.map((p) => postHTML(p, large)).join('');
  const byId = new Map(posts.map((p) => [p.id, p]));
  container.onclick = async (e) => {
    const btn = e.target.closest('[data-act]');
    if (!btn) return;
    const post = byId.get(btn.closest('.post-card')?.dataset.id);
    if (!post) return;
    if (btn.dataset.act === 'reply') {
      if (!(await me)) return goLogin();
      if (onReply) onReply(post);
      else location.href = '/?reply=' + encodeURIComponent(post.id) + '&to=' + encodeURIComponent(post.author_username);
    } else {
      const url = location.origin + notePath(post);
      try {
        await navigator.clipboard.writeText(url);
        toast('Link copied');
      } catch (_) {
        toast(url);
      }
    }
  };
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

const safeURL = (u) => (/^https?:\/\//i.test(u || '') ? u : '');

/** Render public notes fetched from a remote server (read-only, links open the original). */
export function renderRemotePosts(container, posts, account) {
  if (!posts || posts.length === 0) {
    emptyState(container, 'No public notes to show from ' + account.domain + '.');
    return;
  }
  const name = esc(account.display_name || account.username);
  const letter = esc((account.username || '?')[0].toUpperCase());
  container.innerHTML = posts
    .map((p) => {
      const href = safeURL(p.url);
      const time = p.created_at ? relTime(p.created_at) : '';
      const timeHTML = href
        ? '<a class="post-time" href="' + esc(href) + '" target="_blank" rel="noopener noreferrer nofollow" title="' +
          esc(p.created_at ? new Date(p.created_at).toLocaleString() : '') + '">· ' + esc(time) + '</a>'
        : '<span class="post-time">· ' + esc(time) + '</span>';
      const body = p.content_warning
        ? '<details class="cw"><summary>' + esc(p.content_warning) + '</summary><p class="post-text">' + esc(p.content) + '</p></details>'
        : '<p class="post-text">' + esc(p.content) + '</p>';
      return (
        '<article class="post-card"><div class="avatar" style="background:' + colorFor(account.acct) + '" aria-hidden="true">' +
        letter + '</div><div class="post-main"><div class="post-head"><span class="post-author">' + name + '</span>' +
        '<span class="post-handle">@' + esc(account.acct) + '</span>' + timeHTML + '</div>' +
        (p.is_reply ? '<span class="reply-tag">Reply</span>' : '') + body + '</div></article>'
      );
    })
    .join('');
}
