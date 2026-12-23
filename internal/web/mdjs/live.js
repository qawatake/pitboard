// The shell of an open file of a board (live.go): shows the file, and shows
// it anew when the server says it changed. A file is in a sandboxed frame,
// not trusted: what it says (live-frame.js) is only its own scroll position
// and folds, kept in this tab's history entry and given back to it.
(function () {
  'use strict';
  const root = document.documentElement;
  const url = location.pathname + location.search;
  let shown = root.dataset.v; // the version of what is seen
  // The file's own key: only a page served as this file has it, so what
  // another file says (one the frame went to) does not count.
  let key = root.dataset.key;
  // status is what the server answers for the file: 0 when it does not.
  const status = () => fetch(url, { method: 'HEAD' }).then((r) => r.status, () => 0);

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
    let again = null; // what changed while next was loading
    let state = clean(history.state && history.state.pitboard);
    let saveTimer = 0;
    let savedAt = 0;

    function make(info) {
      const f = document.createElement('iframe');
      f.setAttribute('sandbox', 'allow-scripts allow-top-navigation-by-user-activation');
      f.allow = 'clipboard-write *; fullscreen *';
      f.src = url + location.hash;
      f.info = info;
      return f;
    }
    // Its port is held by the file's page: what is sent there never
    // reaches a page the frame went to since.
    const tell = (f, m) => { if (f.port) f.port.postMessage(m); };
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

    // focus gives the keys to the file. Straight from one frame to the
    // other Chromium loses them at every second time: this window has them
    // in between. A tab that does not have them takes none; when it gets
    // them, the listener of focus below passes them on.
    let passing = false; // window.focus() may call the listener below
    function focus() {
      if (passing || !document.hasFocus()) return;
      passing = true;
      window.focus();
      cur.focus();
      passing = false;
    }

    // swap shows next in place of cur.
    function swap() {
      if (!next) return;
      const old = cur;
      cur = next;
      next = null;
      clearTimeout(cur.late);
      shown = cur.info.v;
      named(cur.info);
      old.blur();
      focus();
      old.remove();
      if (again) load(again);
    }

    // drop leaves the last view: the file is gone again, or the server is.
    // shown stays, so the stream's next event loads it.
    function drop() {
      clearTimeout(next.late);
      next.remove();
      next = null;
      if (again) load(again);
    }

    async function load(info) {
      if (next) {
        if (info.v !== next.info.v) again = info;
        return;
      }
      again = null;
      const f = next = make(info);
      const s = await status();
      if (s === 0 || s === 404) { drop(); return; }
      // Ready says when. What has no script to say it (an error, a file
      // that ends in an open comment) is shown if the server still has it.
      const late = (ms) => {
        clearTimeout(f.late);
        f.late = setTimeout(async () => {
          const now = await status();
          if (next !== f) return;
          if (now === 0 || now === 404) drop(); else swap();
        }, ms);
      };
      late(10000);
      f.addEventListener('load', () => late(s === 200 ? 2500 : 50));
      document.body.prepend(f); // under cur
    }

    // hello, from the file's own page, brings the port for all the rest.
    addEventListener('message', (e) => {
      const f = cur && e.source === cur.contentWindow ? cur : next && e.source === next.contentWindow ? next : null;
      const m = e.data;
      if (!f || !m || m.pitboard !== 'hello' || m.key !== key || !e.ports[0]) return;
      if (f.port) f.port.close();
      const port = f.port = e.ports[0];
      port.onmessage = (e) => { if (f.port === port) heard(f, e.data); };
      give(f);
    });
    function heard(f, m) {
      if (!m || typeof m !== 'object') return;
      if (m.pitboard === 'ready' && f === next) {
        // Scrolled in the meantime: once more, from where it is now.
        if (f.given !== JSON.stringify(state) && !f.twice) { f.twice = true; give(f); } else swap();
      } else if (m.pitboard === 'state' && f === cur) {
        state = clean(m.state);
        // A browser refuses many writes of the history in a short time.
        const wait = savedAt + 500 - Date.now();
        if (wait <= 0) save();
        else if (!saveTimer) saveTimer = setTimeout(save, wait);
      }
    }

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

    addEventListener('focus', focus);
    cur = make(null);
    // The server went before the file came: what is seen is no version.
    const first = cur;
    first.addEventListener('load', async () => {
      if (!first.port && await status() === 0 && cur === first) shown = '';
    }, { once: true });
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
    let asked = ''; // the version being loaded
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
    first.addEventListener('error', () => { if (img === first) shown = ''; });
    return async function ({ v }) {
      if (asked === v) return;
      asked = v;
      const i = new Image();
      // Else this page's own copy of the picture would be shown again.
      i.src = url + (location.search ? '&' : '?') + 'v=' + v;
      // Refused when half written, gone again, or the server is.
      const ok = await i.decode().then(() => true, () => false);
      if (asked !== v) return;
      asked = '';
      if (ok) { shown = v; put(i); }
    };
  }

  // named gives the tab the title and icon of the file.
  function named(s) {
    document.title = s.title;
    let icon = document.querySelector('link[rel=icon]');
    if (s.icon && !icon) {
      icon = document.createElement('link');
      icon.rel = 'icon';
      document.head.append(icon);
    }
    if (s.icon && icon.getAttribute('href') !== s.icon) icon.href = s.icon;
  }

  function changed(e) {
    const s = JSON.parse(e.data);
    key = s.key; // another once the server started again
    if (s.v !== shown) reload(s);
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
