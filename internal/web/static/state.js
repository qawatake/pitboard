// The page's own state (uiState) and how it changes: pure functions of
// (uiState, page, now) that return a new uiState. Nothing here touches the
// DOM, the network or a timer. What a key does on a line, and what to say,
// is the server's (internal/page); this is only what is open, where the
// cursor is and how it came there, which mode the page is in.
//
// uiState:
//   cur        the cursor's line key ("#l:N": comment N on the comments page)
//   start, how, at, sel   how the cursor came there (the server's guard
//              reads them): start (not moved since the page put it there),
//              how (person / app / start), at (ms), sel (the line's token then)
//   lastIndex  where the cursor was among the lines (to stay near it)
//   open       {key: bool}: what the person opened or closed
//   mode       one of MODES (below); panel: the comments page is shown
//              in the report's place (under an editor, the keys or an
//              image opened from it)
//   editor     {kind: comment|edit, key, token, n, at, label, text}
//   image      the image shown large (mode image)
//   status, statusTone, statusSeq   the message on the bottom line (tone:
//              need for a refusal; seq: said again)
//   conn, connMsg   one of CONNS, and what the banner says
//   showHidden H shows hidden lines
//   offer      the server's offer for the cursor's line {key, sel, offer}
//   busy       sending
//   unpinned   {key: true}: notices opened too tall to pin
//   reportCur  the report's cursor while the comments page has it
//   commentsCur  the comments page's cursor while the report has it
//   going      the line the person's own act is taking away
//   find       the words the comments page is narrowed to (/; '' none):
//              kept on either page while the tab lives
//   finding    the search field has the focus (open, words or not)
//   findFrom   the comment the cursor was on when / was pressed (esc in
//              the field goes back to it)

// MODES is web.Modes (a Go test checks): each has a variant in the layer
// that owns it.
export const MODES = ["normal", "goto", "copy", "editor", "help", "comments", "image"];
// CONNS is web.Conns.
export const CONNS = ["live", "offline", "gone"];

export function initial() {
  return {
    cur: '', start: true, how: 'start', at: 0, sel: '', lastIndex: 0, open: {},
    mode: 'normal', panel: false, editor: null, image: 0,
    status: '', statusTone: '', statusSeq: 0, conn: 'live', connMsg: '', showHidden: false,
    offer: null, busy: false, unpinned: {}, reportCur: null, commentsCur: '', going: '',
    back: [], find: '', finding: false, findFrom: '',
  };
}

const own = (o, k) => Object.prototype.hasOwnProperty.call(o, k);
export const isOpen = (ui, t) => (own(ui.open, t.Key) ? ui.open[t.Key] : !!t.Open);
export const words = (page, k) => (page && page.Words && page.Words[k]) || '';
const base = (ui) => (ui.panel ? 'comments' : 'normal');

// stops says whether one can point at line t: a row (Stop) or a line of
// text (Line: the title, a heading, a paragraph, code, a list line, a line
// of an opened body).
export const stops = (t) => !!(t.Stop || t.Line);

// index is the lines of page one can point at (by key), the lines one can
// open that hold each (outermost first), and the line of each Target.
export function index(page) {
  const things = new Map();
  const parents = new Map();
  const byTarget = new Map();
  const walk = (ts, up) => {
    for (const t of ts || []) {
      if (stops(t)) {
        things.set(t.Key, t);
        parents.set(t.Key, up);
        if (t.Target && !byTarget.has(t.Target)) byTarget.set(t.Target, t.Key);
      }
      const inner = t.Stop && t.CanOpen ? [...up, t.Key] : up;
      if (t.Kind !== 'notice') walk(t.Body, inner);
      walk(t.Subs, up);
      walk(t.Kids, inner);
    }
  };
  if (page) { walk(page.Notices, []); walk(page.Things, []); }
  return { things, parents, byTarget };
}

export const comments = (page) => (page && page.Comments) || [];
export const commentOf = (page, n) => comments(page).find((c) => c.N === n);

// The server supplies Board.Pending order, including settlement order.
export const panelOrder = comments;

// searching says whether ui.find has a word to look for (spaces alone do
// not narrow).
export const searching = (ui) => !!(ui.find && ui.find.trim());

// found is what the server found for the words the comments page is
// narrowed to (page.Found: which comments, and where the words are in
// each), null while it is not narrowed, or while the page for the words
// typed now has not come yet (its marks would be the last words'). Whether
// a comment has the words is the server's rule (page.Matches), never the
// page's.
export function found(page, ui) {
  return searching(ui) && page && page.Found && page.Found.Query === ui.find ? page.Found : null;
}

// shownComments is the comments the comments page lists now: panelOrder,
// only those found while it is narrowed (until the page for new words
// comes, those found for the last ones).
export function shownComments(page, ui) {
  const cs = panelOrder(page);
  const f = searching(ui) && page && page.Found ? page.Found : null;
  return f ? cs.filter((c) => f.N.includes(c.N)) : cs;
}

// cursorComment is the comment the cursor is on on the comments page
// (null none).
export function cursorComment(page, ui) {
  return ui.panel && ui.cur.startsWith('#l:') ? commentOf(page, Number(ui.cur.slice(3))) : null;
}

// navKeys is the keys of the lines one can point at, in the order shown:
// every line on screen (the lines of an opened body too, not a notice's),
// but an Ask's options.
export function navKeys(page, ui) {
  if (ui.panel) return shownComments(page, ui).map((c) => '#l:' + c.N);
  const out = [];
  const walk = (ts) => {
    for (const t of ts || []) {
      if (stops(t)) out.push(t.Key);
      if (t.Kind !== 'notice' && t.Stop && t.CanOpen && isOpen(ui, t)) walk(t.Body);
      walk(t.Subs);
      if (t.Kind === 'section' || ((t.Kind === 'fold' || t.Kind === 'ask') && isOpen(ui, t))) walk(t.Kids);
    }
  };
  if (page) { walk(page.Notices); walk(page.Things); }
  return out;
}

// upKey is the line [ goes to from the cursor's: the line it is one level
// inside, as navKeys walks them (the list line a nested one is under, the
// line whose opened contents hold it, the Fold, Ask or Section it is in);
// '' none (a Section's heading, the title, a notice), as the terminal's.
export function upKey(page, ui) {
  if (ui.panel || !page) return '';
  let found = '';
  const walk = (ts, up) => {
    for (const t of ts || []) {
      const self = stops(t) ? t.Key : up;
      if (stops(t) && t.Key === ui.cur) found = up;
      if (t.Kind !== 'notice' && t.Stop && t.CanOpen && isOpen(ui, t)) walk(t.Body, self);
      walk(t.Subs, self);
      if (t.Kind === 'section' || ((t.Kind === 'fold' || t.Kind === 'ask') && isOpen(ui, t))) walk(t.Kids, self);
    }
  };
  walk(page.Notices, '');
  walk(page.Things, '');
  return found;
}

// placed keeps the cursor on the same line across a new page. When its
// line went, it goes to the nearest: as the page's own move if the
// person's act took the line away (going), else keeping what it came to
// (the server then finds the line rewritten, and refuses keys until the
// person moves).
export function placed(ui, page, now) {
  const keys = navKeys(page, ui);
  const going = ui.going;
  ui = { ...ui, going: '' };
  if (!keys.length) return { ...ui, cur: '' };
  if (ui.cur && keys.includes(ui.cur)) return { ...ui, lastIndex: keys.indexOf(ui.cur) };
  const had = ui.cur !== '';
  // The comments narrowed and the cursor's no longer among them: the
  // first of those found.
  if (had && ui.panel && searching(ui) && ui.cur !== going) return { ...ui, cur: keys[0], lastIndex: 0 };
  // The page puts the cursor on its first row (a line of text only when
  // there is none), as the terminal does.
  const rows = index(page).things;
  const first = Math.max(keys.findIndex((k) => rows.get(k) && rows.get(k).Stop), 0);
  const i = had ? Math.min(ui.lastIndex || 0, keys.length - 1) : first;
  const cur = keys[Math.max(i, 0)];
  const out = { ...ui, cur, lastIndex: i };
  if ((had && ui.cur === going) || !had) {
    // The person took the line away (hid it, took the comment back): the
    // page's own move. Or the page put the cursor on its first line.
    const t = index(page).things.get(cur);
    Object.assign(out, { how: had ? 'app' : 'start', at: now, sel: t ? t.Token : '' });
    if (!had) out.start = true;
  }
  return out;
}

// setCursor moves the cursor to key: by the person (keys, Tab, a click)
// or by the page (space, g).
export function setCursor(ui, page, key, how, now) {
  const t = index(page).things.get(key);
  return { ...ui, cur: key, how, at: now, sel: t ? t.Token : '', start: false, lastIndex: navKeys(page, ui).indexOf(key) };
}

export function move(ui, page, d, now) {
  const keys = navKeys(page, ui);
  if (!keys.length) return ui;
  let i = keys.indexOf(ui.cur);
  i = i < 0 ? 0 : Math.max(0, Math.min(keys.length - 1, i + d));
  return setCursor(ui, page, keys[i], 'person', now);
}

export function setOpen(ui, keys, open = true) {
  const o = { ...ui.open };
  for (const k of keys) o[k] = open;
  return { ...ui, open: o };
}

// toggle is enter on line key (one that opens): it opens or closes, no
// more (the comments the AI is done with stay folded into one line; all
// are on the comments page).
export function toggle(ui, page, key) {
  const t = index(page).things.get(key);
  if (!t || !t.CanOpen) return ui;
  return setOpen(ui, [key], !isOpen(ui, t));
}

// next is where space goes: the nearest marked line below the cursor
// (else the first), and the Folds to open on the way; null when none.
export function next(ui, page) {
  const order = [...index(page).things.keys()];
  const at = order.indexOf(ui.cur);
  const nx = (page && page.Next) || [];
  if (!nx.length) return null;
  return nx.find((x) => order.indexOf(x.Key) > at) || nx[0];
}

// The message on the bottom line. clear takes it off when page's rule
// (page.MsgClears, as Clears) says event ev does.
export const say = (ui, msg, tone) => ({ ...ui, status: msg || '', statusTone: tone || '', statusSeq: ui.statusSeq + 1 });
export function clear(ui, page, ev) {
  const cl = (page && page.Clears) || ['key', 'editor', 'panel', 'pointer'];
  return cl.includes(ev) && ui.status ? { ...ui, status: '' } : ui;
}

// openPanel shows the comments page in the report's place, its cursor
// where it was left (else on the first comment); closePanel shows the
// report again, its cursor where it was. Each keeps its own cursor (and
// the page, its own scroll), as the terminal's two screens.
export function openPanel(ui, page) {
  if (ui.panel) return ui;
  const out = { ...ui, panel: true, mode: 'comments', editor: null,
    reportCur: { cur: ui.cur, how: ui.how, at: ui.at, sel: ui.sel, start: ui.start, lastIndex: ui.lastIndex }, cur: '' };
  const keys = navKeys(page, out);
  const cur = keys.includes(ui.commentsCur) ? ui.commentsCur : keys[0] || '';
  return { ...out, cur, how: 'person', start: false, lastIndex: Math.max(keys.indexOf(cur), 0) };
}

export function closePanel(ui) {
  if (!ui.panel) return ui;
  const out = { ...ui, panel: false, mode: 'normal', commentsCur: ui.cur };
  if (ui.editor && ui.editor.at && ui.editor.at.startsWith('#')) out.editor = null;
  if (ui.reportCur) Object.assign(out, ui.reportCur);
  out.reportCur = null;
  return out;
}

// canGoto says whether g has anywhere to go: a place, a link of the
// cursor's line, back, or the top (g g: any line at all).
export function canGoto(ui, page) {
  if (!page) return false;
  if (ui.panel) return ui.mode === 'comments' && shownComments(page, ui).length > 0;
  const t = index(page).things.get(ui.cur);
  return !!((page.Jumps || []).length || (t && (t.Links || []).some((l) => l.Num)) || (ui.back || []).length || navKeys(page, ui).length);
}

// edgeKey is the report's first line (d -1: its title) or its last (d 1),
// where g g and G go ('' none). The pinned notices are not among them.
export function edgeKey(page, ui, d) {
  if (!page) return '';
  const keys = navKeys(ui.panel ? page : { ...page, Notices: [] }, ui);
  return (d < 0 ? keys[0] : keys[keys.length - 1]) || '';
}

// A parent marked only by its contents gets a letter while visible and
// closed. The server gives the candidates in report order and the letters
// for each position, including empty letters beyond the limit.
function jumpPlaces(page, ui) {
  const candidates = (page && page.Jumps) || [];
  if (!candidates.some((p) => p.ClosedOnly)) return candidates;
  const { things } = index(page);
  const open = (k) => isOpen(ui, things.get(k));
  return candidates.filter((p) => !p.ClosedOnly || (!open(p.Key) && (p.Open || []).every(open)))
    .map((p, i) => ({ ...p, Letter: candidates[i].Letter }));
}

// startGoto enters g with the places as they are now (page.Jumps): their
// letters and where they go stay until g is left, the page read again
// meanwhile or not (a mark gone since still goes to its line; a rewrite
// of the report leaves g: rewritten). at is when g was pressed (now: ms);
// a second g goes to the top only within page.TopWithin of it.
export function startGoto(ui, page, at) {
  if (!canGoto(ui, page)) return ui;
  return { ...ui, mode: 'goto', jumps: jumpPlaces(page, ui), gotoAt: at, topGone: false };
}

// places is g's places: those given when g was pressed, or the page's
// (a page drawn in g without pressing it: the gallery).
export const places = (ui, page) => (ui.mode === 'goto' && ui.jumps ? ui.jumps : jumpPlaces(page, ui));

// letterAt is the letter of the place at line key while g waits ('' none).
export function letterAt(ui, page, key) {
  if (ui.mode !== 'goto') return '';
  const p = places(ui, page).find((x) => x.Letter && x.Key === key);
  return p ? p.Letter : '';
}

// topLeft is how long, at now (ms), a g still goes to the top while g
// waits (0 none: a g leaves, and the bar no longer lists g 先頭). At
// page.TopWithin exactly it still does (1: the last ms).
export function topLeft(ui, page, now) {
  if (ui.mode !== 'goto' || ui.topGone || typeof ui.gotoAt !== 'number') return 0;
  const left = (page.TopWithin || 0) - (now - ui.gotoAt);
  return left >= 0 ? left + 1 : 0;
}

// rewritten is ui after a page came (next, after prev): while g (or y) waits, a
// rewrite of the report leaves goto mode (moved: the page says
// MsgMoved), so a letter never comes to mean another place and a g after
// it waits anew (as the terminal's).
export function rewritten(ui, prev, next) {
  if ((ui.mode !== 'goto' && ui.mode !== 'copy') || !prev || !next || prev.ReportSum === next.ReportSum) return { ui, moved: false };
  return { ui: ui.mode === 'copy' ? endCopy(ui) : endGoto(ui), moved: true };
}

// topRunOut is ui once the time for g g has passed: the bar without g 先頭.
export const topRunOut = (ui) => (ui.mode === 'goto' ? { ...ui, topGone: true } : ui);

// linkOf is the cursor line's link digit k follows (null none).
export function linkOf(page, ui, k) {
  const t = index(page).things.get(ui.cur);
  return ((t && t.Links) || []).find((l) => l.Num && String(l.Num) === k) || null;
}

// follow is where a link to row id target goes: the line's key and the
// Folds around it to open (outermost first); null when the line is not
// on the page (hidden, while hidden lines are not shown).
export function follow(page, target) {
  const i = index(page);
  const key = i.byTarget.get(target);
  return key ? { key, up: i.parents.get(key) || [] } : null;
}

// remember is ui with where it is now (the cursor, the scroll) pushed for
// g - to come back to (20 at most).
export const remember = (ui, y) => ({ ...ui, back: [...(ui.back || []), { cur: ui.cur, y }].slice(-20) });
export const endGoto = (ui) => ({ ...ui, mode: base(ui), gotoAt: null, topGone: false });

// codesOf is the code y copies on the cursor's line (page.CodesOf, each
// with its letter): what its row holds only while the row is open
// (page.ShownCodes). The cursor does not move while y waits, so the
// pieces and their letters stay what they were when y was pressed.
export function codesOf(ui, page) {
  if (ui.panel) return [];
  const t = index(page).things.get(ui.cur);
  if (!t) return [];
  return (t.Codes || []).filter((c) => !c.Inner || isOpen(ui, t));
}

// startCopy is y with more than one piece: the page waits for a letter.
export const startCopy = (ui) => ({ ...ui, mode: 'copy' });
export const endCopy = (ui) => (ui.mode === 'copy' ? { ...ui, mode: base(ui) } : ui);

// jumpOf is the place g goes to with letter k (null none).
export function jumpOf(ui, page, k) {
  return places(ui, page).find((p) => p.Letter && p.Letter === k) || null;
}

export const openHelp = (ui) => ({ ...ui, mode: 'help', helpFrom: ui.mode });
export const closeHelp = (ui) => ({ ...ui, mode: ui.helpFrom === 'editor' && ui.editor ? 'editor' : base(ui) });
export const openImage = (ui, n) => ({ ...ui, mode: 'image', image: n, imageFrom: ui.mode });
export const closeImage = (ui) => ({ ...ui, mode: ui.imageFrom === 'editor' && ui.editor ? 'editor' : base(ui), image: 0 });

export const openEditor = (ui, ed) => ({ ...ui, mode: 'editor', editor: { text: '', ...ed } });
export const closeEditor = (ui) => ({ ...ui, mode: base(ui), editor: null });
export const editText = (ui, text) => (ui.editor ? { ...ui, editor: { ...ui.editor, text } } : ui);

export const setConn = (ui, conn, msg) => ({ ...ui, conn, connMsg: msg || '' });

// The comments' search (/): openFind gives the field the focus (with the
// words it holds, if any); typed sets the words; keepFind (enter) leaves
// the field, the list narrowed; dropFind (esc in the field) gives it up,
// the cursor back where it was before /; unfind (esc outside it) shows
// every comment again, the cursor staying.
export const openFind = (ui) => (ui.panel ? { ...ui, finding: true, findFrom: ui.cur } : ui);
export const typed = (ui, find) => ({ ...ui, find });
export const keepFind = (ui) => ({ ...ui, finding: false, find: searching(ui) ? ui.find : '' });
export const dropFind = (ui) => ({ ...ui, finding: false, find: '', cur: ui.findFrom || ui.cur });
export const unfind = (ui) => ({ ...ui, finding: false, find: '' });

// facts is how the cursor came to line t, for the server's guard.
export function facts(ui, t, now) {
  return { Start: ui.start, How: ui.how, Ago: Math.round(now - ui.at), Sel: ui.sel || t.Token, Open: isOpen(ui, t) };
}

// offerOf is the server's offer for the cursor's line, if it is for the
// line as it is now (null otherwise).
export function offerOf(ui) {
  const o = ui.offer;
  return o && o.key === ui.cur && o.sel === ui.sel ? o.offer : null;
}
