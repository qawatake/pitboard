// The bar at the bottom: the message line, then the keys as buttons, then
// the way to the other page at the end (on the report l コメント N 未送信
// M: page.ToComments, the terminal's l コメント N, a key as the others; on
// the comments page ← 報告). It is the terminal's hint line: the keys of the cursor's line
// (what the server offers for it: a key it would refuse is never shown),
// then the page's own (page.Bar). On the comments page, the keys of the
// cursor's comment, then l 報告へ (page.ToReport). While writing, only the
// editor's keys (page.EditorHints): no key that would type into the text.
// When there is no room (one line from 900px wide, two below), keys are
// left out in page's order (DropRank), the terminal's: fit() does that
// once the bar is laid out.

import { dest, el, fitDest, keyLabel, plain } from '../dom.js';
import { cursorComment, index, offerOf, panelOrder, searching, upKey } from '../state.js';
import * as goto from './goto.js';
import * as copy from './copy.js';

// key is a key's button: data-act says what it does (a hint's Do).
function key(cx, h, extra = {}) {
  const b = el('button', 'key');
  b.type = 'button';
  b.append(keyLabel(extra.label || h.Key, extra.label ? '' : h.Word));
  b.dataset.act = h.Do;
  b.dataset.key = extra.key || h.Key;
  const r = cx.page.Drop && cx.page.Drop[h.Do];
  if (r) b.dataset.rank = String(r);
  b.setAttribute('aria-keyshortcuts', h.Key === 'enter' ? 'Enter' : h.Key === 'space' ? 'Space' : h.Key === 'esc' ? 'Escape' : h.Key);
  if (extra.aria) b.setAttribute('aria-label', extra.aria);
  if (cx.ui.conn !== 'live') b.disabled = true;
  return b;
}

// note is a key that is not a button (shift+enter, j k, an Ask's a b):
// written as the buttons are, the key bold, what it does in the same
// color as theirs.
const note = (key, word, act) => {
  const s = el('span', 'barnote');
  s.append(keyLabel(key, word));
  if (act) s.dataset.act = act;
  return s;
};

// items is what the bar holds now.
export function items(cx) {
  const { page, ui } = cx;
  const out = [];
  if (ui.mode === 'editor') {
    for (const h of page.Editor || []) {
      out.push(h.Do === 'newline' ? note(h.Key, h.Word, h.Do) : key(cx, h));
    }
    return out;
  }
  if (ui.mode === 'goto') return goto.items(cx, key);
  if (ui.mode === 'copy') return copy.items(cx, key);
  const c = cursorComment(page, ui);
  const t = index(page).things.get(ui.cur);
  // Narrowed (/): the words (/ opens the field again) and esc 解除 lead,
  // kept to the end.
  const fk = page.FoundKeys || [];
  if (ui.panel && searching(ui) && fk.length === 2) {
    const w = key(cx, fk[0], { label: fk[0].Key });
    w.append(' ', el('span', 'yours fword', ui.find.trim().split(/\s+/).join(' ')));
    out.push(w, key(cx, fk[1]));
  }
  if (c) {
    if (!c.GoRefusal) out.push(key(cx, { Do: 'go', Key: 'enter', Word: cx.words("go") }));
    for (const h of page.Comment || []) out.push(key(cx, h));
  }
  // The search, with two comments or more: the first key to go.
  if (ui.panel && !searching(ui) && page.Find && panelOrder(page).length >= 2) out.push(key(cx, page.Find));
  // The way back to the report, as the terminal's (after the comment's keys).
  if (ui.panel && page.ToReport) out.push(key(cx, page.ToReport));
  // On a Door, or a line with links out: where it goes leads the bar
  // (never left out: it is cut in the middle instead).
  if (t && !ui.panel && t.Dest) out.push(dest(t.Dest));
  if (t && !ui.panel) {
    const o = offerOf(ui);
    for (const h of (o && o.Hints) || []) {
      switch (h.Do) {
        case 'wait': out.push(note(h.Key, h.Word, h.Do)); break;
        case 'answer':
          for (const k of o.Options || []) {
            const opt = (t.Kids || []).find((x) => x.OptionKey === k);
            out.push(key(cx, h, { label: k, key: k, aria: h.Word + ': ' + (opt ? plain(opt.Title) : k) }));
          }
          { const w = el('span', 'barnote', h.Word); w.dataset.act = h.Do; out.push(w); }
          break;
        default: out.push(key(cx, h));
      }
    }
    if (page.Up && upKey(page, ui)) out.push(key(cx, page.Up));
  }
  // After a jump (g, a link): the way back.
  if ((ui.back || []).length && !ui.panel) out.push(key(cx, { Do: 'back', Key: 'g -', Word: '← ' + cx.words('back') }));
  for (const h of page.More || []) {
    if (ui.panel && h.Do !== 'undo') continue;
    out.push(key(cx, h));
  }
  for (const h of page.Tail || []) {
    const b = key(cx, h);
    if (h.Do === 'send') { b.classList.add('need'); if (ui.busy) b.disabled = true; }
    out.push(b);
  }
  return out;
}

// draw fills the bottom of the page: the message, the keys, and the way
// to the other page: on the report l コメント N (未送信 M), on the
// comments page ← 報告. It is never left out. (No → after コメント N: its
// width would push u and g - off a one-line bar.)
export function draw(cx, foot) {
  // The message: the person's last act's, else what the line's offer says
  // (a line rewritten under the cursor, one the page put the cursor on).
  // On its own line above the keys, so it never pushes them to a second.
  const status = foot.querySelector('.status');
  const o = !cx.ui.status && cx.ui.mode === 'normal' && !cx.ui.panel ? offerOf(cx.ui) : null;
  const msg = cx.ui.status || (o && o.Message) || '';
  if (status.textContent !== msg) status.textContent = msg;
  status.classList.toggle('need', !!cx.ui.status && cx.ui.statusTone === 'need');
  const hints = foot.querySelector('.hints');
  const focused = hints.contains(document.activeElement) ? document.activeElement.dataset.key : null;
  hints.replaceChildren(...items(cx));
  const b = foot.querySelector('.b-comments');
  const to = cx.ui.panel ? cx.page.ToReport : cx.page.ToComments;
  if (cx.ui.panel) {
    b.replaceChildren('← 報告');
  } else {
    b.replaceChildren(keyLabel(to.Key, to.Word));
    if (cx.page.Unsent > 0) b.append(' ', el('span', 'need', '未送信 ' + cx.page.Unsent));
  }
  b.dataset.act = to.Do;
  b.dataset.key = to.Key;
  b.setAttribute('aria-keyshortcuts', to.Key);
  b.disabled = cx.ui.mode === 'editor' || (!cx.ui.panel && cx.ui.conn !== 'live');
  foot.querySelector('.bar').classList.toggle('jumps', cx.ui.mode === 'goto' || cx.ui.mode === 'copy');
  return focused;
}

// fit leaves keys out, lowest rank first (the last of a rank first), until
// the bar takes one line (900px wide and more) or two. g's list keeps to
// the same: g 先頭 goes first, then its titles are cut shorter, then the
// last places go,
// counted in a "… +N" at its end. It needs the bar laid out (a step after
// drawing).
export function fit(foot) {
  const bar = foot.querySelector('.bar');
  const hints = bar.querySelector('.hints');
  const most = foot.clientWidth >= 900 ? 1 : 2;
  const lines = () => new Set([...bar.children, ...hints.children]
    // A Door's destination leads the first line: it is not counted (it is
    // fit by cutting its middle, never by dropping it).
    .filter((x) => !x.hidden && x.getClientRects().length && x.className !== 'hints' && !x.classList.contains('dest'))
    .map((x) => Math.round(x.getBoundingClientRect().top))).size;
  for (const x of hints.querySelectorAll('.more')) x.remove();
  if (bar.classList.contains('jumps')) {
    const places = [...hints.querySelectorAll('[data-act="jumpTo"], [data-act="copyTo"]')];
    for (const p of places) { p.hidden = false; p.style.removeProperty('--jw'); }
    const none0 = hints.querySelector('.jmore');
    if (none0) none0.textContent = '… +' + none0.dataset.n;
    const top = hints.querySelector('[data-act="top"]');
    if (top) { top.hidden = false; if (lines() > most) top.hidden = true; }
    for (const w of ['12em', '8em', '5em', '6ch']) {
      if (lines() <= most) return;
      for (const p of places) p.style.setProperty('--jw', w);
    }
    // The places left out are counted with those that have no letter
    // (goto.items' "… +N"), in one "… +N" right after the places.
    const none = hints.querySelector('.jmore');
    const base = none ? Number(none.dataset.n) : 0;
    const more = none || el('span', 'barnote more');
    if (!none && places.length) places[places.length - 1].after(more);
    for (let i = places.length - 1; i >= 0 && lines() > most; i--) {
      places[i].hidden = true;
      more.textContent = '… +' + (base + places.length - i);
    }
    if (!more.textContent) more.remove();
    return;
  }
  const keys = [...bar.querySelectorAll('.hints > [data-rank]')];
  for (const k of keys) k.hidden = false;
  const order = keys.map((k, i) => ({ k, r: Number(k.dataset.rank), i })).sort((a, b) => a.r - b.r || b.i - a.i);
  // A Door's destination never adds a line to the bar: the keys are fit
  // without it first, then more go until it fits on as many lines.
  const d = hints.querySelector('.dest');
  if (d) d.hidden = true;
  const drop = (n) => {
    for (const { k } of order) {
      if (lines() <= n) break;
      k.hidden = true;
    }
  };
  drop(most);
  if (!d) return;
  const n = lines();
  d.hidden = false;
  drop(n);
  fitDest(d);
}

const at = (cur, extra) => ({ cur, ...extra });

export const covers = {"mode": {"normal": ["an Item: enter c x, space g, s m ?"]}, "action": {"Options": ["an open Ask: its options"], "Comment": ["an Item: enter c x, space g, s m ?"], "Hide": ["a list line: x, and room for u 元に戻す, space 次へ"], "Read": ["unread: r 読んだ"]}, "hint": {"undo": ["after an act in this tab: u 元に戻す"], "open": ["an Item: enter c x, space g, s m ?"], "close": ["an open Item: enter 閉じる"], "read": ["unread: r 読んだ"], "answer": ["an open Ask: its options"], "clear": ["an answered Ask: esc 答えを消す"], "wait": ["placed by the page: j k 動かすと…"], "comment": ["an Item: enter c x, space g, s m ?"], "hide": ["a list line: x, and room for u 元に戻す, space 次へ"], "next": ["a list line: x, and room for u 元に戻す, space 次へ"], "up": ["a list line: x, and room for u 元に戻す, space 次へ"], "jump": ["an Item: enter c x, space g, s m ?"], "send": ["an Item: enter c x, space g, s m ?"], "write": ["an Item: enter c x, space g, s m ?"], "keys": ["an Item: enter c x, space g, s m ?"], "link": ["a line with one jump: g 1 → where it goes"], "back": ["after a jump: g - ← 戻る"], "comments": ["an Item: enter c x, space g, s m ?"]}, "refusal": {"back": ["refusal: back"], "changed": ["refusal: changed"], "emptyComment": ["refusal: emptyComment"], "goGone": ["refusal: goGone"], "goNoLine": ["refusal: goNoLine"], "linkHidden": ["refusal: linkHidden"], "moved": ["refusal: moved"], "noHide": ["refusal: noHide"], "noMarked": ["refusal: noMarked"], "noUp": ["refusal: noUp"], "noCode": ["refusal: noCode"], "placedAnswer": ["refusal: placedAnswer"], "placedClear": ["refusal: placedClear"], "settlingClear": ["refusal: settlingClear"], "settlingHide": ["refusal: settlingHide"], "settlingReact": ["refusal: settlingReact"], "settlingRetract": ["refusal: settlingRetract"], "settlingShow": ["refusal: settlingShow"], "tooLong": ["refusal: tooLong"]}};

export const differences = {"message": ["a message"], "sent": ["sent"]};

export const variants = [
  { name: 'an Item: enter c x, space g, s m ?', ui: at('hook'), responsive: true },
  { name: 'after an act in this tab: u 元に戻す', ui: at('ただの行'), undo: true },
  { name: 'an open Item: enter 閉じる', ui: at('hook'), open: ['hook'] },
  { name: 'an open Ask: its options', ui: at('where'), open: ['where'] },
  // Use the two-line bar for low-priority hints that drop out of a
  // single line when the report also has marks and unsent comments.
  { name: 'an answered Ask: esc 答えを消す', w: 800, ui: at('unit') },
  { name: 'unread: r 読んだ', ui: at('reply') },
  { name: 'a line with one jump: g 1 → where it goes', w: 800, ui: at('もう 1 つのただの行。仕様は 最小版の仕様') },
  { name: 'after a jump: g - ← 戻る', ui: at('ただの行', { back: [{ cur: 'reply', y: 0 }] }) },
  { name: 'a list line: x, and room for u 元に戻す, space 次へ', ui: at('ただの行') },
  { name: 'placed by the page: j k 動かすと…', ui: at('merge'), open: ['merge'], placed: true },
  { name: 'rewritten under the cursor', ui: at('hook'), locked: true },
  { name: 'a hidden line: x 表示に戻す', fixture: 'hidden', ui: at('h1') },
  { name: 'a message', ui: at('hook', { status: '答え a を付けました: ページの単位' }) },
  { name: 'a message in two parts', ui: at('hook', { status: '送りました。ただ AI が待っていないので、チャットで一言伝えてください。\n次からは AI を pitboard radio -- COMMAND で起動するか、AI に pitboard wait を動かしてもらってください (pitboard help send)' }) },
  { name: 'sending', ui: at('hook', { busy: true, status: '送っています…' }) },
  { name: 'sent', ui: at('hook'), sent: true },
  { name: 'refusal: back', ui: at('hook'), refusal: 'back' },
  { name: 'refusal: changed', ui: at('hook'), refusal: 'changed' },
  { name: 'refusal: emptyComment', ui: at('hook'), refusal: 'emptyComment' },
  { name: 'refusal: goGone', ui: at('hook'), refusal: 'goGone' },
  { name: 'refusal: goNoLine', ui: at('hook'), refusal: 'goNoLine' },
  { name: 'refusal: linkHidden', ui: at('hook'), refusal: 'linkHidden' },
  { name: 'refusal: moved', ui: at('hook'), refusal: 'moved' },
  { name: 'refusal: noHide', ui: at('hook'), refusal: 'noHide' },
  { name: 'refusal: noMarked', ui: at('hook'), refusal: 'noMarked' },
  { name: 'refusal: noUp', ui: at('hook'), refusal: 'noUp' },
  { name: 'refusal: noCode', ui: at('hook'), refusal: 'noCode' },
  { name: 'refusal: placedAnswer', ui: at('hook'), refusal: 'placedAnswer' },
  { name: 'refusal: settlingHide', ui: at('hook'), refusal: 'settlingHide' },
  { name: 'refusal: settlingRetract', fixture: 'comments', ui: { panel: true, mode: 'comments', cur: '#l:first' }, refusal: 'settlingRetract' },
  { name: 'refusal: settlingReact', ui: at('hook'), refusal: 'settlingReact' },
  { name: 'refusal: placedClear', ui: at('hook'), refusal: 'placedClear' },
  { name: 'refusal: settlingClear', ui: at('hook'), refusal: 'settlingClear' },
  { name: 'refusal: settlingShow', ui: at('hook'), refusal: 'settlingShow' },
  { name: 'refusal: tooLong', ui: at('hook'), refusal: 'tooLong' },
  { name: 'a Door: where it goes on the left, g 1 ↗', ui: at('pr'), responsive: true },
  { name: 'a Door to a path: where it goes on the left', ui: at('spec') },
  { name: 'one link out in the text: its URL on the left', ui: at('memo'), responsive: true },
  { name: 'links out in the text: how many on the left', ui: at('refs') },
];
