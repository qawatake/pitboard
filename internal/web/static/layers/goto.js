// g: the page waits for a letter. Each place it can go (notices,
// Sections, top-level Folds, marked lines) shows its letter in the gutter,
// where the cursor goes (nothing moves), and the bar lists the places, as
// the terminal's does.

import { destText, el, keyLabel, plain } from '../dom.js';
import { cursorComment, index, places } from '../state.js';

// items is the bar while g waits: esc, then each place's letter and
// title ("… +N" for those past the 25th: no letter), then the cursor
// line's links (their digits and where they go;
// "… +N" for those past the ninth), then - back when a jump can be gone back, then g to the top (g g)
// until the time for it has passed (topGone).
export function items(cx, key) {
  const out = [key(cx, { Do: 'endGoto', Key: 'esc', Word: 'やめる' })];
  if (cx.ui.panel) {
    if (!cx.ui.topGone) out.push(key(cx, { Do: 'top', Key: 'g', Word: cx.words('top') }));
    const c = cursorComment(cx.page, cx.ui);
    if (c && !c.GoRefusal) out.push(key(cx, { Do: 'go', Key: 'o', Word: cx.words('go') }));
    return out;
  }
  let none = 0;
  for (const p of places(cx.ui, cx.page)) {
    if (!p.Letter) { none++; continue; }
    const b = key(cx, { Do: 'jumpTo', Key: p.Letter, Word: '' });
    b.replaceChildren(keyLabel(p.Letter, ''), el('span', 'jtitle', p.Title));
    out.push(b);
  }
  // Those with no letter, and those bar.fit leaves out, are one "… +N".
  if (none) {
    const m = el('span', 'barnote jmore', '… +' + none);
    m.dataset.n = String(none);
    out.push(m);
  }
  const i = index(cx.page);
  const t = i.things.get(cx.ui.cur);
  for (const l of (t && t.Links) || []) {
    if (!l.Num) continue;
    const to = i.things.get(i.byTarget.get(l.Target));
    const b = key(cx, { Do: 'follow', Key: String(l.Num), Word: '' });
    // An outside link is told from a row by ↗, as the terminal's list
    // does; one in the text shows its URL (nothing else shows it while g
    // waits), cut in the middle as the bar's destination is.
    let w;
    if (l.InText) {
      w = el('span', 'jtitle jurl');
      destText(w, l.URL.replace(/^https?:\/\//, ''));
      w.prepend(el('span', '', '↗\u00a0'));
    } else {
      w = el('span', 'jtitle', l.URL ? '↗ ' + l.Text : to ? plain(to.Title) : l.Text);
    }
    b.replaceChildren(keyLabel(String(l.Num), ''), w);
    out.push(b);
  }
  // Past the ninth, no digit (page.MaxLinks): how many, after the digits.
  const more = ((t && t.Links) || []).filter((l) => !l.Num).length;
  if (more) out.push(el('span', 'barnote linkmore', '… +' + more));
  if ((cx.ui.back || []).length) out.push(key(cx, { Do: 'back', Key: '-', Word: cx.words('back') }));
  if (!cx.ui.topGone) out.push(key(cx, { Do: 'top', Key: 'g', Word: cx.words('top') }));
  return out;
}

export const covers = {"mode": {"goto": ["g: letters in the gutter, the places in the bar"]}, "hint": {"back": ["g on a line with links: their digits, and - back"]}};

export const differences = {"link-digits": ["g on a line with links: their digits, and - back"]};

export const variants = [
  { name: 'g on a comment: top or its line', fixture: 'comments', ui: { panel: true, mode: 'goto', cur: '#l:1' }, responsive: true },
  { name: 'g: letters in the gutter, the places in the bar', ui: { mode: 'goto' }, responsive: true },
  { name: 'g on a line with links: their digits, and - back', ui: { mode: 'goto', cur: 'reply', open: { reply: true }, back: [{ cur: 'hook', y: 0 }] }, responsive: true },
  { name: 'g on a line with links out: their URLs', ui: { mode: 'goto', cur: 'refs', open: { refs: true } }, responsive: true },
  { name: 'g after 0.5 s: g 先頭 gone from the bar', ui: { mode: 'goto', topGone: true } },
];
