#!/usr/bin/env node
// web-probe.mjs: drives the live browser page with keys, the wheel and
// window sizes, and checks how it scrolls and lays out: the behaviours
// that unit tests cannot see (main.js, render.js and app.css need a real
// page). Exits 1 when a check fails, 2 when it cannot run.
//
//   node scripts/web-probe.mjs            # from the repository root
//   node scripts/web-probe.mjs -v         # also print every measurement
//   PROBE_ONLY=tall,notices node scripts/web-probe.mjs   # some checks only
//
// It builds pitboard (go build), writes its own boards in a fresh temporary
// directory ($PROBE_TMP, default the system's), and runs its own server
// there (XDG_STATE_HOME in that directory, --port 0, --foreground): it
// never touches another server or your boards. The browser is Playwright's
// headless Chromium (chrome-headless-shell, found under
// ~/Library/Caches/ms-playwright or ~/.cache/ms-playwright; $PROBE_CHROME
// overrides), driven over the DevTools protocol: no playwright package is
// needed. Everything it starts is stopped at the end; the temporary
// directory is removed unless $PROBE_KEEP is set.
//
// Checks (each names the rule it guards):
//   column     the > of a text line is in the rows' > column; the cursor
//              moves no row's or line's text
//   lookahead  j keeps a quarter of the view below the cursor's line, k
//              above it, up to the page's ends; j at the last line reaches
//              the very end
//   grab       after the person scrolls away, a reload never pulls the page
//              back to the cursor
//   offscreen  j / k toward an off-screen cursor bring its line back, the
//              cursor unmoved
//   tall       a line taller than the screen is read half a view at a time,
//              down with j and up with k (no press scrolls more than that)
//   notices    k and j move between notices pinned in the band, scrolled or
//              not
//   rights     right-end words never cover a title nor leave the window, and
//              beside / below stays the same across redraws (360, 640,
//              1280, and just above where a nested list goes beside)
//   band       the band and the first line are at the same height on the
//              report and on the comments page
//   resize     a cursor line on the screen stays on it when the window
//              shrinks

import { spawn, execFileSync } from 'node:child_process';
import { mkdtempSync, mkdirSync, writeFileSync, appendFileSync, readFileSync, readdirSync, existsSync, rmSync } from 'node:fs';
import { homedir, tmpdir } from 'node:os';
import { join, dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const verbose = process.argv.includes('-v');
const only = (process.env.PROBE_ONLY || '').split(',').filter(Boolean);
const repo = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const log = (...a) => { if (verbose) console.log('   ', ...a); };

function die(msg) { console.error('web-probe: ' + msg); process.exit(2); }

function findChrome() {
  if (process.env.PROBE_CHROME) return process.env.PROBE_CHROME;
  for (const base of [join(homedir(), 'Library/Caches/ms-playwright'), join(homedir(), '.cache/ms-playwright')]) {
    if (!existsSync(base)) continue;
    for (const d of readdirSync(base).filter((x) => x.startsWith('chromium_headless_shell')).sort().reverse()) {
      for (const sub of readdirSync(join(base, d))) {
        const exe = join(base, d, sub, 'chrome-headless-shell');
        if (existsSync(exe)) return exe;
      }
    }
  }
  return '';
}

// ---- the boards ----

const items = (n, p = '項目', id = 'i', from = 0) => Array.from({ length: n }, (_, j) => { const i = from + j; return `<Item id="${id}${i}">${p} ${String(i).padStart(2, '0')}</Item>`; }).join('\n');
const boards = {
  list: `<Title>一覧</Title>

<Section title="節">
${items(2)}

ただの段落の行です。

${items(38, '項目', 'i', 2)}
</Section>
`,
  tall: `<Title>高いコード</Title>

${items(3, '前', 'a')}
<Code>
${Array.from({ length: 80 }, (_, i) => `コードの ${i} 行目`).join('\n')}
</Code>
${items(6, '後', 'b')}
`,
  notices: `<Notice id="n1">一つ目のお知らせ</Notice>
<Notice id="n2">二つ目のお知らせ</Notice>
<Title>お知らせのある報告</Title>

<Section title="節">
${items(30)}
</Section>
`,
  rights: `<Title>右端の語</Title>

<Section title="節">
<Ask id="q">Q1. 太字をどこまで細くしますか（見本をブラウザで開いた。写真ではなく、あなたのブラウザが本物の字で描いている）
  <Option key="a">見出しだけ 700 のまま</Option>
  <Option key="d">どちらも 500（推奨）: 本文との差が小さすぎず、見出しとも区別がつくので、全体が落ち着いて読みやすくなる</Option>
</Ask>
<Item id="s" status="レビュー待ちでとても長い状態の語です">二行になる長さの題をここに書いて、右端の状態の語と重ならないことを確かめる行です</Item>
<Item id="w" status="作業中">ふつうの行</Item>
<Item id="u" status="とても長い状態の語で、狭い画面では一行に入りきらない長さです">状態の語が行より長い行</Item>
<Fold title="折りたたみ">
<Item id="k" status="中の状態の語、これも長めです">中の項目で、題が長いときに右端の語と並ぶか下に回るかを確かめる行です</Item>
<Item id="k2">中の短い項目</Item>
</Fold>
</Section>
`,
};

// ---- the server ----

const tmp = mkdtempSync(join(process.env.PROBE_TMP || tmpdir(), 'web-probe-'));
const work = join(tmp, 'work');
// Its own .pitboard: pitboard looks for the nearest one up the tree, and
// the boards must never land in another (the repository's own).
mkdirSync(join(work, '.pitboard'), { recursive: true });
const env = { ...process.env, XDG_STATE_HOME: join(tmp, 'state') };
const bin = join(tmp, 'pitboard');
let server = null;
let chrome = null;
const ids = Object.fromEntries(Object.keys(boards).map((k, i) => [k, `probe${String(i).padStart(3, '0')}`]));
const reportOf = (b) => join(work, '.pitboard', ids[b], 'report.md');

function cleanup() {
  try { if (chrome) chrome.kill(); } catch { /* gone */ }
  try { if (server) server.kill(); } catch { /* gone */ }
  if (!process.env.PROBE_KEEP) rmSync(tmp, { recursive: true, force: true });
  else console.log('web-probe: kept ' + tmp);
}
process.on('exit', cleanup);
process.on('SIGINT', () => process.exit(130));

const chromeExe = findChrome();
if (!chromeExe) die('no chrome-headless-shell (npx playwright install chromium-headless-shell, or set PROBE_CHROME)');
try { execFileSync('go', ['build', '-o', bin, './cmd/pitboard'], { cwd: repo, stdio: 'inherit' }); } catch { die('go build failed'); }
for (const [b, text] of Object.entries(boards)) {
  execFileSync(bin, ['-s', ids[b], 'path'], { cwd: work, env });
  writeFileSync(reportOf(b), text);
  try { execFileSync(bin, ['check', '-s', ids[b]], { cwd: work, env }); } catch (e) { die(`board ${b} does not pass check:\n${e.stdout}${e.stderr}`); }
}
server = spawn(bin, ['-s', ids.list, 'serve', '--foreground', '--port', '0', '--no-open'], { cwd: work, env, stdio: 'ignore' });
let serve = null;
for (let i = 0; i < 100 && !serve; i++) {
  await sleep(100);
  try { const s = JSON.parse(readFileSync(join(env.XDG_STATE_HOME, 'pitboard', 'serve.json'), 'utf8')); if (s.Port) serve = s; } catch { /* not yet */ }
}
if (!serve) die('the server did not start');
for (const b of Object.keys(boards)) execFileSync(bin, ['-s', ids[b], 'serve', '--no-open'], { cwd: work, env });
const urlOf = (b) => `http://127.0.0.1:${serve.Port}/s/${ids[b]}/?t=${serve.Token}`;

// ---- the browser ----

const cdp = 9300 + Math.floor(Math.random() * 600);
chrome = spawn(chromeExe, [`--remote-debugging-port=${cdp}`, `--user-data-dir=${join(tmp, 'chrome')}`, '--no-first-run', 'about:blank'], { stdio: 'ignore' });
let tabs;
for (let i = 0; i < 100 && !tabs; i++) { try { tabs = await (await fetch(`http://127.0.0.1:${cdp}/json`)).json(); } catch { await sleep(100); } }
if (!tabs) die('chrome did not start');
const ws = new WebSocket(tabs.find((t) => t.type === 'page').webSocketDebuggerUrl);
await new Promise((r) => ws.addEventListener('open', r));
let seq = 0;
const waiting = new Map();
ws.addEventListener('message', (m) => { const d = JSON.parse(m.data); if (d.id && waiting.has(d.id)) { waiting.get(d.id)(d); waiting.delete(d.id); } });
const call = (method, params = {}) => new Promise((r) => { const n = ++seq; waiting.set(n, r); ws.send(JSON.stringify({ id: n, method, params })); }).then((d) => d.result || {});
await call('Network.enable');
await call('Network.setCacheDisabled', { cacheDisabled: true });
await call('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-color-scheme', value: 'light' }] });

async function ev(expr) {
  const r = await call('Runtime.evaluate', { expression: `(() => { ${expr} })()`, returnByValue: true });
  if (r.exceptionDetails) throw new Error('page: ' + JSON.stringify(r.exceptionDetails).slice(0, 300));
  return r.result.value;
}
async function size(w, h) { await call('Emulation.setDeviceMetricsOverride', { width: w, height: h, deviceScaleFactor: 1, mobile: false }); await sleep(500); }
async function open(b, w, h) {
  await size(w, h);
  await call('Page.navigate', { url: urlOf(b) });
  for (let i = 0; i < 60; i++) {
    await sleep(100);
    if (await ev(`return !!document.querySelector('.board .row .rowbtn')`).catch(() => false)) break;
  }
  await sleep(500);
}
const codes = { Enter: ['Enter', 13], Escape: ['Escape', 27] };
async function key(k, wait = 250) {
  const [code, vk] = codes[k] || ['Key' + k.toUpperCase(), k.toUpperCase().charCodeAt(0)];
  const text = k === 'Enter' ? '\r' : k.length === 1 ? k : undefined;
  await call('Input.dispatchKeyEvent', { type: 'keyDown', key: k, text, code, windowsVirtualKeyCode: vk });
  await call('Input.dispatchKeyEvent', { type: 'keyUp', key: k, code, windowsVirtualKeyCode: vk });
  await sleep(wait);
}
async function wheel(dy) { await call('Input.dispatchMouseEvent', { type: 'mouseWheel', x: 300, y: 250, deltaX: 0, deltaY: dy }); await sleep(400); }

// state is what the screen shows: the scroll, the view between the band
// and the bar, and the cursor's line (its title; a comment whole).
const STATE = `
  const sc = document.querySelector('.scroller');
  let vt = sc.getBoundingClientRect().top;
  for (const s of ['.banner', '.top']) { const e = document.querySelector(s); if (e && !e.hidden) vt = Math.max(vt, e.getBoundingClientRect().bottom); }
  const vb = document.querySelector('.foot').getBoundingClientRect().top;
  const c = document.querySelector('.cpage:not([hidden]) .row.cur') || document.querySelector('.row.cur > .rowbtn, .line.cur');
  const b = c ? c.getBoundingClientRect() : null;
  return { top: sc.scrollTop, max: sc.scrollHeight - sc.clientHeight, vt, vb, h: vb - vt,
    cur: c ? (c.textContent || '').trim().slice(0, 24) : '', inBand: !!(c && c.closest('.top')),
    ct: b ? b.top : 0, cb: b ? b.bottom : 0 };`;
const state = () => ev(STATE);
async function goTo(text, max = 60) {
  for (let i = 0; i < max; i++) { if ((await state()).cur.includes(text)) return true; await key('j'); }
  return false;
}

// ---- the checks ----

const failures = [];
let checked = 0;
function check(name, ok, detail) {
  checked++;
  if (!ok) { failures.push(`${name}: ${detail}`); console.log(`FAIL ${name}: ${detail}`); }
  else log(`ok   ${name}${detail ? ': ' + detail : ''}`);
}
const tests = {};

tests.column = async () => {
  await open('list', 1280, 700);
  const gut = await ev(`return document.querySelector('.board .row > .rowbtn > .gut').getBoundingClientRect().left`);
  const before = await ev(`const l = document.querySelector('.board .line'); const r = [...document.querySelectorAll('.board .row')][3].querySelector('.title'); return [l.getBoundingClientRect().left, r.getBoundingClientRect().left]`);
  check('column: start', await goTo('ただの段落'), 'never reached the text line');
  const line = await ev(`const l = document.querySelector('.line.cur'); return l ? [l.getBoundingClientRect().left + parseFloat(getComputedStyle(l, '::before').left), l.getBoundingClientRect().left] : null`);
  check('column: > of a text line', line && Math.abs(line[0] - gut) <= 1, `line > at ${line && line[0]}, rows' > at ${gut}`);
  check('column: the text line does not move under the cursor', line && Math.abs(line[1] - before[0]) <= 0.5, `${before[0]} -> ${line && line[1]}`);
  for (let i = 0; i < 3; i++) await key('j');
  const t = await ev(`return document.querySelector('.row.cur > .rowbtn > .title').getBoundingClientRect().left`);
  check('column: a row does not move under the cursor', Math.abs(t - before[1]) <= 0.5, `${before[1]} -> ${t}`);
};

tests.lookahead = async () => {
  await open('list', 1280, 450);
  let s = await state();
  for (let i = 0; i < 50; i++) {
    await key('j');
    s = await state();
    const below = s.vb - s.cb;
    check('lookahead: j', below >= s.h / 4 - 12 || s.top >= s.max - 1, `on "${s.cur}" ${Math.round(below)}px below of ${Math.round(s.h)} (scroll ${s.top}/${s.max})`);
  }
  check('lookahead: j reaches the end', s.top >= s.max - 1 && s.cur.includes('39'), `scroll ${s.top}/${s.max} on "${s.cur}"`);
  for (let i = 0; i < 50; i++) {
    await key('k');
    s = await state();
    const above = s.ct - s.vt;
    check('lookahead: k', above >= s.h / 4 - 12 || s.top <= 1, `on "${s.cur}" ${Math.round(above)}px above of ${Math.round(s.h)} (scroll ${s.top})`);
  }
};

tests.grab = async () => {
  await open('list', 1280, 450);
  for (let i = 0; i < 15; i++) await key('j');
  await wheel(500);
  const a = await state();
  appendFileSync(reportOf('list'), '<Item id="added">足した項目</Item>\n');
  await sleep(1500);
  const b = await state();
  check('grab: a reload keeps the scroll', Math.abs(a.top - b.top) <= 1 && a.cur === b.cur, `${a.top} -> ${b.top}, cursor "${a.cur}" -> "${b.cur}"`);
  writeFileSync(reportOf('list'), boards.list);
  await sleep(800);
};

tests.offscreen = async () => {
  await open('list', 1280, 450);
  for (let i = 0; i < 15; i++) await key('j');
  const was = (await state()).cur;
  await wheel(900);
  let s = await state();
  check('offscreen: set up', s.cb <= s.vt, `cursor at ${s.cb}, view from ${s.vt}`);
  await key('k');
  s = await state();
  check('offscreen: k brings the line back', s.cur === was && s.ct >= s.vt && s.cb <= s.vb, `"${s.cur}" at ${Math.round(s.ct)}..${Math.round(s.cb)} of ${Math.round(s.vt)}..${Math.round(s.vb)}`);
  await wheel(-2000);
  s = await state();
  check('offscreen: set up below', s.ct >= s.vb, `cursor at ${s.ct}, view to ${s.vb}`);
  await key('j');
  s = await state();
  check('offscreen: j brings the line back', s.cur === was && s.ct >= s.vt && s.cb <= s.vb, `"${s.cur}" at ${Math.round(s.ct)}..${Math.round(s.cb)} of ${Math.round(s.vt)}..${Math.round(s.vb)}`);
};

tests.tall = async () => {
  await open('tall', 1280, 450);
  let s = await state();
  let worst = 0, presses = 0;
  for (; presses < 40 && !s.cur.includes('後 01'); presses++) {
    const t = s.top;
    await key('j');
    s = await state();
    worst = Math.max(worst, Math.abs(s.top - t) - s.h / 2);
  }
  check('tall: j reaches past the code', s.cur.includes('後 01'), `cursor "${s.cur}" after ${presses} presses`);
  check('tall: j reads half a view at a time', worst <= 2, `a press scrolled ${Math.round(worst)}px more than half a view`);
  check('tall: j read through it', presses >= 6, `only ${presses} presses`);
  worst = 0; presses = 0;
  for (; presses < 40 && !s.cur.includes('前 02'); presses++) {
    const t = s.top;
    await key('k');
    s = await state();
    worst = Math.max(worst, Math.abs(s.top - t) - s.h / 2);
  }
  check('tall: k reaches back before the code', s.cur.includes('前 02'), `cursor "${s.cur}" after ${presses} presses`);
  check('tall: k reads half a view at a time', worst <= 2, `a press scrolled ${Math.round(worst)}px more than half a view`);
  check('tall: k read through it', presses >= 6, `only ${presses} presses`);
};

tests.notices = async () => {
  await open('notices', 900, 700);
  let s = await state();
  check('notices: set up', s.inBand && s.cur.includes('一つ目'), `cursor "${s.cur}"`);
  await key('j');
  s = await state();
  check('notices: j to the second', s.inBand && s.cur.includes('二つ目'), `cursor "${s.cur}"`);
  await key('k');
  s = await state();
  check('notices: k to the first', s.inBand && s.cur.includes('一つ目'), `cursor "${s.cur}"`);
  await key('j');
  await wheel(300);
  const t = (await state()).top;
  await key('k');
  s = await state();
  check('notices: k moves, scrolled', s.cur.includes('一つ目') && Math.abs(s.top - t) <= 1, `cursor "${s.cur}", scroll ${t} -> ${s.top}`);
};

const RIGHTS = `
  const out = { bad: [], lists: [] };
  for (const l of document.querySelectorAll('.board, .board .kids')) out.lists.push(l.classList.contains('rights-below'));
  for (const r of document.querySelectorAll('.board .row')) {
    const t = r.querySelector(':scope > .rowbtn > .title'), g = r.querySelector(':scope > .rowbtn > .right');
    if (!t || !g || !g.children.length || !g.getClientRects().length) continue;
    const name = (t.textContent || '').slice(0, 8);
    const below = !!r.closest('.rights-below');
    const tr = t.getBoundingClientRect();
    for (const k of g.children) {
      const kr = k.getBoundingClientRect();
      if (kr.left < -0.5 || kr.right > innerWidth + 0.5) out.bad.push(name + ': "' + k.textContent + '" leaves the window (' + Math.round(kr.left) + '..' + Math.round(kr.right) + ')');
      if (!below && kr.left < tr.right - 0.5 && kr.top < tr.bottom && kr.bottom > tr.top) out.bad.push(name + ': "' + k.textContent + '" covers the title by ' + Math.round(tr.right - kr.left) + 'px');
    }
    if (!below) {
      const room = Math.min(24 * parseFloat(getComputedStyle(t).fontSize), 0.6 * r.querySelector(':scope > .rowbtn').clientWidth);
      if (tr.width < room - 1) out.bad.push(name + ': title ' + Math.round(tr.width) + 'px < its room ' + Math.round(room));
    }
  }
  out.ohead = !!document.querySelector('.ohead');
  return out;`;

// openRights opens the rights board at width w with its Fold open (its
// rows are a list of their own) and the cursor back on the Ask.
async function openRights(w) {
  await open('rights', w, 700);
  const ok = await goTo('折りたたみ', 10);
  if (ok) await key('Enter', 350);
  for (let i = 0; i < 10 && !(await state()).cur.includes('Q1'); i++) await key('k');
  const a = await ev(RIGHTS);
  check(`rights ${w}: set up`, ok && a.lists.length === 2, `fold ${ok}, ${a.lists.length} lists`);
  return a;
}

tests.rights = async () => {
  // Answer the Ask (its text goes to the right end).
  await open('rights', 1280, 700);
  await key('j'); await key('k'); await key('d'); await key('d'); await key('Enter');
  check('rights: set up (answered)', (await ev(RIGHTS)).ohead, 'the Ask has no answer at its right end');
  // Where the Fold's rows go from below to beside: around it is where a
  // measure that depends on the current place would flip on every redraw.
  let lo = 360, hi = 1280;
  while (hi - lo > 1) { const m = (lo + hi) >> 1; if ((await openRights(m)).lists[1]) lo = m; else hi = m; }
  log(`rights: the fold's rows go beside from ${hi}px`);
  for (const w of [360, 640, hi - 12, hi - 9, hi - 6, hi - 3, hi - 1, hi, hi + 3, hi + 6, 1280]) {
    const a = await openRights(w);
    for (const b of a.bad) check(`rights ${w}`, false, b);
    log(`rights ${w}: below ${a.lists}`);
    // Full redraws: close and open the Ask (the cursor's line) twice; the
    // Fold's rows stay where they were after each.
    for (let i = 0; i < 4; i++) {
      await key('Enter', 350);
      const b = await ev(RIGHTS);
      check(`rights ${w}: stable across redraws`, b.lists[1] === a.lists[1], `the fold's rows: below ${a.lists[1]} -> ${b.lists[1]} (redraw ${i + 1})`);
      for (const x of b.bad) check(`rights ${w} after a redraw`, false, x);
    }
  }
};

tests.band = async () => {
  const M = `const e = document.querySelector('.top').getBoundingClientRect(); const f = document.querySelector('.cpage:not([hidden]) .crumb') || document.querySelector('.board h1'); return [e.bottom, f ? f.getBoundingClientRect().top : null];`;
  for (const w of [390, 1280]) {
    await open('notices', w, 600);
    const a = await ev(M);
    await key('l', 400);
    const b = await ev(M);
    check(`band ${w}: the band stays`, Math.abs(a[0] - b[0]) <= 0.5, `${a[0]} -> ${b[0]}`);
    check(`band ${w}: the first line stays`, a[1] != null && b[1] != null && Math.abs(a[1] - b[1]) <= 0.5, `${a[1]} -> ${b[1]}`);
  }
};

tests.resize = async () => {
  await open('list', 1280, 700);
  for (let i = 0; i < 40; i++) { const s = await state(); if (s.cb > s.vt + 0.75 * s.h) break; await key('j'); }
  let s = await state();
  check('resize: set up', s.ct >= s.vt && s.cb <= s.vb, `cursor at ${s.ct}..${s.cb}`);
  await size(640, 400);
  await sleep(300);
  s = await state();
  check('resize: the cursor line stays on the screen', s.ct >= s.vt - 1 && s.cb <= s.vb + 1, `"${s.cur}" at ${Math.round(s.ct)}..${Math.round(s.cb)}, view ${Math.round(s.vt)}..${Math.round(s.vb)}`);
};

for (const [name, run] of Object.entries(tests)) {
  if (only.length && !only.includes(name)) continue;
  const n = failures.length;
  try { await run(); } catch (e) { failures.push(`${name}: ${e.message}`); console.log(`FAIL ${name}: ${e.message}`); }
  console.log(`${failures.length === n ? 'ok  ' : 'FAIL'} ${name}`);
}
ws.close();
console.log(`web-probe: ${checked} checks, ${failures.length} failed`);
process.exit(failures.length ? 1 : 0);
