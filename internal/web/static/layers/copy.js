// y with more than one piece of code on the cursor's line: the page waits
// for a letter. Each piece shows its letter before it (render.js
// copyKeys), and the bar lists them with their first line, as the
// terminal's does: esc やめる, then a letter for each.

import { el, keyLabel } from '../dom.js';
import { codesOf } from '../state.js';

// title is what the list calls piece c: its first line that is not blank
// (page.CodeTitle).
const title = (c) => (c.Text.split('\n').find((l) => l.trim() !== '') || '').trim();

// items is the bar while y waits: esc, then each piece's letter and title.
export function items(cx, key) {
  const out = [key(cx, { Do: 'endCopy', Key: 'esc', Word: 'やめる' })];
  for (const c of codesOf(cx.ui, cx.page)) {
    if (!c.Letter) continue;
    const b = key(cx, { Do: 'copyTo', Key: c.Letter, Word: '' });
    b.replaceChildren(keyLabel(c.Letter, ''), el('span', 'jtitle', title(c)));
    out.push(b);
  }
  return out;
}

export const covers = {"mode": {"copy": ["y on a line with code: letters before each piece, the pieces in the bar"]}};

export const variants = [
  { name: 'y on a line with code: letters before each piece, the pieces in the bar', fixture: 'code', ui: { mode: 'copy', cur: 'many', open: { many: true } }, responsive: true },
];
