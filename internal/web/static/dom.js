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

// spans draws inline text (page.Span): bold, code, links (a link only
// outside a row's button, and only where the server says it opens:
// s.Opens); "\n" breaks the line. A
// row link (Target: [text](#id)) goes to that row: a button of its own
// outside a row's button, inside one a span the click still finds
// (data-link); its digit (Num) is drawn before it, shown only while g
// waits on its line (CSS: .row.nums).
export function spans(parent, ss, inButton) {
  for (const s of ss || []) {
    let e;
    switch (s.Style) {
      case 'bold': e = el('strong', 'b'); break;
      case 'code': e = el('code'); break;
      case 'link':
        if (s.Target) {
          e = el(inButton ? 'span' : 'button', 'link rowlink');
          if (!inButton) e.type = 'button';
          e.dataset.link = s.Target;
          if (s.Num) parent.appendChild(el('span', 'linknum jumpkey', String(s.Num)));
        } else if (!inButton && s.Opens) {
          e = anchor(el('a', 'link'), s.URL, s.Opens);
        } else {
          e = el('span', 'link quiet');
        }
        break;
      default: e = document.createDocumentFragment();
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

// openOut opens an outside link (a Link's URL: a click on its title, g
// and its digit) as an anchor to it would (anchor: the server's Opens).
export function openOut(url, opens) {
  if (!url || !opens) return;
  anchor(document.createElement('a'), url, opens).click();
}

// dest is where the cursor's Link goes, for the left of the bar (the
// terminal's hint line; a browser's status line): its URL as a link
// (opening as the title does) or its path as text, faint. Too long, it is
// cut in the middle: the head gives way (…), the end stays (fitDest drops
// http(s):// first).
export function dest(t) {
  const s = t.URL || t.Path || '';
  const d = t.Opens ? anchor(el('a', 'dest'), t.URL, t.Opens) : el('span', 'dest');
  d.dataset.full = s;
  destText(d, s);
  return d;
}

function destText(d, s) {
  const cut = Math.max(s.length - Math.min(16, Math.floor(s.length / 2)), 0);
  d.replaceChildren(el('span', 'dh', s.slice(0, cut)), el('span', 'dt', s.slice(cut)));
}

// fitDest drops http(s):// from a destination that does not fit whole.
export function fitDest(d) {
  const s = d.dataset.full;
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
