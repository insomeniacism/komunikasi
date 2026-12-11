// Icons from Phosphor (MIT, https://phosphoricons.com), inlined at build time.
// Only the icons imported here end up in the bundle.
import Home from '@phosphor-icons/core/assets/regular/house.svg?raw';
import User from '@phosphor-icons/core/assets/regular/user.svg?raw';
import Sun from '@phosphor-icons/core/assets/regular/sun.svg?raw';
import Moon from '@phosphor-icons/core/assets/regular/moon.svg?raw';
import Pen from '@phosphor-icons/core/assets/regular/pencil-simple-line.svg?raw';
import Search from '@phosphor-icons/core/assets/regular/magnifying-glass.svg?raw';
import Logout from '@phosphor-icons/core/assets/regular/sign-out.svg?raw';
import Refresh from '@phosphor-icons/core/assets/regular/arrow-clockwise.svg?raw';
import Back from '@phosphor-icons/core/assets/regular/arrow-left.svg?raw';
import Reply from '@phosphor-icons/core/assets/regular/chat-circle.svg?raw';
import Link from '@phosphor-icons/core/assets/regular/link-simple.svg?raw';
import Bell from '@phosphor-icons/core/assets/regular/bell.svg?raw';
import Settings from '@phosphor-icons/core/assets/regular/gear-six.svg?raw';
import Mail from '@phosphor-icons/core/assets/regular/envelope-simple.svg?raw';
import Shield from '@phosphor-icons/core/assets/regular/shield-check.svg?raw';
import Bookmark from '@phosphor-icons/core/assets/regular/bookmark-simple.svg?raw';
import Boost from '@phosphor-icons/core/assets/regular/repeat.svg?raw';
import Like from '@phosphor-icons/core/assets/regular/heart.svg?raw';
import Edit from '@phosphor-icons/core/assets/regular/pencil-simple.svg?raw';
import Pin from '@phosphor-icons/core/assets/regular/push-pin.svg?raw';
import Trash from '@phosphor-icons/core/assets/regular/trash.svg?raw';
import React from '@phosphor-icons/core/assets/regular/smiley.svg?raw';
import External from '@phosphor-icons/core/assets/regular/arrow-square-out.svg?raw';
import LikeFill from '@phosphor-icons/core/assets/fill/heart-fill.svg?raw';
import BookmarkFill from '@phosphor-icons/core/assets/fill/bookmark-simple-fill.svg?raw';
import PinFill from '@phosphor-icons/core/assets/fill/push-pin-fill.svg?raw';
import BoostFill from '@phosphor-icons/core/assets/fill/repeat-fill.svg?raw';

const REGULAR = { home: Home, user: User, sun: Sun, moon: Moon, pen: Pen, search: Search, logout: Logout, refresh: Refresh, back: Back, reply: Reply, link: Link, bell: Bell, settings: Settings, mail: Mail, shield: Shield, bookmark: Bookmark, boost: Boost, like: Like, edit: Edit, pin: Pin, trash: Trash, react: React, external: External };
const FILLED = { like: LikeFill, bookmark: BookmarkFill, pin: PinFill, boost: BoostFill };

const inner = (raw) => raw.slice(raw.indexOf('>') + 1, raw.lastIndexOf('</svg>'));

/** SVG markup for an icon; filled uses the solid variant when there is one. */
export function iconSVG(name, { filled = false, className = '' } = {}) {
  const raw = (filled && FILLED[name]) || REGULAR[name];
  if (!raw) return '';
  return '<svg' + (className ? ' class="' + className + '"' : '') + ' viewBox="0 0 256 256" fill="currentColor" aria-hidden="true">' + inner(raw) + '</svg>';
}
