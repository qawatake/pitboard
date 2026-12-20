// pitboard in a browser: the wiring. The rules (what a line is, its marks,
// its signs, its words, what a key does on it and what to say when it does
// nothing) all come from the server (internal/page). state.js says how the
// page's own state changes, keys.js what a key means, render.js draws,
// net.js talks to the server; this file holds the state and does what
// only a live page does: focus, scrolling, timers, storage.

import { connect, Offline, Gone } from './net.js';
import { createApp, newMemo, render, fit, pad } from './render.js';
import * as S from './state.js';
import { intentOf } from './keys.js';
import { openOut, plain } from './dom.js';
import * as editorLayer from './layers/editor.js';
import * as barLayer from './layers/bar.js';

// The board's own path (/s/<id>): its calls are under it. The files are
// shared by every board.
const BASE = (location.pathname.match(/^\/s\/[^/]+/) || [''])[0];

const tabId = (() => {
  try {
    let id = sessionStorage.getItem('pitboard-tab');
    if (!id) {
      id = Array.from(crypto.getRandomValues(new Uint8Array(12)), (b) => b.toString(16).padStart(2, '0')).join('');
      sessionStorage.setItem('pitboard-tab', id);
    }
    return id;
  } catch { return 'tab'; }
})();

const store = {
  get(k) { try { return sessionStorage.getItem(k); } catch { return null; } },
  set(k, v) { try { sessionStorage.setItem(k, v); } catch { /* the draft lives only on screen */ } },
  del(k) { try { sessionStorage.removeItem(k); } catch { /* nothing */ } },
};
// A draft is the board's and its target's: the same line id or comment
// number on another board (another /s/<id>) is another draft.
const draftKey = (ed) => 'pitboard-draft:' + BASE + ':' + ed.kind + ':' + (ed.kind === 'edit' ? ed.n : ed.key);

const net = connect(BASE, tabId);
const env = { imageURL: (n) => BASE + '/api/image/' + n };
const app = createApp();
document.body.appendChild(app);
const $ = (sel) => app.querySelector(sel);
const scroller = $('.scroller');

let page = null;
let etag = '';
let ui = S.initial();
const memo = newMemo();
let composing = false;
let pending = false;
let hintSeq = 0;
let hintTimer = 0;
let retryTimer = 0;
let stream = null; // the event stream (reopen: after the board came back)
let returnTo = null; // where the focus goes back to when a dialog closes
const now = () => Date.now();
const textarea = () => $('.editor textarea');

// ---- drawing ----

// draw draws ui; only 'cursor' when nothing but the cursor moved.
function draw(only) {
  if (!page) return;
  if (only === 'cursor') {
    render(app, page, ui, memo, env, 'cursor');
    barLayer.fit($('.foot'));
    // The bar may have grown a line: the page's end clears it at once, so
    // the scroll that follows the cursor can reach the end.
    syncPadding();
    noteSeen();
    return;
  }
  // Keep what the person is looking at where it is on screen.
  const anchor = memo.rows.get(ui.cur) || $('.editor');
  const before = anchor && anchor.isConnected ? anchor.getBoundingClientRect().top : null;
  const ae = document.activeElement;
  const onRow = !!(ae && ae.closest && ae.closest('.row, .line'));
  const ta = textarea();
  const sel = ta && ta.isConnected && document.activeElement === ta ? [ta.selectionStart, ta.selectionEnd] : null;
  render(app, page, ui, memo, env);
  const un = fit(app, page, ui);
  if (un) {
    ui = { ...ui, unpinned: un };
    render(app, page, ui, memo, env);
    fit(app, page, ui);
  }
  syncPadding();
  const nowEl = memo.rows.get(ui.cur) || $('.editor');
  if (nowEl && before != null) scroller.scrollBy(0, nowEl.getBoundingClientRect().top - before);
  const t2 = textarea();
  if (sel && t2) {
    if (document.activeElement !== t2) t2.focus({ preventScroll: true });
    t2.setSelectionRange(sel[0], sel[1]);
  } else if (onRow) {
    focusCur();
  }
  noteSeen();
}

// set changes the state and draws it.
function set(next, only) {
  ui = next;
  draw(only);
}

// say puts msg on the bottom line (read out again even when it repeats).
function say(msg, tone) {
  const s = $('.status');
  ui = S.say(ui, msg, tone);
  s.textContent = '';
  requestAnimationFrame(() => { draw('cursor'); syncPadding(); });
}

// clear takes the message off when the rule (page.MsgClears) says ev does.
function clear(ev) {
  const was = ui.status;
  ui = S.clear(ui, page, ev);
  if (was !== ui.status) draw('cursor');
}

// navOf is what takes the focus for line key: a row's button, or a line of
// text itself.
const navOf = (key) => { const r = memo.rows.get(key); return r && (r.dataset.nav ? r : r.querySelector(':scope > .rowbtn')); };

// focusCur puts the focus on the cursor's row: the focus is the cursor.
function focusCur() {
  if (ui.mode === 'editor' || ui.mode === 'help' || ui.mode === 'image') return;
  if (ui.panel && !ui.cur.startsWith('#')) { $('.cpage').focus({ preventScroll: true }); return; }
  const b = navOf(ui.cur);
  if (b && document.activeElement !== b) b.focus({ preventScroll: true });
}

// ---- the server ----

function setConn(conn, msg) {
  if (ui.conn === conn && (!msg || ui.connMsg === msg)) return;
  ui = S.setConn(ui, conn, msg);
  clearInterval(retryTimer);
  // Keep trying quietly while offline: the first page that comes back
  // clears it. A board that is gone stays gone.
  if (conn === 'offline') retryTimer = setInterval(() => { etag = ''; refresh(); }, 2000);
  // A board that is gone comes back when it is registered again under the
  // same id (pitboard serve in its directory): ask now and then.
  if (conn === 'gone') retryTimer = setInterval(() => { etag = ''; refresh(true); }, 4000);
  draw();
}

function failed(e) {
  if (e instanceof Gone) { setConn('gone', e.message); return true; }
  if (e instanceof Offline) { setConn('offline'); return true; }
  return false;
}

// pageSeq counts the pages asked for: only the newest one asked is drawn
// (the words of the search change with each letter typed).
let pageSeq = 0;

// pageQuery is what the page is asked for with: hidden lines (H), and the
// words the comments are narrowed to (/: the server says what it finds).
function pageQuery() {
  const q = new URLSearchParams();
  if (ui.showHidden) q.set('hidden', '1');
  if (S.searching(ui)) q.set('q', ui.find);
  const s = q.toString();
  return s ? '?' + s : '';
}

async function refresh(retry) {
  if (composing) { pending = true; return; }
  if (ui.conn === 'gone' && !retry) return;
  const wasGone = ui.conn === 'gone';
  const seq = ++pageSeq;
  let d;
  try {
    const r = await net.request('/api/page' + pageQuery(), undefined, etag ? { 'If-None-Match': etag } : {});
    if (seq !== pageSeq) return; // a newer page was asked for
    if (r.status === 304) {
      setConn('live');
      requestHint(); // the same page as drawn
      return;
    }
    d = await r.json();
    etag = r.headers.get('ETag') || '';
  } catch (e) {
    if (!failed(e)) console.warn('pitboard: page', e);
    return;
  }
  const first = !page;
  if (wasGone) stream.reopen();
  else if (stream) stream.revive();
  const re = S.rewritten(ui, page, d);
  ui = re.ui;
  page = d;
  const title = plain((page.Things || []).find((t) => t.Kind === 'title')?.Title).trim();
  document.title = title ? title + ' — pitboard' : 'pitboard';
  if (first) fromURL();
  else if (urlCur && S.index(page).things.has(urlCur)) { ui = { ...ui, cur: urlCur, sel: S.index(page).things.get(urlCur).Token }; urlCur = ''; }
  ui = S.placed(ui, page, now());
  ui = S.setConn(ui, 'live');
  clearInterval(retryTimer);
  draw();
  if (first) focusCur();
  requestHint();
  if (re.moved) say(S.words(page, 'moved'), 'need');
  else if (d.Say) say(d.Say);
}

async function act(action, extra = {}) {
  if (ui.busy) return null;
  try {
    const r = await net.api('/api/act', { Action: action, ShowHidden: ui.showHidden, ...extra });
    // A key that did nothing says why: that needs the person.
    if (r.Message) say(r.Message, r.OK || r.Changed || action === 'readall' ? '' : 'need');
    return r;
  } catch (e) {
    if (!failed(e)) say('できませんでした: ' + e.message);
    return null;
  }
}

// requestHint asks the server what works on the cursor's line now.
async function requestHint() {
  clearTimeout(hintTimer);
  // The move this hint follows, if j / k (or opening) just made one: only
  // its own hint may run its look-ahead again, once.
  const mv = moved;
  moved = null;
  const t = S.index(page).things.get(ui.cur);
  if (!t || ui.panel) return;
  const seq = ++hintSeq;
  const key = ui.cur;
  const sel = ui.sel;
  let r;
  try {
    r = await net.api('/api/act', { Action: 'hint', Target: t.Key, Seen: t.Token, Cur: S.facts(ui, t, now()) });
  } catch { return; }
  if (seq !== hintSeq || !r || !r.Offer) return;
  ui = { ...ui, offer: { key, sel, offer: r.Offer } };
  draw('cursor');
  // The bar may have grown a line over what j / k just showed: show it
  // again, unless the page was scrolled since (the page never grabs).
  if (mv && mv.key === ui.cur && mv.y === scroller.scrollTop) { const l = lineEl(ui.cur); if (l) reveal(l, mv.d); }
  if (r.Offer.Recheck > 0) hintTimer = setTimeout(requestHint, r.Offer.Recheck + 20);
}

// fromURL puts the page in the state ?ui= says (JSON over S.initial()),
// only when the server serves the gallery's check (page.Gallery: pitboard
// serve --foreground --gallery): scripts/web-gallery.sh compares this live
// page with the gallery's drawing of the same state.
function fromURL() {
  if (!page.Gallery) return;
  const q = new URLSearchParams(location.search).get('ui');
  if (!q) return;
  let v;
  try { v = JSON.parse(q); } catch { return; }
  ui = { ...ui, ...v, conn: 'live' };
  document.body.dataset.ui = 'set';
  // A hidden line is the cursor's only once the page with them comes.
  if (ui.showHidden) { urlCur = ui.cur; etag = ''; setTimeout(refresh, 0); }
  // Narrowed: what the server finds comes with the page asked with them.
  else if (S.searching(ui)) setTimeout(refresh, 0);
}
let urlCur = '';

// ---- the cursor ----

// setCursor puts the cursor on line key and (focus) brings it into view:
// moved by j / k (d 1 / -1), with the look-ahead past it on that side
// (reveal). It says whether the page scrolled.
function setCursor(key, how, focus = true, d = 0) {
  // While y waits, its letters belong to the line it was pressed on.
  if (ui.mode === 'copy') ui = S.endCopy(ui);
  ui = S.setCursor(ui, page, key, how, now());
  draw('cursor');
  const mv = d && focus ? { key, d, y: NaN } : null;
  moved = mv;
  requestHint();
  if (!focus) return false;
  const b = navOf(key);
  if (b && document.activeElement !== b) b.focus({ preventScroll: true });
  const r = lineEl(key);
  if (!r) return false;
  if (mv) {
    const scrolled = reveal(r, d);
    mv.y = scroller.scrollTop;
    return scrolled;
  }
  const y = scroller.scrollTop;
  r.scrollIntoView({ block: 'nearest' });
  return scroller.scrollTop !== y;
}

// moved is the move j / k (or opening a line) just made ({key, d, y: the
// scroll it left}), handed to the hint that follows it (requestHint): when
// the bar's keys for the line come and take another line, the look-ahead
// is shown again, once, if nothing scrolled the page in between.
let moved = null;

// inBand says whether el is in the pinned band (a pinned notice): always
// on the screen, never scrolled to.
const inBand = (el) => !!(el && el.closest('.top'));

// lineEl is what of line key comes into view: a comment whole (its line
// and the AI's reply too); a line of the report, its title.
function lineEl(key) {
  const b = navOf(key);
  return key.startsWith('#') ? memo.rows.get(key) || b : b;
}

// view is what of the page shows between the pinned band and what covers
// it at the bottom (the keys, the floating m editor), in the window's px.
function view() {
  let top = scroller.getBoundingClientRect().top;
  for (const b of [$('.banner'), $('.top')]) if (b && !b.hidden) top = Math.max(top, b.getBoundingClientRect().bottom);
  let bottom = $('.foot').getBoundingClientRect().top;
  for (const f of app.querySelectorAll('.editor.loose')) bottom = Math.min(bottom, f.getBoundingClientRect().top);
  return { top, bottom, h: Math.max(bottom - top, 0) };
}

// reveal scrolls r (the cursor's line) into view after j / k (d 1 / -1),
// as the terminal's lookAhead: a quarter of the view stays in view past
// it on the side it moved to; on the other, the line itself (d 0: a
// little room both sides). The quarter gives way to a line too tall to
// leave it: its head stays in view (its end too, moving up). The page's
// own ends stop it. It says whether the page scrolled.
function reveal(r, d) {
  const dy = revealBy(r, d);
  const y = scroller.scrollTop;
  if (dy) scroller.scrollTop = y + dy;
  return scroller.scrollTop !== y;
}

// revealBy is how far reveal would scroll the page (px, within its ends).
function revealBy(r, d) {
  if (inBand(r)) return 0;
  const v = view();
  const b = r.getBoundingClientRect();
  const gap = 8;
  const m = Math.max(Math.min(v.h / 4, v.h - (b.bottom - b.top) - gap), gap);
  // Behind the move, only the line itself is kept in view (a gap there
  // would pull the page back against the move at its end).
  const above = d < 0 ? m : d > 0 ? 0 : gap, below = d > 0 ? m : d < 0 ? 0 : gap;
  let dy = 0;
  if (b.bottom + below > v.bottom) dy = b.bottom + below - v.bottom;
  if (b.top - dy - above < v.top) dy = b.top - above - v.top;
  const y = scroller.scrollTop, end = scroller.scrollHeight - scroller.clientHeight;
  return Math.round(Math.max(-y, Math.min(end - y, dy)));
}

// moveBy is j / k: the cursor to the next / previous line, the view after
// it. With no line further that way, the page goes half a view on (to
// its end, or its start).
//
// What lies between the cursor's line and the next one is read first, as
// on the terminal: when going there would scroll the page more than half
// a view that way (a line taller than the screen, a long code block), the
// page goes half a view toward it and the cursor stays; the next j / k
// reads on, and moves once the rest is within half a view.
//
// The cursor's line off the screen that way: j / k first bring it back
// (the cursor stays), as on the terminal.
function moveBy(d) {
  const was = ui.cur;
  const v = view();
  const own = was && lineEl(was);
  if (own && !inBand(own)) {
    const b = own.getBoundingClientRect();
    const off = b.bottom <= v.top ? -1 : b.top >= v.bottom ? 1 : 0;
    if (off === d) { reveal(own, d); return; }
  }
  const key = S.move(ui, page, d, now()).cur;
  if (!key) return;
  const half = Math.max(Math.round(v.h / 2), 1);
  const r = key !== was && lineEl(key);
  // A line whose head is on the screen is gone to at once.
  const head = r && r.getBoundingClientRect().top;
  if (r && !inBand(r) && !(head >= v.top && head < v.bottom) && revealBy(r, d) * d > half) {
    // Reading on is the person's own move: the cursor is no longer only
    // placed.
    if (ui.cur && ui.how !== 'person') setCursor(ui.cur, 'person', false);
    scroller.scrollTop += d * half;
    return;
  }
  const scrolled = setCursor(key, 'person', true, d);
  if (key === was && !scrolled) scroller.scrollTop += d * half;
}

// goUp is [: the cursor to the line its line is one level inside
// (S.upKey), as the person's own move (as k: not remembered for g -),
// brought into view. From a line in none, it stays and says so.
function goUp() {
  const key = S.upKey(page, ui);
  if (!key) { say(S.words(page, 'noUp'), 'need'); return; }
  setCursor(key, 'person', true, -1);
}

function toggle(key) {
  if (key.startsWith('#')) { goToComment(Number(key.slice(3))); return; }
  // Opening or closing changes what y's letters are on: it leaves y.
  set(S.toggle(S.endCopy(ui), page, key));
  const b = navOf(key);
  if (b) b.focus({ preventScroll: true });
  // Opened, what it holds comes into view below it as j's look-ahead
  // would show it.
  const t = S.index(page).things.get(key);
  const open = b && t && S.isOpen(ui, t);
  if (open) reveal(b, 1);
  moved = open ? { key, d: 1, y: scroller.scrollTop } : null;
  requestHint();
}

function jumpNext() {
  const target = S.next(ui, page);
  if (!target) { say(S.words(page, 'noMarked')); return; }
  const fs = (target.Folds || []).filter((f) => !ui.open[f]);
  if (fs.length) set(S.setOpen(ui, fs));
  setCursor(target.Key, 'app');
}

// goTo goes to place p (page.Place): a notice, a Section or a Fold, the
// cursor on its first line and its heading at the top; a marked line as
// space goes there (what is around it opened, the line brought into
// view). Where it was is remembered for g -.
function goTo(p) {
  if (p.Line && !S.index(page).things.has(p.To)) { say(S.words(page, 'moved'), 'need'); return; }
  ui = S.remember(ui, scroller.scrollTop);
  if (p.Line) {
    const fs = (p.Open || []).filter((f) => !ui.open[f]);
    if (fs.length) set(S.setOpen(ui, fs));
    setCursor(p.To, 'app');
    return;
  }
  if (p.To) setCursor(p.To, 'app');
  const h = memo.rows.get(p.Key);
  if (h) h.scrollIntoView({ block: 'start' });
}

// followLink goes to the row a link points at: the Folds around it open,
// the cursor on it (the page moved it: it settles), in view. Where it was
// is remembered for g -.
function followLink(target) {
  const f = S.follow(page, target);
  if (!f) { say(S.words(page, 'linkHidden'), 'need'); return; }
  ui = S.remember(ui, scroller.scrollTop);
  const up = f.up.filter((k) => !S.isOpen(ui, S.index(page).things.get(k)));
  if (up.length) set(S.setOpen(ui, up));
  setCursor(f.key, 'app');
  const r = memo.rows.get(f.key);
  if (r) r.scrollIntoView({ block: 'center' });
}

// goLink follows a link of the cursor's line: a jump to its row, an
// outside one (a Door's URL) opened, nothing moving (not remembered for
// g -: it leaves the page).
function goLink(l) {
  if (l.URL) openOut(l.URL, l.Opens);
  else followLink(l.Target);
}

// toEdge is g g (d -1) and G (d 1): the cursor on the report's first
// line or its last (the page moved it: it settles), the page scrolled to
// that end; a last line taller than the view shows its head. Where it was
// is remembered for g -. Already there, at that end, nothing happens.
function toEdge(d) {
  const key = S.edgeKey(page, ui, d);
  if (!key) return;
  const y = () => {
    const end = Math.max(scroller.scrollHeight - scroller.clientHeight, 0);
    const r = d > 0 && lineEl(key);
    if (!r) return d < 0 ? 0 : end;
    const rect = r.getBoundingClientRect();
    const visible = view();
    const offset = ui.panel && rect.height <= visible.h ? rect.bottom - visible.bottom : rect.top - visible.top;
    return Math.max(Math.min(end, Math.round(scroller.scrollTop + offset)), 0);
  };
  if (ui.cur === key && Math.abs(scroller.scrollTop - y()) <= 1) return;
  if (!ui.panel) ui = S.remember(ui, scroller.scrollTop);
  setCursor(key, 'app', true);
  scroller.scrollTop = y();
}

// startCopy is y: the code of the cursor's line goes to the clipboard;
// with more than one piece, the page waits for the letter of one
// (S.codesOf). With none, it says so.
function startCopy() {
  // On a line rewritten under the cursor: not until j / k (the terminal's).
  const o = S.offerOf(ui);
  if (o && o.Locked) { say(o.Message, 'need'); return; }
  const cs = S.codesOf(ui, page);
  if (!cs.length) { say(S.words(page, 'noCode'), 'need'); return; }
  if (cs.length === 1) { copyText(cs[0].Text); return; }
  set(S.startCopy(ui));
}

// pickCopy is the key after y: its letter copies that piece; any other
// key leaves.
function pickCopy(k) {
  const c = S.codesOf(ui, page).find((x) => x.Letter && x.Letter === k);
  set(S.endCopy(ui));
  if (c) copyText(c.Text);
  focusCur();
}

// copyText puts text on the clipboard and says how many lines went (the
// terminal's words: page.MsgCopied), or why it could not.
function copyText(text) {
  const failed = (e) => say(S.words(page, 'copyFailed') + ((e && e.message) || String(e)), 'need');
  if (!navigator.clipboard || !navigator.clipboard.writeText) { failed(new Error('navigator.clipboard')); return; }
  navigator.clipboard.writeText(text).then(
    () => say(S.words(page, 'copied').replace('%d', String(text.split('\n').length))),
    failed);
}

// startGoto is g: the page waits for a letter. When the time for g g runs
// out (page.TopWithin), the bar is drawn again without g 先頭.
let topTimer = 0;
function startGoto() {
  set(S.startGoto(ui, page, now()));
  clearTimeout(topTimer);
  const at = ui.gotoAt;
  const check = () => {
    if (ui.mode !== 'goto' || ui.gotoAt !== at) return;
    const left = S.topLeft(ui, page, now());
    if (left) { topTimer = setTimeout(check, left); return; }
    set(S.topRunOut(ui));
  };
  if (ui.mode === 'goto') topTimer = setTimeout(check, S.topLeft(ui, page, now()));
}

// goBack returns to where the last jump came from: the cursor and the
// scroll only (nothing opens or closes).
function goBack() {
  const back = ui.back || [];
  if (!back.length) return;
  const p = back[back.length - 1];
  ui = { ...ui, back: back.slice(0, -1) };
  if (!S.index(page).things.has(p.cur)) { draw('cursor'); return; }
  setCursor(p.cur, 'app', true);
  scroller.scrollTop = p.y;
}

// ---- the two pages: the report and the comments ----

// ys is where each page was scrolled to when the other took its place:
// each keeps its own (the comments page opens at its top the first time:
// its heading in view, the first comment under it).
const ys = { report: 0, comments: 0 };

function openPanel() {
  if (ui.panel || !page) return;
  ys.report = scroller.scrollTop;
  clear('panel');
  set(S.openPanel(ui, page));
  if (ui.cur) setCursor(ui.cur, 'person', false);
  scroller.scrollTop = ys.comments;
  focusCur();
}

// closePanel shows the report again, as it was (its scroll, its cursor);
// back: the focus goes to its cursor's line (not when the caller moves it).
function closePanel(back = true) {
  if (!ui.panel) return;
  ys.comments = scroller.scrollTop;
  clear('panel');
  set(S.closePanel(ui));
  scroller.scrollTop = ys.report;
  requestHint();
  if (back) focusCur();
}

// ---- the comments' search (/) ----

const findInput = () => $('.cfind input');

// openFind gives the search field the focus (it shows under the heading),
// with the words it holds.
function openFind() {
  if (!ui.panel || !page || ui.mode !== 'comments') return;
  set(S.openFind(ui));
  const fi = findInput();
  fi.focus({ preventScroll: true });
  fi.setSelectionRange(fi.value.length, fi.value.length);
  fi.scrollIntoView({ block: 'nearest' });
}

// typedFind is a change of the words: the list narrows to what the server
// finds for them (the page asked again with them).
function typedFind() {
  set(S.typed(ui, findInput().value));
  refresh();
}

// unfind shows every comment again (esc outside the field), the cursor
// staying on its comment.
function unfind() {
  set(S.unfind(ui));
  focusCur();
}

// findKey is a key in the field: enter keeps the list narrowed and leaves
// the field, esc gives the search up (every comment, the cursor back where
// it was before /), ctrl+n ctrl+p move the cursor among those found (the
// focus staying in the field). An input method's own enter and esc are
// its own.
function findKey(e) {
  if (e.isComposing || e.keyCode === 229) return;
  const mods = e.ctrlKey || e.metaKey || e.altKey || e.shiftKey;
  if (e.key === 'Enter' && !mods) {
    e.preventDefault();
    set(S.keepFind(ui));
    focusCur();
    return;
  }
  if (e.key === 'Escape') {
    e.preventDefault();
    const from = ui.findFrom;
    set(S.dropFind(ui));
    if (from && S.navKeys(page, ui).includes(from)) setCursor(from, 'person');
    else focusCur();
    return;
  }
  if (e.ctrlKey && !e.metaKey && !e.altKey && (e.key === 'n' || e.key === 'p')) {
    e.preventDefault();
    const d = e.key === 'n' ? 1 : -1;
    const key = S.move(ui, page, d, now()).cur;
    if (!key) return;
    setCursor(key, 'person', false);
    const l = lineEl(key);
    if (l) reveal(l, d);
  }
}

function goToComment(n) {
  const c = S.commentOf(page, n);
  if (!c) return;
  if (c.GoRefusal) { say(c.GoRefusal, 'need'); return; }
  closePanel(false);
  followLink(c.Target);
}

// ---- actions ----

// press sends a key for the cursor's line. Presses go one after another:
// x pressed again before the page came back from the last one acts on the
// line the cursor moved to, not on the line just hidden.
let pressing = Promise.resolve();
function press(k) {
  pressing = pressing.then(() => pressOnce(k)).catch(() => {});
  return pressing;
}

async function pressOnce(k) {
  const t = S.index(page).things.get(ui.cur);
  if (!t) return;
  const r = await act('key', { Key: k, Target: t.Key, Seen: t.Token, Cur: S.facts(ui, t, now()) });
  if (!r) return;
  switch (r.Do) {
    case 'open': set(S.setOpen(ui, [t.Key])); requestHint(); return;
    case 'comment': openEditor({ kind: 'comment', key: t.Key, token: t.Token, at: t.Key, label: '「' + (plain(t.Title) || ((t.Code || []).find((l) => l.trim()) || '').trim()) + '」にコメント' }); return;
    case 'hide': if (r.OK) ui = { ...ui, going: t.Key }; break;
  }
  if (r.OK || r.Changed) await refresh();
  else requestHint();
  focusCur();
}

async function retract(n) {
  const r = await act('retract', { N: n, Cur: { How: ui.how, At: ui.at, Ago: Math.round(now() - ui.at) } });
  if (r && r.OK) { ui = { ...ui, going: ui.cur }; await refresh(); }
  focusCur();
}

async function undo() {
  ui = { ...ui, going: ui.cur };
  const r = await act('undo');
  if (r && r.OK) await refresh();
  ui = { ...ui, going: '' };
  focusCur();
}

async function readAll() {
  if (!page.CanWrite) return;
  const r = await act('readall');
  if (r && r.OK) await refresh();
}

async function send() {
  if (ui.busy || !page.CanWrite || ui.conn !== 'live') return;
  ui = { ...ui, busy: true };
  document.body.setAttribute('aria-busy', 'true');
  say('送っています…');
  try {
    const r = await net.api('/api/send', {});
    say(r.Message);
  } catch (e) {
    if (!failed(e)) say('送れませんでした: ' + e.message);
  } finally {
    ui = { ...ui, busy: false };
    document.body.removeAttribute('aria-busy');
    await refresh();
    draw('cursor');
  }
}

function toggleHidden() {
  ui = { ...ui, showHidden: !ui.showHidden, going: ui.cur };
  etag = '';
  refresh();
}

// ---- the editor ----

function openEditor(ed) {
  if (!page.CanWrite || ui.conn !== 'live') return;
  if (ui.mode !== 'editor') returnTo = document.activeElement;
  clear('editor');
  const draft = store.get(draftKey(ed));
  set(S.openEditor(ui, { ...ed, text: draft ?? (ed.text || '') }));
  const ta = textarea();
  if (!ta) return;
  ta.focus();
  ta.setSelectionRange(ta.value.length, ta.value.length);
  if (!$('.editor').classList.contains('loose')) $('.editor').scrollIntoView({ block: 'nearest' });
}

function writeLoose() {
  openEditor({ kind: 'comment', key: '', at: ui.cur, label: '宛先なしのコメント' });
}

function editComment(n) {
  const c = S.commentOf(page, n);
  if (c) openEditor({ kind: 'edit', n: c.N, at: ui.cur, text: c.Text, label: `コメント ${c.N} を直す` });
}

function closeEditor() {
  const at = ui.editor && ui.editor.at;
  set(S.closeEditor(ui));
  const b = (at && navOf(at)) || navOf(ui.cur);
  if (b) b.focus({ preventScroll: true });
  else (ui.panel ? $('.cpage') : $('.board')).focus({ preventScroll: true });
}

async function place() {
  const ed = ui.editor;
  const text = textarea().value;
  let r;
  try {
    if (ed.kind === 'edit') r = await net.api('/api/act', { Action: 'edit', N: ed.n, Text: text });
    else r = await net.api('/api/act', { Action: 'comment', Target: ed.key || '', Seen: ed.token || '', Text: text });
  } catch (e) {
    if (!failed(e)) say('置けませんでした: ' + e.message);
    return;
  }
  say(r.Message);
  if (!r.OK) return;
  store.del(draftKey(ed));
  closeEditor();
  await refresh();
}

function edited() {
  const ta = textarea();
  if (!ta || !ui.editor) return;
  ui = S.editText(ui, ta.value);
  store.set(draftKey(ui.editor), ta.value);
  editorLayer.box({ page, ui, memo, env, words: (k) => S.words(page, k) });
}

// unimage takes image n out of the text being written (each
// [Image #n], with the space before it), and goes back to the text.
function unimage(n) {
  const ta = textarea();
  if (!ta) return;
  ta.value = ta.value.replace(new RegExp(` ?\\[Image #${n}\\]`, 'g'), '');
  edited();
  ta.focus({ preventScroll: true });
  ta.setSelectionRange(ta.value.length, ta.value.length);
}

function upload(file) {
  if (file.size > page.ImageMax) { say(S.words(page, 'imageTooLarge')); return; }
  const rd = new FileReader();
  rd.onload = async () => {
    const data = String(rd.result).replace(/^data:[^,]*,/, '');
    let r;
    try {
      r = await net.api('/api/image', { Data: data });
    } catch (e) {
      if (!failed(e)) say('貼れませんでした: ' + e.message);
      return;
    }
    say(r.Message);
    if (!r.OK) return;
    const ta = textarea();
    ta.setRangeText(`[Image #${r.Image}]`, ta.selectionStart, ta.selectionEnd, 'end');
    edited();
    ta.focus();
  };
  rd.readAsDataURL(file);
}

// ---- dialogs ----

// trap keeps the focus inside dialog while it is open.
function trap(e, dialog) {
  const fs = [...dialog.querySelectorAll('button, a[href], textarea, [tabindex]:not([tabindex="-1"])')]
    .filter((x) => !x.disabled && x.getClientRects().length);
  e.preventDefault();
  if (!fs.length) return;
  const i = fs.indexOf(document.activeElement);
  fs[(i + (e.shiftKey ? -1 : 1) + fs.length) % fs.length].focus();
}

function openHelp() {
  returnTo = document.activeElement;
  clear('panel');
  set(S.openHelp(ui));
  const sheet = $('.help .sheet');
  sheet.scrollTop = 0;
  sheet.querySelector('h2').focus({ preventScroll: true });
}
function closeHelp() {
  set(S.closeHelp(ui));
  if (returnTo && returnTo.isConnected) returnTo.focus({ preventScroll: true });
}
function openImage(n, from) {
  returnTo = from || document.activeElement;
  clear('panel');
  set(S.openImage(ui, n));
  $('.viewer-close').focus();
}
function closeImage() {
  set(S.closeImage(ui));
  if (returnTo && returnTo.isConnected) returnTo.focus({ preventScroll: true });
}

// ---- keys and clicks ----

// doAct is what a button of the bar (data-act) does.
function doAct(what, key) {
  switch (what) {
    case 'open': case 'close': toggle(ui.cur); break;
    case 'undo': undo(); break;
    case 'next': jumpNext(); break;
    case 'jump': startGoto(); break;
    case 'up': goUp(); break;
    case 'send': send(); break;
    case 'write': writeLoose(); break;
    case 'keys': openHelp(); break;
    case 'edit': { const c = S.cursorComment(page, ui); if (c) editComment(c.N); break; }
    case 'retract': { const c = S.cursorComment(page, ui); if (c) retract(c.N); break; }
    case 'go': { if (ui.mode === 'goto') set(S.endGoto(ui)); const c = S.cursorComment(page, ui); if (c) goToComment(c.N); break; }
    case 'comments': openPanel(); break;
    case 'report': if (ui.mode !== 'editor') closePanel(); break;
    case 'find': case 'found': openFind(); break;
    case 'unfind': unfind(); break;
    case 'place': place(); break;
    case 'stop': closeEditor(); break;
    case 'endGoto': set(S.endGoto(ui)); focusCur(); break;
    case 'copy': startCopy(); break;
    case 'endCopy': set(S.endCopy(ui)); focusCur(); break;
    case 'copyTo': pickCopy(key); break;
    case 'jumpTo': { const t = S.jumpOf(ui, page, key); set(S.endGoto(ui)); if (t) goTo(t); break; }
    case 'follow': { const l = S.linkOf(page, ui, key); set(S.endGoto(ui)); if (l) goLink(l); break; }
    case 'link': { const l = S.linkOf(page, ui, String(key).replace(/^g /, '')); if (l) goLink(l); break; }
    case 'back': set(S.endGoto(ui)); goBack(); break;
    case 'top': { const late = !S.topLeft(ui, page, now()); set(S.endGoto(ui)); if (late) focusCur(); else toEdge(-1); break; }
    case 'closeHelp': closeHelp(); break;
    case 'closeImage': closeImage(); break;
    default: press(key); // r c x and an option's key
  }
}

function run(it, e) {
  switch (it.do) {
    case 'none': e.preventDefault(); return;
    case 'trap': trap(e, $(it.in)); return;
    case 'closeImage': e.preventDefault(); closeImage(); return;
    case 'closeHelp': e.preventDefault(); closeHelp(); return;
    case 'closePanel': e.preventDefault(); closePanel(); return;
    case 'closeEditor': e.preventDefault(); closeEditor(); return;
  }
  e.preventDefault();
  clear('key');
  switch (it.do) {
    case 'commentGoto':
      // The keyboard intent already checked the deadline at keydown.
      set(S.endGoto(ui));
      if (it.act === 'top') toEdge(-1);
      else if (it.act === 'go') toggle(ui.cur);
      else focusCur();
      return;
    case 'goto': {
      const l = S.linkOf(page, ui, it.key);
      const t = S.jumpOf(ui, page, it.key);
      set(S.endGoto(ui));
      if (it.late) focusCur(); // g after the time for g g: it only leaves
      else if (it.key === 'g') toEdge(-1);
      else if (it.key === '-') goBack();
      else if (l) goLink(l);
      else if (t) goTo(t);
      else focusCur();
      return;
    }
    case 'move': moveBy(it.d); return;
    case 'edge': toEdge(it.d); return;
    case 'up': goUp(); return;
    case 'toggle': toggle(ui.cur); return;
    case 'next': jumpNext(); return;
    case 'help': openHelp(); return;
    case 'undo': undo(); return;
    case 'send': send(); return;
    case 'write': writeLoose(); return;
    case 'showHidden': toggleHidden(); return;
    case 'readAll': readAll(); return;
    case 'startGoto': startGoto(); return;
    case 'copy': startCopy(); return;
    case 'copyPick': pickCopy(it.key); return;
    case 'openPanel': openPanel(); return;
    case 'find': openFind(); return;
    case 'unfind': unfind(); return;
    case 'editComment': editComment(it.n); return;
    case 'retract': retract(it.n); return;
    case 'press': press(it.key); return;
  }
}

function onKey(e) {
  // Every key the person presses is the next key: the message goes
  // (page.MsgClears), enter on a row and esc too. Not a lone modifier, not
  // what is typed into the editor.
  if (page && !/^(Shift|Control|Alt|Meta|CapsLock)$/.test(e.key) && !(e.target && e.target.tagName === 'TEXTAREA') && !e.isComposing) clear('key');
  // The search field's keys are its own (what is typed, enter, esc).
  if (e.target && e.target.closest && e.target.closest('.cfind')) { findKey(e); return; }
  if (e.target && e.target.tagName === 'TEXTAREA') { editorKey(e); if (e.defaultPrevented) return; }
  // On an image's buttons in the editor: esc stops writing; enter, space
  // and Tab are the buttons'; letters do nothing.
  else if (e.target && e.target.closest && e.target.closest('.editor')) {
    if (e.key === 'Escape') { e.preventDefault(); closeEditor(); return; }
    if (e.key !== 'Tab') return;
  }
  const it = intentOf(e, ui, page, now());
  if (!it) {
    // Any other key the person presses on the page is still the next key.
    if (page && !e.ctrlKey && !e.metaKey && !e.altKey && e.key.length === 1 && !(e.target && e.target.tagName === 'TEXTAREA')) clear('key');
    return;
  }
  run(it, e);
}

function editorKey(e) {
  if (e.isComposing || e.keyCode === 229) return; // the input method's enter
  if (e.key === 'Escape') { e.preventDefault(); closeEditor(); return; }
  if (e.key === 'Enter' && !e.shiftKey && !e.altKey && !e.ctrlKey && !e.metaKey) { e.preventDefault(); place(); }
  // alt+↑ ↓ (as the terminal's): the page half a screen up / down, the
  // focus staying in the text (what is under a floating editor can be
  // read without leaving it).
  if (e.altKey && !e.ctrlKey && !e.metaKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown')) {
    e.preventDefault();
    scroller.scrollBy(0, (e.key === 'ArrowUp' ? -1 : 1) * Math.round(scroller.clientHeight / 2));
  }
}

// syncPadding keeps the end of the page above the bottom, however tall
// the message above the keys is, and above the floating m editor while
// it is open, however tall it grows: the page
// gets that much more room at its end (--float-h), so every line can be
// scrolled to above it. Each layer is watched as it grows.
const floatWatch = window.ResizeObserver ? new ResizeObserver(() => syncPadding()) : null;
const watched = new WeakSet();
//
// The page's end clears the tallest the bar has been at this window size
// (--foot-pad), so a shorter status message does not pull a reader at
// the bottom back up the page.
let footPad = 0;
function syncPadding() {
  for (const f of pad(app)) {
    if (floatWatch && !watched.has(f)) { floatWatch.observe(f); watched.add(f); }
  }
  footPad = Math.max(footPad, $('.foot').offsetHeight);
  app.style.setProperty('--foot-pad', footPad + 'px');
}
window.addEventListener('resize', () => { keepCur = keepCur || curSeen; setTimeout(keepAfterResize, 100); });

// curSeen says whether the cursor's line was on the screen (what was
// shown last, the size before a resize); keepCur, that a resize came while
// it was: the resized page brings it back into view, as a reload does.
let curSeen = false;
let keepCur = false;
function noteSeen() {
  const l = page && ui.cur && lineEl(ui.cur);
  if (!l) { curSeen = false; return; }
  if (inBand(l)) { curSeen = true; return; }
  const v = view(), b = l.getBoundingClientRect();
  curSeen = b.bottom > v.top && b.top < v.bottom;
}
function keepAfterResize() {
  if (!keepCur) return;
  keepCur = false;
  const l = page && ui.cur && lineEl(ui.cur);
  if (l) reveal(l, 0);
  noteSeen();
}
scroller.addEventListener('scroll', () => { if (!keepCur) noteSeen(); }, { passive: true });

function start() {
  document.addEventListener('keydown', onKey);
  // Focus is the cursor: a row reached by Tab or a click is the cursor's.
  app.addEventListener('focusin', (e) => {
    const b = e.target;
    if (!b || !b.dataset || !b.dataset.nav || b.dataset.nav === ui.cur) return;
    clear('pointer');
    setCursor(b.dataset.nav, 'person', false);
  });
  app.addEventListener('click', (e) => {
    const tg = e.target;
    if (!tg.closest) return;
    // A click while y waits leaves it (as any key but a letter does),
    // unless it is on the bar's own buttons for it.
    if (ui.mode === 'copy' && !tg.closest('[data-act="copyTo"], [data-act="endCopy"]')) set(S.endCopy(ui));
    const un = tg.closest('[data-unimage]');
    if (un) { e.stopPropagation(); unimage(Number(un.dataset.unimage)); return; }
    const img = tg.closest('[data-image]');
    if (img) { e.stopPropagation(); openImage(Number(img.dataset.image), img); return; }
    // A Code block's copy button, and an inline code span: copied.
    const cp = tg.closest('[data-copy]');
    if (cp && ui.mode !== 'editor') { e.stopPropagation(); e.preventDefault(); copyText(cp.dataset.copy); return; }
    const ic = tg.closest('code.icode');
    if (ic && ui.mode !== 'editor') { e.stopPropagation(); e.preventDefault(); copyText(ic.textContent); return; }
    const go = tg.closest('[data-go]');
    if (go) { e.stopPropagation(); goToComment(Number(go.dataset.go)); return; }
    const ans = tg.closest('[data-answer]');
    if (ans) {
      e.stopPropagation();
      // A row hidden stays refused, the comments page open.
      if (!S.follow(page, ans.dataset.answer)) { say(S.words(page, 'linkHidden'), 'need'); return; }
      closePanel(false);
      followLink(ans.dataset.answer);
      return;
    }
    const link = tg.closest('[data-link]');
    if (link && ui.mode !== 'editor') { e.stopPropagation(); e.preventDefault(); followLink(link.dataset.link); return; }
    const out = tg.closest('[data-href]');
    if (out && ui.mode !== 'editor') { e.stopPropagation(); e.preventDefault(); openOut(out.dataset.href, out.dataset.opens); return; }
    const a = tg.closest('[data-act]');
    if (a && a.tagName === 'BUTTON') { e.stopPropagation(); doAct(a.dataset.act, a.dataset.key); return; }
    if (tg === $('.help')) { closeHelp(); return; }
    if (tg === $('.viewer')) { closeImage(); return; }
    const b = tg.closest('.rowbtn, .line[data-nav]');
    if (!b || tg.closest('a')) return;
    const key = b.dataset.nav;
    clear(e.detail === 0 ? 'key' : 'pointer');
    if (key !== ui.cur) setCursor(key, 'person', false);
    const t = S.index(page).things.get(key);
    // A comment goes to its line by enter (a click from the keyboard has
    // no detail); clicked, it is only chosen (its line's title goes).
    if (key.startsWith('#') ? e.detail === 0 : t && t.CanOpen) toggle(key);
    else b.focus({ preventScroll: true });
  });
  app.addEventListener('input', (e) => {
    if (e.target.tagName === 'TEXTAREA') edited();
    else if (e.target.closest && e.target.closest('.cfind')) typedFind();
  });
  // The field without the focus: the list stays narrowed (the field with
  // it, while it holds words).
  app.addEventListener('focusout', (e) => {
    if (ui.finding && e.target.closest && e.target.closest('.cfind')) set({ ...ui, finding: false });
  });
  app.addEventListener('compositionstart', () => { composing = true; });
  app.addEventListener('compositionend', () => { composing = false; if (pending) { pending = false; refresh(); } });
  app.addEventListener('paste', (e) => {
    if (e.target.tagName !== 'TEXTAREA') return;
    const files = [...(e.clipboardData ? e.clipboardData.files : [])].filter((f) => f.type.startsWith('image/'));
    if (files.length) { e.preventDefault(); files.forEach(upload); }
  });
  app.addEventListener('dragover', (e) => { if (e.target.tagName === 'TEXTAREA') e.preventDefault(); });
  app.addEventListener('drop', (e) => {
    if (e.target.tagName !== 'TEXTAREA') return;
    const files = [...(e.dataTransfer ? e.dataTransfer.files : [])].filter((f) => f.type.startsWith('image/'));
    if (files.length) { e.preventDefault(); files.forEach(upload); }
  });
  if (window.ResizeObserver) {
    new ResizeObserver(() => {
      // Fit at the new width before recording its tallest footer.
      if (page) {
        const un = fit(app, page, ui);
        if (un) set({ ...ui, unpinned: un });
      }
      footPad = 0;
      syncPadding();
      keepAfterResize();
    }).observe(app);
    new ResizeObserver(syncPadding).observe($('.foot'));
  }
  syncPadding();
  stream = net.events({
    changed: () => refresh(),
    open: () => refresh(),
    lost: () => { if (ui.conn === 'live') { setConn('offline'); refresh(); } },
    gone: (msg) => setConn('gone', msg),
  });
  refresh();
}

start();
