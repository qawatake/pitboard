// Added to a board's file shown in its shell (live.go, live.js): tells the
// shell where the file is scrolled to and which <details> the person opened
// or closed, puts them back after a reload, and makes the file's links act
// on the tab, as if the file were not in a frame.
(function () {
  'use strict';
  const me = document.currentScript;
  if (me) me.remove();
  if (parent === window) return;
  // Said and heard over a port of this page's own, handed to the shell
  // with the key that shows it is the file's.
  const { port1: port, port2 } = new MessageChannel();
  const tell = (m) => port.postMessage(m);
  const page = () => document.scrollingElement || document.documentElement;

  // A fold is known by its summary and those of the folds around it, with
  // numbers left out ("Done (3)" becomes "Done (4)"), and by its place
  // among the ones with the same words.
  function folds() {
    const seen = new Map();
    return Array.from(document.querySelectorAll('details')).slice(0, 2000).map((el) => {
      const words = [];
      for (let d = el; d && words.length < 6; d = d.parentElement && d.parentElement.closest('details')) {
        const s = d.querySelector(':scope > summary');
        words.unshift((s ? s.textContent : '').trim().replace(/\d+/g, '0').slice(0, 50));
      }
      const key = words.join('\n');
      const n = seen.get(key) || 0;
      seen.set(key, n + 1);
      return { el, key: key + '\n#' + n };
    });
  }
  const written = new Map(); // each fold as the file has it
  for (const f of folds()) written.set(f.el, f.el.open);
  const turned = new Set(); // those the person turned
  function mark(el) {
    if (!written.has(el)) written.set(el, !el.open);
    if (el.open !== written.get(el)) turned.add(el); else turned.delete(el);
  }
  function turn(saved) {
    const all = folds();
    const byKey = new Map(all.map((f) => [f.key, f.el]));
    const set = (el, open) => { el.open = open; done.add(el); mark(el); };
    const done = new Set();
    const lost = [];
    for (const s of saved) {
      if (byKey.has(s[0])) set(byKey.get(s[0]), s[3]); else lost.push(s);
    }
    // Its summary was written anew: the one in its place, if as many.
    for (const s of lost) {
      const f = all[s[1]];
      if (s[2] === all.length && f && !done.has(f.el)) set(f.el, s[3]);
    }
  }

  // Panes are the elements that scroll by themselves, by their place in
  // the page.
  const panes = new Set();
  function placeOf(el) {
    const p = [];
    for (; el && el !== document.documentElement; el = el.parentElement) {
      p.unshift(Array.prototype.indexOf.call(el.parentElement ? el.parentElement.children : [], el));
    }
    return p.join('.');
  }
  const at = (place) => place.split('.').reduce((el, i) => el && el.children[i], document.documentElement);

  let want = null; // where to scroll to, until the page is long enough
  let until = 0;
  function state() {
    const p = page();
    const all = turned.size ? folds() : [];
    const s = {
      x: want ? want.x : p.scrollLeft, y: want ? want.y : p.scrollTop, h: p.scrollHeight,
      panes: want ? want.panes : [],
      folds: all.map((f, i) => [f.key, i, all.length, f.el.open]).filter((f, i) => turned.has(all[i].el)),
    };
    if (!want) {
      for (const el of panes) {
        if (el.isConnected && (el.scrollLeft || el.scrollTop)) s.panes.push([placeOf(el), el.scrollLeft, el.scrollTop]);
      }
    }
    return s;
  }
  let timer = 0;
  let started = false;
  function report(now) {
    if (!started) return;
    if (now) {
      clearTimeout(timer);
      timer = 0;
      tell({ pitboard: 'state', state: state() });
    } else if (!timer) timer = setTimeout(() => report(true), 100);
  }

  // scroll goes to want as far as the page is long by now, and again as it
  // grows (pictures, diagrams, what scripts draw), until the person moves.
  function scroll() {
    if (!want) return true;
    page().scrollTo({ left: want.x, top: want.y, behavior: 'instant' });
    for (const [place, x, y] of want.panes) {
      const el = at(place);
      if (el) el.scrollTo({ left: x, top: y, behavior: 'instant' });
    }
    return Math.abs(page().scrollTop - want.y) < 2;
  }
  const drawing = () => document.querySelector('pre.mermaid:not([data-processed])') !== null;
  let loop = 0;
  function settle() {
    clearInterval(loop);
    until = 0;
    let ready = false;
    let since = 0;
    const step = () => {
      const there = scroll();
      if (document.readyState !== 'complete') return;
      if (!since) since = Date.now();
      const past = Date.now() - since;
      if (!ready && ((there && !drawing()) || past > (drawing() ? 1500 : 300))) {
        ready = true;
        // Painted first, so that nothing blank is seen.
        const t = setTimeout(say, 200);
        requestAnimationFrame(() => requestAnimationFrame(() => { clearTimeout(t); say(); }));
      }
      if (!want || past > 2000) {
        want = null;
        clearInterval(loop);
        report();
      }
    };
    let told = false;
    const say = () => { if (!told) { told = true; tell({ pitboard: 'ready' }); } };
    loop = setInterval(step, 30);
    step();
  }
  for (const t of ['wheel', 'keydown', 'pointerdown', 'touchstart']) {
    addEventListener(t, () => { want = null; }, { capture: true, passive: true });
  }

  port.onmessage = (e) => {
    const m = e.data;
    if (m.pitboard === 'go' && m.hash !== location.hash) location.replace(m.hash || '#');
    if (m.state) {
      turn(m.state.folds);
      want = { x: m.state.x, y: m.state.y, panes: m.state.panes };
    }
    started = true;
    if (m.pitboard === 'restore' || m.state) settle(); else report();
  };

  addEventListener('scroll', (e) => {
    if (e.target instanceof Element && e.target !== page()) panes.add(e.target);
    report();
  }, { capture: true, passive: true });
  addEventListener('toggle', (e) => {
    if (e.target instanceof Element && e.target.localName === 'details') { mark(e.target); report(); }
  }, true);
  addEventListener('resize', () => report());

  function linkOf(e) {
    const a = e.composedPath().find((n) => n instanceof Element && (n.localName === 'a' || n.localName === 'area'));
    const href = a && (a.getAttribute('href') || a.getAttributeNS('http://www.w3.org/1999/xlink', 'href'));
    if (!href) return null;
    try { return { a, href, to: new URL(href, document.baseURI) }; } catch { return null; }
  }
  addEventListener('click', (e) => {
    const l = linkOf(e);
    if (!l) return;
    report(true); // where the entry being left was
    // javascript: runs in the page it is in (runs, below).
    if (!/^(https?|mailto):$/.test(l.to.protocol)) return;
    if (/^(|_self|_parent)$/i.test(l.a.getAttribute('target') || '')) l.a.setAttribute('target', '_top');
  }, true);
  // runs does what a javascript: link says, which Chromium refuses in a
  // sandboxed frame. The file's policy is asked as for any script of it.
  function runs(l) {
    let code = l.to.href.slice('javascript:'.length);
    try { code = decodeURIComponent(code); } catch { /* as written */ }
    const s = document.createElementNS('http://www.w3.org/1999/xhtml', 'script');
    s.textContent = code;
    document.documentElement.append(s);
    s.remove();
  }
  // A link to where the address already is changes nothing on the tab:
  // the file goes there itself.
  addEventListener('click', (e) => {
    const l = linkOf(e);
    if (!l || e.defaultPrevented || e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    if (l.to.protocol === 'javascript:' && /^(|_self|_parent|_top)$/i.test(l.a.getAttribute('target') || '')) {
      e.preventDefault();
      runs(l);
      return;
    }
    if (l.a.getAttribute('target') !== '_top' || !l.href.includes('#')) return;
    if (l.to.href.split('#')[0] !== location.href.split('#')[0] || l.to.hash !== location.hash) return;
    e.preventDefault();
    location.replace(l.to.hash || '#');
  });

  parent.postMessage({ pitboard: 'hello', key: me && me.getAttribute('data-key') }, location.origin, [port2]);
})();
