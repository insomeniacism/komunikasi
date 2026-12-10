// App shell behaviour shared by every page (theme, account box, node status).
import { $, api, me, instance, avatar, profilePath, goLogin, esc } from './app.js';

const THEME_KEY = 'komunikasi_theme';
const root = document.documentElement;

function syncThemeLabel() {
  const label = $('theme-label');
  if (label) label.textContent = root.dataset.theme === 'dark' ? 'Light mode' : 'Dark mode';
}

function toggleTheme() {
  const next = root.dataset.theme === 'dark' ? 'light' : 'dark';
  root.dataset.theme = next;
  try {
    localStorage.setItem(THEME_KEY, next);
  } catch (_) {}
  syncThemeLabel();
}

syncThemeLabel();
document.querySelectorAll('[data-theme-toggle]').forEach((b) => b.addEventListener('click', toggleTheme));

// Compose buttons focus the composer when present, otherwise open it on home.
document.querySelectorAll('[data-compose]').forEach((b) =>
  b.addEventListener('click', async () => {
    if (!(await me)) return goLogin();
    const box = $('post-content');
    if (box) {
      window.scrollTo({ top: 0, behavior: 'smooth' });
      setTimeout(() => box.focus(), 150);
    } else {
      location.href = '/?compose=1';
    }
  }),
);

me.then(async (user) => {
  if (!user) return;
  const info = await instance;
  const handle = '@' + user.username + (info.account_domain ? '@' + info.account_domain : '');
  const av = $('rail-avatar');
  if (av) avatar(av, user.username, user.avatar);
  const display = $('rail-display');
  const handleEl = $('rail-handle');
  if (display) display.textContent = display.title = user.display_name || user.username;
  if (handleEl) handleEl.textContent = handleEl.title = handle;
  document.querySelectorAll('[data-auth="guest"]').forEach((el) => el.classList.add('hidden'));
  document.querySelectorAll('[data-auth="user"]').forEach((el) => el.classList.remove('hidden'));
  if (user.role === 'admin' || user.role === 'moderator') {
    document.querySelectorAll('[data-auth="staff"]').forEach((el) => el.classList.remove('hidden'));
  }
  document.querySelectorAll('[data-profile-link]').forEach((el) => (el.href = profilePath(user)));
  pollUnread();
});

// Unread notification badge; polls lightly and pauses while the tab is hidden.
async function pollUnread() {
  const badges = document.querySelectorAll('[data-unread]');
  if (!badges.length) return;
  const tick = async () => {
    if (document.hidden) return;
    try {
      const { unread } = await api('/api/v1/notifications/unread');
      badges.forEach((b) => {
        b.textContent = unread > 99 ? '99+' : String(unread);
        b.classList.toggle('hidden', !unread);
      });
    } catch (_) {}
  };
  tick();
  setInterval(tick, 60000);
  document.addEventListener('visibilitychange', tick);
}

$('rail-logout')?.addEventListener('click', async () => {
  try {
    await api('/api/v1/auth/logout', { method: 'POST' });
  } catch (_) {}
  location.href = '/';
});

// Trending hashtags widget (wide layouts only).
const trend = $('trending');
if (trend && getComputedStyle(trend.closest('aside') || trend).display !== 'none') {
  api('/api/v1/tags/trending')
    .then(({ items }) => {
      if (!items.length) return;
      $('trending-list').innerHTML = items
        .map((t) => '<a class="widget-row trend-row" href="/tags/?tag=' + encodeURIComponent(t.tag) + '"><span>#' + esc(t.tag) + '</span><span class="widget-value">' + t.count + '</span></a>')
        .join('');
      trend.classList.remove('hidden');
    })
    .catch(() => {});
}

// Node status widget (only present on wide layouts).
const dbEl = $('status-mariadb');
const rdEl = $('status-redis');
if (dbEl && rdEl && getComputedStyle(dbEl.closest('aside') || dbEl).display !== 'none') {
  const set = (el, state) => {
    el.textContent = state;
    el.className = 'status-dot ' + (state === 'up' ? 'is-ok' : 'is-bad');
  };
  fetch('/healthz', { cache: 'no-store' })
    .then((r) => r.json())
    .then((d) => {
      set(dbEl, d.mariadb || 'down');
      set(rdEl, d.redis || 'down');
    })
    .catch(() => {
      set(dbEl, 'offline');
      set(rdEl, 'offline');
    });
  instance.then((info) => {
    if ($('status-reg')) $('status-reg').textContent = info.registrations ? 'Open' : 'Closed';
    if ($('status-version') && info.version) $('status-version').textContent = info.version;
  });
}
