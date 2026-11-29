// Link: a title and where it goes, always shown under it on the title's
// text edge (a URL is a link when the server says it opens: t.Opens; a
// path is text). The viewer itself does not open it.

import { anchor, el } from '../dom.js';
import { row } from './row.js';

export function draw(cx, t, opts) {
  return row(cx, t, opts, (box) => {
    const tg = el('div', 'target');
    if (t.Opens) {
      tg.appendChild(anchor(el('a', '', t.URL), t.URL, t.Opens));
    } else {
      tg.textContent = t.URL || t.Path;
    }
    box.appendChild(tg);
  });
}

export const covers = {"kind": {"link": ["path"]}, "opens": {"tab": ["URL, reacted n, waiting"], "app": ["own scheme (an app)"]}};

export const variants = [
  { name: 'path', pick: 'spec' },
  { name: 'URL, reacted n, waiting', pick: 'pr' },
  { name: 'long URL', fixture: 'long', pick: 'longlink' },
  { name: 'own scheme (an app)', fixture: 'long', pick: 'app' },
  { name: 'hidden (H)', fixture: 'hidden', pick: 'h2' },
];
