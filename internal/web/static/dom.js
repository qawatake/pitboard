// Small helpers every part draws with. Report and comment text is data: it
// is only ever put in the page with textContent and created elements,
// never as HTML.

export const el = (tag, cls, text) => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = text;
  return e;
};

// anchor makes a an outside link to url, opening as the server marked it
// (page.Opens): http(s) in a new tab, with no opener or referrer; another
// scheme (an app's) in the same tab, handed to the OS, so that no empty tab
// is left behind.
export function anchor(a, url, opens) {
  a.href = url;
  a.rel = 'noopener noreferrer';
  if (opens === 'tab') a.target = '_blank';
  return a;
}

// spans draws inline text (page.Span): bold, code, links; "\n" breaks
// the line. A jump (Target: [text](#id)) goes to that row: a button
// of its own outside a row's button, inside one a span the click still
// finds (data-link). A link out opens only where the server says it may
// (s.Opens), as a Door's URL does: an <a> outside a row's button, inside
// one a span the click still finds (data-href); one that does not open
// is only colored. A link's digit (Num) is drawn before it, shown only
// while g waits on its line (CSS: .row.nums). A code span (.icode) is
// copied by a click.
export function spans(parent, ss, inButton) {
  for (const s of ss || []) {
    let e;
    switch (s.Style) {
      case 'key': e = el('kbd', 'inline-key ' + s.Color); break;
      case 'mark': e = el('span', 'inline-mark ' + s.Color); break;
      case 'bold': e = el('strong', 'b'); break;
      case 'code': e = el('code', 'icode'); break; // a click copies it (main.js)
      case 'link':
        if (s.Target) {
          e = el(inButton ? 'span' : 'button', 'link rowlink');
          if (!inButton) e.type = 'button';
          e.dataset.link = s.Target;
          if (s.Num) parent.appendChild(el('span', 'linknum jumpkey', String(s.Num)));
        } else if (s.Opens) {
          if (inButton) {
            e = el('span', 'link out');
            e.dataset.href = s.URL;
            e.dataset.opens = s.Opens;
          } else {
            e = anchor(el('a', 'link out'), s.URL, s.Opens);
          }
          if (s.Num) parent.appendChild(el('span', 'linknum jumpkey', String(s.Num)));
        } else {
          e = el('span', 'link');
        }
        break;
      default: e = s.Literal ? el('span', 'literal-mark') : document.createDocumentFragment();
    }
    s.Text.split('\n').forEach((part, i) => {
      if (i > 0) e.appendChild(el('br'));
      e.appendChild(document.createTextNode(part));
    });
    parent.appendChild(e);
  }
  return parent;
}

export const plain = (ss) => (ss || []).map((s) => s.Text).join('');

// openOut opens an outside link (a Door's URL, or one in the text: a
// click on it, g and its digit) as an anchor to it would (anchor: the
// server's Opens).
export function openOut(url, opens) {
  if (!url || !opens) return;
  anchor(document.createElement('a'), url, opens).click();
}

// dest is where the cursor's line goes (page.Dest), for the left of the
// bar (the terminal's hint line; a browser's status line): a URL as a
// link (opening as the link does) or a path as text, faint; with more
// than one link out, only how many (d.Word). Too long, it is cut in the
// middle: the head gives way (…), the end stays (fitDest drops
// http(s):// first).
export function dest(d) {
  if (d.Word) return el('span', 'dest', d.Word);
  const s = d.URL || d.Path || '';
  const e = d.Opens ? anchor(el('a', 'dest'), d.URL, d.Opens) : el('span', 'dest');
  e.dataset.full = s;
  destText(e, s);
  return e;
}

export function destText(d, s) {
  const cut = Math.max(s.length - Math.min(16, Math.floor(s.length / 2)), 0);
  d.replaceChildren(el('span', 'dh', s.slice(0, cut)), el('span', 'dt', s.slice(cut)));
}

// fitDest drops http(s):// from a destination that does not fit whole.
export function fitDest(d) {
  const s = d.dataset.full;
  if (s == null) return; // how many links: never long
  destText(d, s);
  const h = d.firstChild;
  if (h.scrollWidth > h.clientWidth) {
    const short = s.replace(/^https?:\/\//, '');
    if (short !== s) destText(d, short);
  }
}

// word is a word in its tone's color (page.Word); state words never wrap.
export function word(w, extra) {
  if (!w || !w.Text) return null;
  return el('span', 'word ' + w.Tone + (extra ? ' ' + extra : ''), w.Text);
}

// keyLabel is a key and what it does, as the bar and the keys list write
// it: the key bold, then the word.
export function keyLabel(key, label) {
  const f = document.createDocumentFragment();
  f.append(el('kbd', '', key));
  if (label) f.append(' ' + label);
  return f;
}
