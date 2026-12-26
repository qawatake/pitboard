// Code: a fenced block. It keeps its lines as written and never scrolls:
// a line longer than the box wraps anywhere and goes on under the line's
// own indent (after a diff's sign), as on the terminal. A diff is colored
// by page's meaning (DiffColor: + move, - bad, @@ quiet), all one weight;
// a shell in the code colors page worked out (CodeLines: runs of
// keyword, builtin, string, comment), the same as on the terminal; any
// other block in one color (CodeBase: plain).
// Its copy button (top right, on hover and on focus) copies its lines as
// written (t.Code, not the colored runs).

import { el } from '../dom.js';

const TAB = 4; // the CSS tab-size

// hangOf is where a wrapped line goes on: past its indentation (tabs as
// drawn) and, in a diff, its sign. Counted in columns of the mono font.
export function hangOf(line, diff) {
  let col = 0;
  let i = 0;
  if (diff && /^[+\- ]/.test(line)) { col = 1; i = 1; }
  for (; i < line.length; i++) {
    if (line[i] === ' ') col++;
    else if (line[i] === '\t') col += TAB - (col % TAB);
    else break;
  }
  return i >= line.length ? 0 : col;
}

export function diffClass(l) {
  if (l.startsWith('@@')) return 'quiet';
  if (l.startsWith('+')) return 'move';
  if (l.startsWith('-')) return 'bad';
  return '';
}

export function draw(cx, t) {
  const pre = el('pre', 'code');
  const code = el('code', t.CodeBase ? 'c-' + t.CodeBase : '');
  const diff = t.Lang === 'diff';
  (t.Code || []).forEach((l, i) => {
    const runs = t.CodeLines && t.CodeLines[i];
    const line = el('span', 'cl' + (diff && diffClass(l) ? ' ' + diffClass(l) : ''), runs ? '' : l);
    for (const r of runs || []) line.appendChild(r.Color ? el('span', 'c-' + r.Color, r.Text) : document.createTextNode(r.Text));
    const h = Math.min(hangOf(l, diff), 24);
    if (h) line.style.setProperty('--hang', String(h));
    code.appendChild(line);
  });
  pre.appendChild(code);
  // The copy button: top right, shown on hover and on focus (Tab reaches
  // it); it copies the lines as written (main.js: data-copy).
  const b = el('button', 'copybtn', cx.words('copy'));
  b.type = 'button';
  b.dataset.copy = (t.Code || []).join('\n');
  // Read out with what it copies: its first line that is not blank, cut.
  const head = ((t.Code || []).find((l) => l.trim() !== '') || '').trim();
  b.setAttribute('aria-label', cx.words('copy') + ': ' + (head.length > 40 ? head.slice(0, 39) + '…' : head));
  pre.appendChild(b);
  return pre;
}

const bodyCode = (item, lang) => (p) => {
  const it = p.Things.flatMap(function all(t) { return [t, ...(t.Kids || []).flatMap(all)]; }).find((t) => t.Target === item);
  return it && (it.Body || []).find((b) => b.Kind === 'code' && (lang == null || b.Lang === lang));
};

export const covers = {"kind": {"code": ["plain"]}};

export const variants = [
  { name: 'plain', pick: (p) => p.Things.flatMap((t) => t.Kids || []).find((t) => t.Kind === 'code') },
  { name: 'diff', pick: bodyCode('olddiff', 'diff'), openAlso: ['olddiff'] },
  { name: 'shell: the code colors', pick: bodyCode('shcmd', 'sh'), openAlso: ['shcmd'] },
  { name: 'longer than its box: wraps under its indent', fixture: 'long', pick: bodyCode('url'), openAlso: ['url'] },
  { name: 'its copy button, on focus', fixture: 'code', pick: bodyCode('many'), openAlso: ['many'], focus: '.copybtn' },
];
