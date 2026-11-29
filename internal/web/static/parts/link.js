// Link: one line, its title. A URL that opens (the server says so:
// t.Opens) makes the title itself the link, underlined: a click on it
// opens it (data-href: the row's button holds the title, so it is a span
// the click still finds, as a row link's is), and while g waits its digit
// goes before it. A path's title is not underlined: the viewer does not
// open it. Where it goes shows at the left of the bar while the cursor is
// on it (layers/bar.js), so the line is the same wherever the cursor is.

import { el } from '../dom.js';
import { row } from './row.js';

export function draw(cx, t, opts) {
  return row(cx, t, opts, (box) => {
    if (!t.Opens) return;
    const title = box.querySelector(':scope > .rowbtn > .title');
    title.classList.add('out');
    title.dataset.href = t.URL;
    title.dataset.opens = t.Opens;
    const l = (t.Links || []).find((x) => x.URL);
    if (l && l.Num) title.prepend(el('span', 'linknum jumpkey', String(l.Num)));
  });
}

export const covers = {"kind": {"link": ["path"]}, "opens": {"tab": ["URL, reacted n, waiting"], "app": ["own scheme (an app)"]}};

export const variants = [
  { name: 'path', pick: 'spec' },
  { name: 'URL, reacted n, waiting', pick: 'pr' },
  { name: 'long URL', fixture: 'long', pick: 'longlink' },
  { name: 'own scheme (an app)', fixture: 'long', pick: 'app' },
  { name: 'links out in a title and the contents', pick: 'refs', open: true },
  { name: 'hidden (H)', fixture: 'hidden', pick: 'h2' },
];
