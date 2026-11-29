// The comments page: every comment, in the report's place (the terminal's
// comments screen). l, the bar's コメント N or the page's own way back
// (← 報告: the report's title) switch between the two; the band stays as
// it is (its notices inert here), the bar keeps its keys. Its head says where it came from and what it
// is (コメント N: as many as the AI has not settled). The cursor is on a
// comment while it is shown; its keys are page's (CommentHints, ToReport),
// and enter goes to the comment's line.
//
// / opens the search field under the heading (on the page, not over it):
// what it holds narrows the list to the comments the server found
// (page.Found), the words marked in each.

import { el, plain } from '../dom.js';
import { panelRow } from '../parts/comment.js';
import { found, index, panelOrder, searching, shownComments } from '../state.js';

// open is how many comments the AI has not settled (コメント N).
export const open = (page) => ((page && page.Comments) || []).filter((c) => !c.Finished).length;

export function draw(cx, cpage) {
  cpage.hidden = !cx.ui.panel;
  const list = cpage.querySelector('.clist');
  if (!cx.ui.panel) { list.replaceChildren(); return; }
  const t = (cx.page.Things || []).find((x) => x.Kind === 'title');
  const title = t ? plain(t.Title) : '';
  const crumb = cpage.querySelector('.crumb');
  crumb.textContent = '← 報告' + (title ? ': ' + title : '');
  crumb.disabled = cx.ui.mode === 'editor'; // as the bar's ← 報告: the editor first
  cpage.querySelector('.chead').replaceChildren('コメント', el('span', 'n quiet', String(open(cx.page))));
  // The field: shown while it has the focus or the list is narrowed. Its
  // text is the person's: set only when it differs (never under an input
  // method composing).
  const box = cpage.querySelector('.cfind');
  box.hidden = !(cx.ui.finding || searching(cx.ui));
  const input = box.querySelector('input');
  if (input.value !== (cx.ui.find || '')) input.value = cx.ui.find || '';
  const all = panelOrder(cx.page);
  const cs = shownComments(cx.page, cx.ui);
  const f = found(cx.page, cx.ui);
  const out = [];
  if (!all.length) out.push(el('p', 'msg', cx.words('noComments')));
  else if (!cs.length) out.push(el('p', 'msg quiet', cx.words('noFound')));
  // Said once for all, not under each comment.
  if (cs.some((c) => c.Note === cx.words('notSent'))) out.push(el('p', 'cnote quiet', cx.words('notSent')));
  const byTarget = index(cx.page).byTarget;
  for (const c of cs) {
    const key = '#l:' + c.N;
    const r = panelRow(cx, c, key, !!(c.Target && byTarget.has(c.Target)), f && f.Hits[c.N]);
    cx.rows.set(key, r);
    out.push(r);
  }
  list.replaceChildren(...out);
}

export const covers = {"mode": {"comments": ["every state; cursor on a comment"]}, "status": {"対応済": ["every state; cursor on a comment"]}, "settle": {"done": ["every state; cursor on a comment"]}, "hint": {"edit": ["every state; cursor on a comment"], "retract": ["every state; cursor on a comment"], "report": ["every state; cursor on a comment", "no comments yet"], "find": ["every state; cursor on a comment"], "found": ["searched: 直 (the words marked, the others gone)"], "unfind": ["searched: 直 (the words marked, the others gone)"]}};

export const differences = {"comments-page": ["every state; cursor on a comment", "no comments yet"], "comments-scrolled": ["scrolled to the cursor (the last comment)"], "image-edge": ["every state; cursor on a comment"], "comments-found": ["searched: 直 (the words marked, the others gone)"]};

export const variants = [
  { name: 'every state; cursor on a comment', fixture: 'comments', ui: { panel: true, mode: 'comments', cur: '#l:first' }, responsive: true },
  { name: 'no comments yet', fixture: 'empty', ui: { panel: true, mode: 'comments' } },
  { name: 'scrolled to the cursor (the last comment)', fixture: 'comments', ui: { panel: true, mode: 'comments', cur: '#l:last' }, scroll: 'comments-scrolled', h: 520 },
  { name: 'searched: 直 (the words marked, the others gone)', fixture: 'found', ui: { panel: true, mode: 'comments', cur: '#l:first', find: '直' }, responsive: true },
  { name: 'searched: nothing found', fixture: 'notfound', ui: { panel: true, mode: 'comments', cur: '#l:first', find: 'みつからない語' } },
  { name: 'the search field opened (nothing typed yet)', fixture: 'comments', ui: { panel: true, mode: 'comments', cur: '#l:first', finding: true } },
];
