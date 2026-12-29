// Drawing: the page's DOM from (page, uiState) only. No fetch, no timer,
// no listener, no global: the live page (main.js) and the gallery
// (gallery.js) both draw with it. memo keeps what was drawn (rows by key,
// the editor's text area) so that drawing again changes only what
// differs; a fresh memo draws the same thing from nothing. env is where
// things are (env.imageURL(n)).
//
// Each part of the report (parts/*.js) and each layer of the page
// (layers/*.js) draws itself and lists its own variants next to its code
// (docs/spec/web-states.md).
//
// fit() is the one step that needs the page laid out: it leaves keys out
// of a bar with no room, puts the right-end words of a narrow list on
// lines of their own, and says which open notices are too tall to pin.

import { el } from './dom.js';
import { markOf, patch, rightOf } from './parts/row.js';
import { codesOf, index, isOpen, letterAt, words } from './state.js';
import * as notice from './parts/notice.js';
import * as section from './parts/section.js';
import * as item from './parts/item.js';
import * as ask from './parts/ask.js';
import * as door from './parts/door.js';
import * as fold from './parts/fold.js';
import * as text from './parts/text.js';
import * as code from './parts/code.js';
import * as comment from './parts/comment.js';
import * as editor from './layers/editor.js';
import * as help from './layers/help.js';
import * as comments from './layers/comments.js';
import * as goto from './layers/goto.js';
import * as copy from './layers/copy.js';
import * as banners from './layers/banners.js';
import * as bar from './layers/bar.js';
import * as image from './layers/image.js';

// The modules, for the gallery: the parts of the report, the layers of
// the page.
export const PARTS = { notice, section, item, ask, door, fold, text, code, comment };
export const LAYERS = { bar, goto, copy, editor, help, comments, image, banners };

export function newMemo() {
  return { cache: new Map(), rows: new Map(), editor: null, curRow: null };
}

// createApp makes the page's frame (empty): the scrolling page (the
// connection banner, the pinned band, the report, and the comments page
// that takes the report's place), the bottom (message, keys), and what
// floats over them (keys, an image).
export function createApp() {
  const app = el('div', 'app');
  const scroller = el('div', 'scroller');
  const skip = el('a', 'skip', '報告へ');
  skip.href = '#board';
  const banner = el('div', 'banner');
  banner.setAttribute('role', 'alert');
  banner.hidden = true;
  const top = el('header', 'top');
  const notices = el('div', 'notices');
  notices.setAttribute('aria-label', 'お知らせ');
  const summary = el('div', 'summary');
  summary.setAttribute('aria-label', '状況');
  top.append(notices, summary);
  const board = el('main', 'board');
  board.id = 'board';
  board.tabIndex = -1;
  board.setAttribute('aria-label', '報告');
  const cpage = el('section', 'cpage');
  cpage.tabIndex = -1;
  cpage.setAttribute('aria-label', 'コメント');
  cpage.hidden = true;
  const crumb = el('button', 'crumb');
  crumb.type = 'button';
  crumb.dataset.act = 'report';
  const ch = el('h1', 'chead');
  // The search field (/): made once, so that what is typed (and an input
  // method's composing) lives across drawing.
  const cfind = el('label', 'cfind');
  cfind.hidden = true;
  const fin = el('input');
  fin.type = 'text';
  fin.autocomplete = 'off';
  fin.spellcheck = false;
  fin.setAttribute('enterkeyhint', 'search');
  fin.setAttribute('aria-label', 'コメントを探す');
  cfind.append(el('kbd', 'fkey', '/'), fin);
  cpage.append(crumb, ch, cfind, el('div', 'clist'));
  scroller.append(skip, banner, top, board, cpage);

  const foot = el('footer', 'foot');
  const status = el('div', 'status');
  status.setAttribute('role', 'status');
  status.setAttribute('aria-live', 'polite');
  const nav = el('nav', 'bar');
  nav.setAttribute('aria-label', 'キー');
  const hints = el('span', 'hints');
  const cb = el('button', 'b-comments');
  cb.type = 'button';
  nav.append(hints, cb);
  foot.append(status, nav);

  const hl = el('div', 'help overlay');
  hl.setAttribute('role', 'dialog');
  hl.setAttribute('aria-modal', 'true');
  hl.setAttribute('aria-label', 'キー');
  hl.hidden = true;
  const sheet = el('div', 'sheet');
  const h = el('h2', '', 'キー');
  h.tabIndex = -1;
  const close = el('button', 'help-close');
  close.type = 'button';
  close.dataset.act = 'closeHelp';
  close.append(el('kbd', '', 'esc'), ' 閉じる');
  sheet.append(h, el('dl'), close);
  hl.append(sheet);

  const viewer = el('div', 'viewer overlay');
  viewer.setAttribute('role', 'dialog');
  viewer.setAttribute('aria-modal', 'true');
  viewer.setAttribute('aria-label', '画像');
  viewer.hidden = true;
  const vc = el('button', 'viewer-close');
  vc.type = 'button';
  vc.dataset.act = 'closeImage';
  vc.append(el('kbd', '', 'esc'), ' 閉じる');
  viewer.append(el('img'), vc);

  app.append(scroller, foot, hl, viewer);
  return app;
}

const q = (root, sel) => root.querySelector(sel);

// context is what every part draws with.
function context(page, ui, memo, env) {
  const cx = {
    page, ui, memo, env, rows: new Map(),
    words: (k) => words(page, k),
    isOpen: (t) => isOpen(ui, t),
    collect: null,
  };
  cx.things = (ts) => things(cx, ts, false);
  cx.line = (t, box) => line(cx, t, box);
  return cx;
}

// line makes box, the drawing of line of text t (page.Thing.Line: the
// title, a heading, a paragraph, code, a list line, a line of an opened
// body), a line one can point at: the cursor's when it is ui.cur, what a
// click or Tab goes to, with what the person wrote on it at its right end.
// A line nobody points at (in a notice's body) stays as it is.
function line(cx, t, box) {
  if (!t.Line) return box;
  box.classList.add('line');
  box.dataset.nav = t.Key;
  box.tabIndex = -1;
  const r = t.Right || {};
  if (r.Input && r.Input.Text && !box.querySelector(':scope > .right')) box.appendChild(rightOf(t, false));
  // A line of an unread Look: its mark in the mark column (marks puts it
  // there, however deep the line is).
  if (t.Mark === 'new' && !box.querySelector(':scope > .dot')) {
    box.classList.add('marked');
    box.prepend(markOf(t));
  }
  cx.rows.set(t.Key, box);
  if (cx.collect) cx.collect.push([t, box]);
  return box;
}

// things draws lines ts (top: the report's own, where a Fold is a heading).
function things(cx, ts, top) {
  const out = [];
  for (const t of ts || []) {
    switch (t.Kind) {
      case 'title': out.push(text.title(cx, t)); break;
      case 'section': section.draw(cx, t, out); break;
      default:
        if (t.Stop) out.push(rowOf(cx, t, { heading: top && t.Kind === 'fold' }));
        else out.push(text.block(cx, t));
    }
  }
  return out;
}

function rowOf(cx, t, opts) {
  switch (t.Kind) {
    case 'notice': return notice.draw(cx, t, opts);
    case 'ask': return ask.draw(cx, t, opts);
    case 'door': return door.draw(cx, t, opts);
    case 'fold': return fold.draw(cx, t, opts);
    case 'list': return text.listRow(cx, t, opts);
    default: return item.draw(cx, t, opts);
  }
}

// cursor marks the cursor's row (and only it): the class and aria-current.
function cursor(cx) {
  const { ui, memo } = cx;
  const now = ui.panel && !ui.cur.startsWith('#') ? null : memo.rows.get(ui.cur) || null;
  const prev = memo.curRow;
  // A row's button carries aria-current; a line of text, itself.
  const nav = (r) => r.querySelector(':scope > .rowbtn') || (r.dataset.nav ? r : null);
  if (prev && prev !== now) {
    prev.classList.remove('cur');
    prev.style.removeProperty('--cur-x');
    const b = nav(prev);
    if (b) b.removeAttribute('aria-current');
  }
  if (now) {
    now.classList.add('cur');
    const b = nav(now);
    if (b) b.setAttribute('aria-current', 'true');
    hang(now);
  }
  memo.curRow = now;
}

// hang puts the > of the cursor's line of text in the cursor's column, the
// one a row's > is in: the board's text edge less the gutter, 1rem in from
// its left (.board's padding). The line itself starts wherever its indent
// puts it, so the > is moved back by that much (--cur-x): on every line,
// at any depth, the > stays in one column, as on the terminal.
function hang(e) {
  if (!e.classList.contains('line')) return;
  const b = e.closest('.board');
  if (!b) return;
  const rem = parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;
  const col = b.getBoundingClientRect().left + rem;
  e.style.setProperty('--cur-x', (e.getBoundingClientRect().left - col) + 'px');
}

// marks puts the mark of each marked line of text (an unread Look's) in
// the mark column, the one a row's ● is in: one column right of the
// cursor's (hang), wherever the line's indent puts it (--mark-x).
function marks(app) {
  const b = app.querySelector('.board');
  if (!b) return;
  const rem = parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;
  const col = b.getBoundingClientRect().left + rem;
  for (const e of b.querySelectorAll('.line.marked')) {
    e.style.setProperty('--mark-x', (e.getBoundingClientRect().left - col) + 'px');
  }
}

// render draws (page, ui) into app (made by createApp). only: 'cursor'
// when nothing but the cursor (and the bar, which follows it) changed:
// the same result, without walking the report.
export function render(app, page, ui, memo, env, only) {
  const cx = context(page, ui, memo, env);
  app.dataset.mode = ui.mode;
  app.classList.toggle('offline', ui.conn !== 'live');
  app.classList.toggle('locked', ui.mode === 'help' || ui.mode === 'image');
  if (only === 'cursor') {
    cx.rows = memo.rows;
    cursor(cx);
    lineNums(cx);
    lineKeys(cx);
    copyKeys(cx);
    bar.draw(cx, q(app, '.foot'));
    return;
  }
  banners.connection(cx, q(app, '.banner'));

  const sum = q(app, '.summary');
  sum.replaceChildren();
  for (const w of page.Summary || []) sum.appendChild(el('span', 'word ' + w.Tone, w.Text));
  if (page.Hidden > 0) sum.appendChild(el('span', 'quiet word', `隠した行 ${page.Hidden}` + (ui.showHidden ? ' (表示中)' : '')));

  // Notices are pinned in the band at the top, but one opened too tall to
  // pin heads the page instead (as the terminal's).
  const pinned = [];
  const head = banners.head(cx);
  for (const t of page.Notices || []) (ui.unpinned[t.Key] ? head : pinned).push(rowOf(cx, t, {}));
  patch(q(app, '.notices'), pinned);
  patch(q(app, '.board'), [...head, ...things(cx, page.Things, true)]);
  // The comments page takes the report's place under the very same band
  // (its notices too: switching pages never moves the band), where the
  // notices are inert: the cursor and the keys are the comments'.
  q(app, '.board').hidden = !!ui.panel;
  q(app, '.notices').inert = !!ui.panel;
  // The skip link goes to the report: not there while it is hidden.
  q(app, '.skip').hidden = !!ui.panel;
  // Rows of lines no longer there are forgotten.
  for (const k of memo.cache.keys()) if (!cx.rows.has(k)) memo.cache.delete(k);

  comments.draw(cx, q(app, '.cpage'));
  memo.rows = cx.rows;
  cursor(cx);
  lineNums(cx);
  marks(app);
  lineKeys(cx);
  copyKeys(cx);
  editor.place(cx, app);
  help.draw(cx, q(app, '.help'));
  image.draw(cx, q(app, '.viewer'));
  bar.draw(cx, q(app, '.foot'));
}

// renderPart draws lines ts of page alone (a part's variant), with the
// page's frame around them, through the very path render takes: the same
// things() and the same mount point (.board, or the band for a notice),
// a line of the report's own top level drawn as at the top (a Fold there
// is a heading). Nothing is told how to look.
export function renderPart(app, page, ui, memo, env, ts) {
  const cx = context(page, ui, memo, env);
  app.classList.add('part');
  const top = ts.every((t) => (page.Things || []).includes(t));
  const notices = ts.filter((t) => (page.Notices || []).includes(t));
  patch(q(app, '.notices'), notices.map((t) => rowOf(cx, t, {})));
  const rest = ts.filter((t) => !notices.includes(t));
  patch(q(app, '.board'), top ? things(cx, rest, true) : things(cx, rest, false));
  memo.rows = cx.rows;
  cursor(cx);
  lineNums(cx);
  marks(app);
  lineKeys(cx);
  copyKeys(cx);
}

// lineNums shows, while g waits, the digits of the links of each line
// of text in the cursor's row (page.LinkRow: a line names its row in
// Row), and hides them on a line of another row drawn inside the
// cursor's (a line nested under a "- " row is a row of its own). A row
// shows them on itself and what it holds (row.js).
function lineNums(cx) {
  const i = cx.ui.mode === 'goto' ? index(cx.page) : null;
  const ct = i && i.things.get(cx.ui.cur);
  const cur = ct && (ct.Links || []).length ? ct.Row || ct.Key : null;
  for (const [k, box] of cx.rows) {
    if (!box.classList.contains('line')) continue;
    // (a line one does not stop at, a notice's, goes as its row does)
    const t = cur && i.things.get(k);
    const on = !!(t && (t.Row || t.Key) === cur);
    box.classList.toggle('nums', on);
    box.classList.toggle('numsoff', !!t && !on);
  }
}

// lineKeys puts, while g waits, the letter of each place that is a line
// of text (a marked one: the first line of an unread Look) in the
// cursor's column, as a row's goes in its gutter (row.js) and a Section's
// at its heading (section.js); and takes it away after. The line may be
// drawn inside a row kept from before (cx.memo): it is put on the line as
// it is now, however it was drawn.
function lineKeys(cx) {
  for (const [k, box] of cx.rows) {
    if (!box.classList.contains('line') || box.matches('h2.section')) continue;
    const had = box.querySelector(':scope > .jumpkey.lkey');
    const letter = letterAt(cx.ui, cx.page, k);
    if (had && had.textContent === letter) continue;
    if (had) had.remove();
    if (!letter) continue;
    box.prepend(el('span', 'jumpkey lkey', letter));
    hang(box);
  }
}

// copyKeys puts, while y waits, the letter of each piece of code of the
// cursor's line (S.codesOf) before it, as the terminal does: before an
// inline code span, at the head of a Code block's first line; and takes
// them away after.
function copyKeys(cx) {
  for (const [, box] of cx.rows) for (const k of box.querySelectorAll('.copykey')) k.remove();
  if (cx.ui.mode !== 'copy') return;
  for (const c of codesOf(cx.ui, cx.page)) {
    const box = c.Letter && cx.rows.get(c.Key);
    if (!box) continue;
    const mark = el('span', 'jumpkey copykey', c.Letter);
    if (c.Span < 0) {
      // The first line that is not blank, as the terminal's (a blank
      // line has no row to carry it).
      const first = [...box.querySelectorAll('.cl')].find((l) => l.textContent.trim() !== '');
      if (first) first.prepend(mark);
      continue;
    }
    // A row's own code is in its title (what it holds is drawn in lines
    // of their own); a line's is in itself.
    const where = box.classList.contains('row') ? box.querySelector(':scope > .rowbtn .title') : box;
    const codes = where ? [...where.querySelectorAll('code.icode')] : [];
    if (codes[c.Span]) codes[c.Span].before(mark);
  }
}

// lines is how many lines box e takes (its line height from CSS).
function lines(e) {
  const lh = parseFloat(getComputedStyle(e).lineHeight) || 20;
  return Math.round(e.getBoundingClientRect().height / lh);
}

// lists lays out lists and head words as page says (lists.go): a head
// word run-in when "head: body" fits on one line, else a definition; a
// list (the list lines of one parent, up to a blank line) loose, a gap
// between all of its lines, when any of them takes more than one line.
// Both are measured with the right ends left out (.measure): a comment on
// a line does not change how it is laid out. Then, with them back, a
// definition whose head leaves its line's right end no room beside its
// first line is .full: the right end goes under the body.
function lists(app) {
  app.classList.add('measure');
  const heads = [...app.querySelectorAll('.hasHead')];
  for (const e of heads) e.classList.remove('def', 'full');
  const def = heads.map((e) => e.getClientRects().length && lines(e) > 1);
  heads.forEach((e, i) => e.classList.toggle('def', !!def[i]));
  const looks = [];
  for (const parent of new Set([...app.querySelectorAll('.li')].map((x) => x.parentElement))) {
    let group = [];
    const done = () => {
      const loose = group.some((li) => { const t = li.querySelector(':scope > .list > .lt'); return t && lines(t) > 1; });
      group.forEach((li, i) => looks.push([li, loose && i > 0]));
      group = [];
    };
    for (const c of parent.children) {
      if (!c.classList.contains('li') || c.querySelector(':scope > .list.gap')) done();
      if (c.classList.contains('li')) group.push(c);
    }
    done();
  }
  app.classList.remove('measure');
  for (const [li, loose] of looks) li.classList.toggle('loose', loose);
  const full = heads.map((e, i) => def[i] && headFull(e));
  heads.forEach((e, i) => e.classList.toggle('full', !!full[i]));
}

// headFull says whether the first line of definition e's head reaches its
// line's right end (placed beside it), or the room before that (.8em, as
// app.css .right). The head's box is as wide as the line, and a head that
// wraps may end its first line early: its text is what is measured, all of
// its boxes on that line (right-to-left text in it makes several, and the
// first is not the rightmost).
function headFull(e) {
  const right = e.closest('.line, .rowbtn').querySelector(':scope > .right');
  if (!right || !right.children.length) return false;
  const text = document.createRange();
  text.selectNodeContents(e.querySelector(':scope > .hw'));
  const rects = [...text.getClientRects()];
  if (!rects.length) return false;
  const end = Math.max(...rects.filter((r) => (r.top + r.bottom) / 2 < rects[0].bottom).map((r) => r.right));
  const room = 0.8 * parseFloat(getComputedStyle(right).fontSize);
  return end > right.firstElementChild.getBoundingClientRect().left - room;
}

// rightWidth is how wide a row's right end is beside its title with
// nothing squeezed: its words, an answer's text up to its own limit
// (22em), the gaps, and the room before it beside the title (.8em,
// app.css .right; below the title it has none, but the measure is the
// same in both places, so the choice never flips by itself).
function rightWidth(right) {
  const cs = getComputedStyle(right);
  const kids = [...right.children];
  let w = 0.8 * parseFloat(cs.fontSize) + (parseFloat(cs.columnGap) || 0) * Math.max(kids.length - 1, 0);
  for (const k of kids) w += k.classList.contains('ohead') ? oheadWidth(k) : k.getBoundingClientRect().width;
  return w;
}
const oheadWidth = (o) => Math.min(o.scrollWidth, 22 * parseFloat(getComputedStyle(o).fontSize));

// answerRoom is how wide an answer's text o may be beside its row's title:
// the title keeps min(24em, 60% of the row), the key and the words their
// whole width; the text gets the rest, up to 22em, down to none.
function answerRoom(r, o) {
  const rest = rightWidth(o.parentElement) - oheadWidth(o);
  return Math.max(0, Math.floor(Math.min(titleRoom(r) - rest, 22 * parseFloat(getComputedStyle(o).fontSize))));
}

// answerBelow is how wide an answer's text o may be on the line under its
// row's title: what the key and the words leave of the line, so that they
// stay on one line with it (the text shrinks first, to none; only words
// that do not fit even then wrap).
function answerBelow(r, o) {
  const b = r.querySelector(':scope > .rowbtn');
  const title = b && b.querySelector(':scope > .title');
  if (!title) return 0;
  const line = b.getBoundingClientRect().right - title.getBoundingClientRect().left;
  const rest = rightWidth(o.parentElement) - oheadWidth(o) - 0.8 * parseFloat(getComputedStyle(o.parentElement).fontSize);
  return Math.max(0, Math.floor(Math.min(line - rest - 1, oheadWidth(o))));
}

// titleRoom is how wide row r's right end may be beside its title: the
// title keeps min(24em, 60% of the row).
function titleRoom(r) {
  const b = r.querySelector(':scope > .rowbtn');
  const title = b && b.querySelector(':scope > .title');
  if (!title) return Infinity;
  const avail = b.getBoundingClientRect().right - title.getBoundingClientRect().left;
  return avail - Math.min(24 * parseFloat(getComputedStyle(b).fontSize), 0.6 * b.clientWidth);
}

// pad gives the page room at its end for what covers it at the bottom:
// the keys (--foot-h) and, while it is open, the floating m editor
// (--float-h, its height), so every line can be scrolled to above them.
// It returns the floating layers (the live page watches them grow).
export function pad(app) {
  app.style.setProperty('--foot-h', app.querySelector('.foot').offsetHeight + 'px');
  const fs = [...app.querySelectorAll('.editor.loose')];
  const fh = Math.max(0, ...fs.map((f) => f.offsetHeight));
  app.style.setProperty('--float-h', fh + 'px');
  return fs;
}

// fit adjusts what needs the page laid out, and says which open notices
// are too tall to pin (taller than 30% of the screen): a new unpinned set
// when it changed, else null.
export function fit(app, page, ui) {
  bar.fit(q(app, '.foot'));
  // A list whose right-end words do not fit beside the title has them on
  // lines of their own, every row alike: narrow, when they take more than
  // 40% of the width (as wide as they are); at any width, when the words
  // that never shrink leave the title less than its room (titleRoom).
  // Beside the title, an answer's text takes only what leaves the title
  // its room (answerRoom).
  for (const list of app.querySelectorAll('.notices, .board, .kids')) {
    const rows = [...list.children].filter((x) => x.classList && x.classList.contains('row'));
    let below = false;
    for (const r of rows) {
      const right = r.querySelector(':scope > .rowbtn > .right');
      const b = r.querySelector(':scope > .rowbtn');
      if (!right || !b || !right.children.length) continue;
      const w = rightWidth(right);
      if (app.clientWidth < 600 && w > b.clientWidth * 0.4) { below = true; break; }
      const o = right.querySelector(':scope > .ohead');
      if (w - (o ? oheadWidth(o) : 0) > titleRoom(r)) { below = true; break; }
    }
    list.classList.toggle('rights-below', below);
    for (const r of rows) {
      const o = r.querySelector(':scope > .rowbtn > .right > .ohead');
      if (o) o.style.maxWidth = (below ? answerBelow(r, o) : answerRoom(r, o)) + 'px';
    }
  }
  lists(app);
  // A narrower page has a narrower gutter: the line's > follows it.
  for (const line of app.querySelectorAll('.board .line.cur, .board .line:has(> .lkey)')) hang(line);
  marks(app);
  const h = app.clientHeight;
  let changed = false;
  const unpinned = { ...ui.unpinned };
  for (const r of q(app, '.notices').children) {
    const key = r.dataset && r.dataset.key;
    if (key && r.classList.contains('open') && r.offsetHeight > h * 0.3) { unpinned[key] = true; changed = true; }
  }
  for (const k of Object.keys(unpinned)) {
    const t = (page.Notices || []).find((x) => x.Key === k);
    if (!t || !isOpen(ui, t)) { delete unpinned[k]; changed = true; }
  }
  return changed ? unpinned : null;
}

export { comment, code };
