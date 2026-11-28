// The comments page: every comment, in the report's place (the terminal's
// comments screen). l, the bar's コメント N or the page's own way back
// (← 報告: the report's title) switch between the two; the band stays as
// it is (its notices inert here), the bar keeps its keys. Its head says where it came from and what it
// is (コメント N: as many as the AI has not settled). The cursor is on a
// comment while it is shown; its keys are page's (CommentHints, ToReport),
// and enter goes to the comment's line.

import { el, plain } from '../dom.js';
import { panelRow } from '../parts/comment.js';
import { index, panelOrder } from '../state.js';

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
  const cs = panelOrder(cx.page);
  const out = [];
  if (!cs.length) out.push(el('p', 'msg', cx.words('noComments')));
  // Said once for all, not under each comment.
  if (cs.some((c) => c.Note === cx.words('notSent'))) out.push(el('p', 'cnote quiet', cx.words('notSent')));
  const byTarget = index(cx.page).byTarget;
  for (const c of cs) {
    const key = '#l:' + c.N;
    const r = panelRow(cx, c, key, !!(c.Target && byTarget.has(c.Target)));
    cx.rows.set(key, r);
    out.push(r);
  }
  list.replaceChildren(...out);
}

export const covers = {"mode": {"comments": ["every state; cursor on a comment"]}, "status": {"対応済": ["every state; cursor on a comment"]}, "settle": {"done": ["every state; cursor on a comment"]}, "hint": {"edit": ["every state; cursor on a comment"], "retract": ["every state; cursor on a comment"], "report": ["every state; cursor on a comment", "no comments yet"]}};

export const differences = {"comments-page": ["every state; cursor on a comment", "no comments yet"], "comments-scrolled": ["scrolled to the cursor (the last comment)"], "image-edge": ["every state; cursor on a comment"]};

export const variants = [
  { name: 'every state; cursor on a comment', fixture: 'comments', ui: { panel: true, mode: 'comments', cur: '#l:first' }, responsive: true },
  { name: 'no comments yet', fixture: 'empty', ui: { panel: true, mode: 'comments' } },
  { name: 'scrolled to the cursor (the last comment)', fixture: 'comments', ui: { panel: true, mode: 'comments', cur: '#l:last' }, scroll: 'comments-scrolled', h: 520 },
];
