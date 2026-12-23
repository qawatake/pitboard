// The shell of an open file of a board (live.go): shows the file, and shows
// it anew when the server says it changed. A file is in a sandboxed frame,
// not trusted: what it says (live-frame.js) is only its own scroll position
// and folds, kept in this tab's history entry and given back to it.
(function () {
  'use strict';
  const root = document.documentElement;
  const url = location.pathname + location.search;
  let shown = root.dataset.v;

  // clean is what a file said of itself, with nothing else in it.
  const num = (n) => (typeof n === 'number' && isFinite(n) ? n : 0);
  const str = (s) => String(s).slice(0, 400);
  const list = (a, max) => (Array.isArray(a) ? a.slice(0, max).filter(Array.isArray) : []);
  function clean(s) {
    if (!s || typeof s !== 'object') return null;
    return {
      x: num(s.x), y: num(s.y), h: num(s.h),
      panes: list(s.panes, 20).map((p) => [str(p[0]), num(p[1]), num(p[2])]),
      folds: list(s.folds, 300).map((f) => [str(f[0]), num(f[1]), num(f[2]), f[3] === true]),
    };
  }

  const reload = root.classList.contains('picture') ? picture() : framed();

  function framed() {
    let cur = null; // the frame seen
    let next = null; // the one loading under it
    let again = false; // changed while next was loading
    let state = clean(history.state && history.state.pitboard);
    let saveTimer = 0;
    let savedAt = 0;

    function make() {
      const f = document.createElement('iframe');
      f.setAttribute('sandbox', 'allow-scripts allow-top-navigation-by-user-activation');
      f.allow = 'clipboard-write *; fullscreen *';
      f.src = url + location.hash;
      return f;
    }
    const tell = (f, m) => f.contentWindow.postMessage(m, '*'); // its origin is opaque
    function give(f) {
      f.given = JSON.stringify(state);
      tell(f, { pitboard: 'restore', state });
    }

    function save() {
      clearTimeout(saveTimer);
      saveTimer = 0;
      savedAt = Date.now();
      history.replaceState({ pitboard: state }, '');
    }

    // swap shows next in place of cur.
    function swap() {
      if (!next) return;
      const old = cur;
      cur = next;
      next = null;
      clearTimeout(cur.late);
      cur.focus(); // the keys go on to the file
      old.remove();
      if (again) load();
    }

    async function load() {
      if (next) { again = true; return; }
      again = false;
      const f = next = make();
      // Gone again since: the last view stays.
      const ok = await fetch(url, { method: 'HEAD' }).then((r) => r.ok, () => false);
      if (!ok) {
        next = null;
        if (again) load();
        return;
      }
      // Ready says when; a file whose script does not run is shown anyway.
      const late = (ms) => { clearTimeout(f.late); f.late = setTimeout(() => { if (next === f) swap(); }, ms); };
      late(10000);
      f.addEventListener('load', () => late(2500));
      document.body.prepend(f); // under cur
    }

    addEventListener('message', (e) => {
      const f = cur && e.source === cur.contentWindow ? cur : next && e.source === next.contentWindow ? next : null;
      const m = e.data;
      if (!f || !m || typeof m !== 'object') return;
      if (m.pitboard === 'hello' && !f.told) {
        f.told = true;
        give(f);
      } else if (m.pitboard === 'ready' && f === next) {
        // Scrolled in the meantime: once more, from where it is now.
        if (f.given !== JSON.stringify(state) && !f.twice) { f.twice = true; give(f); } else swap();
      } else if (m.pitboard === 'state' && f === cur) {
        state = clean(m.state);
        // A browser refuses many writes of the history in a short time.
        const wait = savedAt + 500 - Date.now();
        if (wait <= 0) save();
        else if (!saveTimer) saveTimer = setTimeout(save, wait);
      }
    });

    // A link to #x in the file acts on this tab, whose address has the
    // same path, so only the hash changes; the file is told to go there.
    // An entry gone back to has the state it was left in.
    addEventListener('hashchange', () => {
      clearTimeout(saveTimer);
      saveTimer = 0;
      const s = clean(history.state && history.state.pitboard);
      if (s) state = s;
      tell(cur, { pitboard: 'go', hash: location.hash, state: s });
    });

    // On paper the frame is as long as the file, not as the window.
    addEventListener('beforeprint', () => {
      if (!state || !state.h) return;
      cur.style.width = document.body.style.width = innerWidth + 'px';
      cur.style.height = document.body.style.height = Math.min(Math.max(state.h, innerHeight), 200000) + 'px';
    });
    addEventListener('afterprint', () => {
      for (const e of [cur, document.body]) e.style.width = e.style.height = '';
    });

    // The keys go to the file.
    addEventListener('focus', () => cur.focus());
    cur = make();
    document.body.append(cur);
    cur.focus();
    return load;
  }

  // A picture is shown as the browser shows one: fitted to the window, a
  // click for its full size.
  function picture() {
    const name = document.title;
    let img = null;
    let full = false;
    function fit() {
      const large = img.naturalWidth > innerWidth || img.naturalHeight > innerHeight;
      img.className = !large ? '' : full ? 'full' : 'small';
    }
    function put(i) {
      if (img) img.replaceWith(i); else document.body.append(i);
      img = i;
      img.alt = name;
      img.addEventListener('click', () => { full = !full; fit(); });
      const loaded = () => {
        if (img.naturalWidth) document.title = name + ' (' + img.naturalWidth + '×' + img.naturalHeight + ')';
        fit();
      };
      if (img.complete) loaded(); else img.addEventListener('load', loaded);
    }
    addEventListener('resize', fit);
    const first = new Image();
    first.src = url;
    put(first);
    return async function () {
      const i = new Image();
      // Else this page's own copy of the picture would be shown again.
      i.src = url + (location.search ? '&' : '?') + 'v=' + shown;
      const v = shown;
      try { await i.decode(); } catch { return; } // half written, or gone again
      if (v === shown) put(i);
    };
  }

  function changed(e) {
    const s = JSON.parse(e.data);
    if (s.v === shown) return;
    shown = s.v;
    if (!root.classList.contains('picture')) {
      document.title = s.title;
      let icon = document.querySelector('link[rel=icon]');
      if (s.icon && !icon) {
        icon = document.createElement('link');
        icon.rel = 'icon';
        document.head.append(icon);
      }
      if (s.icon && icon.getAttribute('href') !== s.icon) icon.href = s.icon;
    }
    reload();
  }

  // The stream is open only while the tab is seen: a browser keeps six
  // connections to one server, for all its tabs. The first event says what
  // is now, so what changed meanwhile (or while the server was down) shows
  // when it opens again.
  let es = null;
  let timer = 0;
  let wait = 1000;
  function open() {
    clearTimeout(timer);
    if (es || document.hidden) return;
    const s = es = new EventSource(root.dataset.events);
    s.addEventListener('open', () => { wait = 1000; });
    s.addEventListener('message', changed);
    s.addEventListener('error', () => {
      if (s.readyState !== EventSource.CLOSED || es !== s) return; // it tries again itself
      es = null;
      timer = setTimeout(open, wait);
      wait = Math.min(wait * 2, 10000);
    });
  }
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) { wait = 1000; open(); return; }
    clearTimeout(timer);
    if (es) es.close();
    es = null;
  });
  open();
})();
