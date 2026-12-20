// What a key means on the page now: key -> intent. Pure: it reads the
// event's key and target, uiState and the page, and says what to do; the
// doing is main.js's. null: the key is not the page's (the browser's own,
// or text being written).

import { canGoto, cursorComment, index, searching, topLeft } from './state.js';

// imeFree makes keys work with a Japanese input method left on: full-width
// letters and symbols become their ASCII keys, ・ is / and 「 is [ (what
// / and [ type then).
export function imeFree(k) {
  if (k.length === 1) {
    const c = k.charCodeAt(0);
    if (c >= 0xff01 && c <= 0xff5e) return String.fromCharCode(c - 0xfee0);
    if (c === 0x3000) return ' ';
    if (c === 0x30fb) return '/';
    if (c === 0x300c) return '[';
  }
  return k;
}

// intentOf is what key event e does, pressed at now (ms). An intent is
// {do, ...}; trap: Tab stays in the dialog that is open (its selector).
export function intentOf(e, ui, page, now) {
  const tg = e.target || {};
  const k = imeFree(e.key);
  if (ui.mode === 'image') {
    if (k === 'Escape') return { do: 'closeImage' };
    if (k === 'Tab') return { do: 'trap', in: '.viewer' };
    return null;
  }
  if (ui.mode === 'help') {
    if (k === 'Escape' || k === '?' || k === 'q') return { do: 'closeHelp' };
    if (k === 'Tab') return { do: 'trap', in: '.help' };
    return null;
  }
  const writing = tg.tagName === 'TEXTAREA' || tg.tagName === 'INPUT' || tg.isContentEditable;
  if (writing) return null; // the editor's own keys (editor.js)
  if (e.ctrlKey || e.metaKey || e.altKey || e.isComposing) return null;
  if (!page) return null;
  const onButton = tg.tagName === 'BUTTON' && !(tg.dataset && tg.dataset.nav);
  // While g waits, a second g goes to the top only soon after the first
  // (page.TopWithin); later it leaves, as a key nothing has (late).
  if (ui.mode === 'goto' && ui.panel) {
    if (k === 'Shift') return null; // wait for the shifted key (g, Shift, G)
    if (k === 'o') return { do: 'commentGoto', act: 'go' };
    if (k === 'g' && topLeft(ui, page, now)) return { do: 'commentGoto', act: 'top' };
    return { do: 'commentGoto', act: 'endGoto' };
  }
  if (ui.mode === 'goto') return k === 'g' && !topLeft(ui, page, now) ? { do: 'goto', key: k, late: true } : { do: 'goto', key: k };
  // While y waits, a letter copies its piece; any other key leaves.
  if (ui.mode === 'copy') return k === 'Shift' ? null : { do: 'copyPick', key: k };
  switch (k) {
    // j k move the cursor's line; ↑ ↓ are the browser's (the page
    // scrolls), as on the terminal.
    case 'j': return { do: 'move', d: 1 };
    case 'k': return { do: 'move', d: -1 };
    // [ goes one level up (state.js upKey); on the comments page, nothing.
    case '[': return ui.panel ? { do: 'none' } : { do: 'up' };
    case 'Enter':
      // the button's own; on a link (an <a>: a link out), it opens it
      if (onButton || tg.tagName === 'A' || (tg.dataset && tg.dataset.nav)) return null;
      return ui.cur ? { do: 'toggle' } : null;
    case ' ':
      if (onButton) return null;
      return ui.panel ? { do: 'none' } : { do: 'next' };
    case '?': return { do: 'help' };
    case 'u': return { do: 'undo' };
    case 's': return { do: 'send' };
    case 'm': return { do: 'write' };
    case 'H': return ui.panel ? null : { do: 'showHidden' };
    case 'A': return ui.panel ? null : { do: 'readAll' };
    case 'G': return ui.panel && (ui.mode !== 'comments' || !canGoto(ui, page)) ? null : { do: 'edge', d: 1 };
    case 'g':
      return canGoto(ui, page) ? { do: 'startGoto' } : null;
    // y copies the code of the cursor's line (on the report).
    case 'y': return ui.panel ? null : { do: 'copy' };
    // l goes to the comments page and back to the report (the
    // terminal's l, its two screens), as the bar's コメント N / ← 報告.
    // On the comments page q goes back too (as the terminal's: it never
    // quits there). While the editor is open (the focus out of its text)
    // they wait for it, as esc, ← 報告 and the bar's button do: the
    // editor first.
    case 'l':
      if (ui.mode === 'editor') return { do: 'none' };
      if (ui.panel) return { do: 'closePanel' };
      return ui.conn === 'live' ? { do: 'openPanel' } : { do: 'none' };
    case 'q':
      if (ui.panel) return ui.mode === 'editor' ? { do: 'none' } : { do: 'closePanel' };
      break;
    // / searches the comments, on the comments page only, when there is
    // one. On the report, and with no comment, it is not the page's: the
    // browser's own (its find, in Firefox).
    case '/':
      if (!ui.panel || !(page.Comments || []).length) return null;
      return ui.mode === 'comments' ? { do: 'find' } : { do: 'none' };
    // esc on an answered Ask takes the answer back (the server's guard
    // says; elsewhere it does nothing).
    // On the comments page it goes back to the report.
    case 'Escape':
      if (ui.mode === 'editor') return { do: 'closeEditor' }; // the editor goes first, never the answer
      if (ui.panel && searching(ui)) return { do: 'unfind' }; // every comment again first
      if (ui.panel) return { do: 'closePanel' };
      if (!index(page).things.has(ui.cur) || cursorComment(page, ui)) return null;
      return { do: 'press', key: 'esc' };
  }
  const c = cursorComment(page, ui);
  if (c) {
    if (k === 'o' && ui.mode === 'comments') return { do: 'toggle' };
    if (k === 'e') return { do: 'editComment', n: c.N };
    if (k === 'x') return { do: 'retract', n: c.N };
    return null;
  }
  if (ui.panel || !index(page).things.has(ui.cur) || k.length !== 1 || !/[a-zA-Z]/.test(k)) return null;
  // Any other letter goes to the server's guard: it says what it does on
  // this line (or why it does nothing).
  return { do: 'press', key: k };
}
