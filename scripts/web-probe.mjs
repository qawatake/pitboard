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
// It builds pitboard (go build), writes its own boards in a fresh
// directory under .web-probe-tmp/ in the repository (git ignores it;
// $PROBE_TMP to put it elsewhere), and runs its own server there
// (XDG_STATE_HOME in that directory, --port 0, --foreground): it never
// touches another server or your boards. The browser is Playwright's
// headless Chromium (chrome-headless-shell, found under
// ~/Library/Caches/ms-playwright or ~/.cache/ms-playwright; $PROBE_CHROME
// overrides), driven over the DevTools protocol: no playwright package is
// needed; it listens on a port the browser picks. Everything it starts
// (each in a process group of its own) is stopped at the end, on ctrl+c,
// SIGTERM and SIGHUP too; the directory is removed unless $PROBE_KEEP is
// set.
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
//   headnear   a next line whose head is on the screen (a tall code block,
//              its head anywhere in the lower half) is moved onto at once
//   paint      a row's pixels are the same with the cursor on it or off it
//              (2x screen); an opened row's line shows its >, in the rows'
//              column even after a redraw while it was far off the screen
//   oneshot    the look-ahead is shown again when the bar's keys come only
//              for that move, and not after the person scrolled meanwhile
//              (the keys held back by the DevTools protocol)
//   lastend    j on the last line goes on to the page's end when the
//              quarter below it does not reach it (an opened Ask), with no
//              pull-back there
//   footpad    j / k between the last two lines keep the end readable
//   narrow     under 600px a right end taking 40% of the row goes below;
//              beside, an answer's text leaves the title its room
//   notices    k and j move between notices pinned in the band, scrolled or
//              not
//   rights     right-end words never cover a title nor leave the window or,
//              below the title, the row; key, answer and words take one
//              line when the key and the words fit; beside / below stays
//              the same across redraws (360, 640, 900, 1000, 1280, and
//              around where a nested list goes beside)
//   heads      on a "head: body" line drawn as a definition, a comment's
//              word is beside the head's first line when it fits there,
//              else under the body, never over the text, and changes no
//              text's place (paragraphs, lists, in an Item, rows; 1200 and
//              400, resized, the comment added and taken back)
//   comments   comment edges, the retract guard, and following a line and going back
//   band       the band and the first line are at the same height on the
//              report and on the comments page
//   resize     a cursor line on the screen stays on it when the window
//              shrinks
//   still      the cursor changes how a line looks, never where it is: on
//              every line in turn, no row or line moves or changes size
//              (Doors, links in text, look="y", an answered Ask); the bar
//              holds two lines below 900px and one from 900px up
//   barfit     first draw, pending hints, modes and resizing the same page
//   stops      j / k stop at the very lines the terminal's do (nested and
//              numbered list lines, an opened body, a Fold), closed and
//              all opened (go test ./internal/viewer -run TestStopsOf
//              gives the terminal's); $PROBE_STOPS=a.md,b.md compares
//              on those reports too
//   up         [ goes one level up each press (a nested list line to its
//              parent, a list line in a Section to its heading), the bar
//              offers [ 上へ only where there is a line to go up to, and a
//              line in none stays and says so
//   linkclick  a link out in a row's title ([text](myapp://x) or a bare
//              myapp://y) opens its URL on a click, and the row neither
//              opens nor closes; g and its digit open it too; with the
//              cursor on a line of an open Item's contents, g shows the
//              Item's digits and the line's digit opens its URL; a row
//              whose text starts another's plus / shows no digit for it
//              too; on a line nested under a "- " row, g numbers that
//              line's own links
//   digits     on every line the cursor stops at (every kind of part,
//              everything open), g shows the digit of each link of the
//              cursor's row before it, once, and no other digit
//   digitstable the cases of internal/viewer/testdata/digits (the
//              terminal's TestDigitsTable), with nothing open, the
//              top-level Folds open and everything open: the digits g
//              shows, its list, the g N hint and where the line goes
//   topwithin  g g goes to the top only when the second g comes within
//              TopWithin of the first (at it exactly too); a later g
//              leaves, moving nothing; g 先頭 goes from the bar once the
//              time has passed, goto mode kept (the page's clock is
//              given: Date.now set by the probe); a rewrite of the
//              report while g waits leaves goto mode and says so
//   jumplayout goto letters and link digits across resizes, long titles in
//              the bar, and saving identical or changed report contents
//   jumpmarks  g letters the marked lines (space's) with the places, from
//              the top: in the rows' > column on every kind of line (a row,
//              a line of an open Item's Look), in the bar with their
//              titles; a letter goes there as space does (what is around
//              it opened, the line in view, not to the top), and still
//              does after the mark is read meanwhile; past 25 no letter,
//              one "… +N" with those the bar leaves out; g 飛ぶ with only
//              a marked line
//   title      board and index tab titles on navigation and live report changes
//   writes     the page's own writes (an answer, a comment) carry the
//              server's Origin and go through (the server takes a change
//              only with it), at 127.0.0.1 and at localhost

import { titleBoard, checkTitle } from './web-probe-title.mjs';
import { spawn, execFileSync } from 'node:child_process';
import { mkdtempSync, mkdirSync, rmdirSync, writeFileSync, appendFileSync, readFileSync, readdirSync, existsSync, rmSync } from 'node:fs';
import { homedir } from 'node:os';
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
// "head: body" lines, all too long for one line: a head that fills its
// first line at any width, one that does at 400 only, a short one, one
// that wraps after a short first line (a long word goes to the next), and
// one that fills it with right-to-left text (several boxes on a line).
const headLines = (p, sign) => [['長', 'とても長い見出しの語'.repeat(9)], ['中', '広い幅でだけ横に印が収まる長さの見出しの語です'], ['短', '見出し'], ['折', '頭 ' + 'abcdefghij'.repeat(6)], ['混', 'שלום עולם '.repeat(14) + '終わり']]
  .map(([k, head]) => `${sign}**${p}${k} ${head}**: ${'本文がここから続きます。'.repeat(8)}`);
const boards = {
  title: titleBoard,
  list: `<Title>一覧</Title>

<Section title="節">
${items(2)}

ただの段落の行です。

${items(38, '項目', 'i', 2)}
</Section>
`,
  inlinemarks: `<Section title="Section <kbd>Enter</kbd>">
<Item id="m" state="done"><ok>Done</ok>
  <kbd>cmd+2</kbd> <ok>passed</ok> <warn>caution</warn> <bad>failed</bad> <quiet>aside</quiet>

  **Heading <kbd>F2</kbd>**

  1. <bad>broken
    [jump](#missing)
  </bad>
</Item>
</Section>
`,
  tall: `<Title>高いコード</Title>

${items(3, '前', 'a')}
<Code>
${Array.from({ length: 80 }, (_, i) => `コードの ${i} 行目`).join('\n')}
</Code>
${items(6, '後', 'b')}
`,
  headcode: `<Title>下半分のコード</Title>

${items(24, '前', 'a')}
<Code>
${Array.from({ length: 80 }, (_, i) => `コードの ${i} 行目`).join('\n')}
</Code>
${items(3, '後', 'b')}
`,
  body: `<Title>中身</Title>

${items(3)}
<Item id="o">開く項目
  中身の一行目です。

  中身の二行目です。

  中身の三行目です。
</Item>
${items(120, '後', 'b')}
`,
  tail: `<Title>終わりの問い</Title>

${items(20)}
<Ask id="last">最後の問い
${'abdefhinoptv'.split('').map((k) => `  <Option key="${k}">選択肢 ${k}</Option>`).join('\n')}
</Ask>
`,
  bar: `<Title>終わりのバー</Title>

${items(40)}
<Ask id="q1">どちらにしますか
  <Option key="a">一つ目の案</Option>
  <Option key="b">二つ目の案</Option>
</Ask>
`,
  narrow: `<Title>狭い幅</Title>

<Section title="節">
<Ask id="q">短い問い
  <Option key="a">はい</Option>
  <Option key="d">いいえ、これはとても長い選択肢の文で、右端に入りきらないくらいの長さがあります</Option>
</Ask>
<Item id="w">ふつうの行</Item>
</Section>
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
  still: `<Title>動かない行</Title>

段落の文の中の [リンク](myapp://para/place) と、むき出しの myapp://para/bare と https://example.com/a/very/long/path/that/may/wrap/at/the/right/end/of/the/line です。

<Section title="あなたへ">
<Ask id="q" look="y">答えた問い。少し長めの題にして、右端の答えと並ぶか下に回るかを見る
  <Option key="a">一つ目の案で、これも少し長めの文</Option>
  <Option key="b">二つ目の案</Option>
</Ask>
<Ask id="q2">答えていない問い
  <Option key="a">はい</Option>
  <Option key="b">いいえ</Option>
</Ask>
<Item id="y" look="y">> 人の質問への返事で、題がそこそこ長く、狭い画面では二行に折り返すくらいの長さ
  結論の一文。
</Item>
<Item id="w" wait="you">返事待ちの行</Item>
</Section>

<Section title="進行中">
<Item id="t">[アプリで開く](myapp://some/place) と myapp://bare/place と **太字** の題。これも長めにして折り返しを見る
  中身の [リンク](myapp://body/place) と myapp://body/bare
</Item>
<Door id="l1" url="myapp://door/one">外へのリンクの行で、題が長めのもの、狭い画面では入りきらないかもしれない</Door>
<Door id="l2" path="docs/spec/SPEC.md" look="y">ファイルへのリンク</Door>
<Door id="l3" url="https://example.com/x">短いリンク</Door>
<Item id="s" status="作業中">状態のある行</Item>
<Fold title="折りたたみ" look="y">
<Item id="k">中の項目</Item>
<Door id="l4" url="myapp://door/inner">中のリンク</Door>
</Fold>
</Section>
`,
  stops: `<Title>止まる行</Title>

段落の文。

<Code>
${Array.from({ length: 70 }, (_, i) => `画面より高いコードの ${i} 行目`).join('\n')}
</Code>

- 最上位の箇条
  - 入れ子の箇条
    - さらに入れ子
  - 入れ子の二つ目
- 二つ目の最上位
  1. 番号の入れ子

1. 番号の箇条
   - 番号の下の入れ子

<Section title="節">
<Item id="a">項目
  中身の文

  - 中身の箇条
    - 中身の入れ子
</Item>
- 節の中の箇条
  - 節の中の入れ子
<Fold title="畳み">
- 畳みの中の箇条
  - 畳みの中の入れ子
<Item id="b">畳みの中の項目</Item>
</Fold>
<Ask id="q">問い
  <Option key="a">はい</Option>
  <Option key="b">いいえ</Option>
</Ask>
<Door id="d" url="myapp://x">扉</Door>
</Section>
`,
  writes: `<Title>書く</Title>

<Ask id="q">どちらにする
  <Option key="a">甲</Option>
  <Option key="b">乙</Option>
</Ask>
<Item id="w">コメントを書く項目</Item>
`,
  links: `<Title>題の中のリンク</Title>

<Section title="節">
<Item id="a">前の項目</Item>
<Item id="t">[アプリで開く](myapp://some/place) と myapp://bare/place.
  中身
</Item>
<Item id="c" state="doing" look="y">作業 [PR](https://example.com/pr)
  - 一つ目
    - 飛ぶ: myapp://tab/x
</Item>
- see https://example.com/a
- see https://example.com/a/b
- 親 https://example.com/p
  - 下 https://example.com/p/q [j](#t)
</Section>
`,
  // The board of internal/viewer/linknums_test.go (keep the two alike).
  mixed: `<Notice id="n1">お知らせ [N跳](#ask)</Notice>
<Title>題 [T跳](#ask)</Title>

<Section title="節">
段落 [P跳](#it) と https://e.com/para

> 引用 https://e.com/quote

- 行 https://e.com/r1
  - 子 https://e.com/r2 [R跳](#ask)
    - 孫 https://e.com/r3
1. 番号 https://e.com/na
   - 番号の子 https://e.com/nb [Jn](#ask)
<Item id="it">項目 [I1](https://e.com/i1)
  中身の段落 https://e.com/i2

  - 中身の箇条 [I3](#ask)
  1. 中身の番号 https://e.com/i4
</Item>
<Ask id="ask">問い [A1](https://e.com/a1)
  <Option key="a">はい</Option>
  <Option key="b">いいえ</Option>
</Ask>
<Door id="door" url="https://e.com/door">ドア</Door>
<Fold id="fo" title="折り">
  <Item id="fi">中の項目 https://e.com/f1
    中の中身 [F2](#door)
  </Item>
  - 中の行 https://e.com/f3
</Fold>
</Section>
`,
  jumpmarks: `<Notice id="n">お知らせ</Notice>
<Title>題</Title>

<Section title="あなたへ">
<Ask id="q">決める？
<Option key="a">はい</Option>
<Option key="b">いいえ</Option>
</Ask>
<Item id="w" wait="you" status="あなた待ち">待つ</Item>
<Item id="u" look="y">読む</Item>
<Item id="lk">中に Look
<Look>
- 一
- 二
</Look>
</Item>
</Section>

<Fold title="束" look="y">
<Item id="f1">中</Item>
<Fold title="内">
<Ask id="deep">深い？
<Option key="a">はい</Option>
<Option key="b">いいえ</Option>
</Ask>
</Fold>
</Fold>

<Section title="後">
${items(40)}
<Item id="last" look="y">最後の印</Item>
</Section>
`,
  jumplayout: `<Title>飛び先</Title>
<Item id="parent">親
<Look>
- [資料](#dest)
- 次の行
</Look>
</Item>
<Item id="dest">先</Item>
${Array.from({ length: 6 }, (_, i) => `<Item id="m${i}" look="y">${'0123456789'.repeat(4)}${i}</Item>`).join('\n')}
`,
  jumpmany: `<Title>多い</Title>

${Array.from({ length: 20 }, (_, i) => `<Section title="節${i}">\n<Item id="s${i}">項目</Item>\n</Section>`).join('\n\n')}

${Array.from({ length: 10 }, (_, i) => `<Item id="m${i}" look="y">印${i}</Item>`).join('\n')}
`,
  heads: `<Title>頭の語と右端</Title>

<Section title="節">
${headLines('段落', '').join('\n\n')}

${headLines('行', '- ').join('\n')}
<Item id="o">開く項目
${headLines('箇条', '  - ').join('\n')}

${headLines('文', '  ').join('\n\n')}
</Item>
</Section>
`,
  comments: `<Title>Comments</Title>
<Fold title="Closed">
<Item id="target">Destination</Item>
</Fold>`,
  jumpone: `<Title>一つ</Title>

<Item id="u" look="y">読む</Item>
<Item id="z">z</Item>
`,
};
// The board of the digits table (internal/viewer/testdata/digits: the
// terminal's TestDigitsTable checks the same cases), once for each state
// it is checked in (what is open is kept by the board).
const digits = {
  board: readFileSync(join(repo, 'internal/viewer/testdata/digits/board.md'), 'utf8'),
  cases: JSON.parse(readFileSync(join(repo, 'internal/viewer/testdata/digits/cases.json'), 'utf8')).cases,
};
for (const s of ['closed', 'folds', 'open']) boards['digits-' + s] = digits.board;

// ---- the server ----

const tmpRoot = process.env.PROBE_TMP || join(repo, '.web-probe-tmp');
mkdirSync(tmpRoot, { recursive: true });
const tmp = mkdtempSync(join(tmpRoot, 'web-probe-'));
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

// stop kills a child's whole process group (chrome's renderers too).
function stop(child) {
  if (!child || child.exitCode !== null || child.signalCode !== null) return;
  try { process.kill(-child.pid, 'SIGKILL'); } catch { try { child.kill('SIGKILL'); } catch { /* gone */ } }
}
let cleaned = false;
function cleanup() {
  if (cleaned) return;
  cleaned = true;
  stop(chrome);
  stop(server);
  if (process.env.PROBE_KEEP) { console.log('web-probe: kept ' + tmp); return; }
  try { rmSync(tmp, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 }); } catch (e) { console.error('web-probe: could not remove ' + tmp + ': ' + e.message); }
  if (!process.env.PROBE_TMP) { try { rmdirSync(tmpRoot); } catch { /* another run's, or not empty */ } }
}
process.on('exit', cleanup);
for (const [sig, n] of [['SIGINT', 2], ['SIGTERM', 15], ['SIGHUP', 1]]) process.on(sig, () => process.exit(128 + n));

const chromeExe = findChrome();
if (!chromeExe) die('no chrome-headless-shell (npx playwright install chromium-headless-shell, or set PROBE_CHROME)');
try { execFileSync('go', ['build', '-o', bin, './cmd/pitboard'], { cwd: repo, stdio: 'inherit' }); } catch { die('go build failed'); }
for (const [b, text] of Object.entries(boards)) {
  execFileSync(bin, ['-s', ids[b], 'path'], { cwd: work, env });
  writeFileSync(reportOf(b), text);
  try { execFileSync(bin, ['check', '-s', ids[b]], { cwd: work, env }); } catch (e) { die(`board ${b} does not pass check:\n${e.stdout}${e.stderr}`); }
}
server = spawn(bin, ['-s', ids.list, 'serve', '--foreground', '--port', '0', '--no-open'], { cwd: work, env, stdio: 'ignore', detached: true });
let serve = null;
for (let i = 0; i < 100 && !serve; i++) {
  await sleep(100);
  try { const s = JSON.parse(readFileSync(join(env.XDG_STATE_HOME, 'pitboard', 'serve.json'), 'utf8')); if (s.Port) serve = s; } catch { /* not yet */ }
}
if (!serve) die('the server did not start');
for (const b of Object.keys(boards)) execFileSync(bin, ['-s', ids[b], 'serve', '--no-open'], { cwd: work, env });
let host = '127.0.0.1';
const urlOf = (b) => `http://${host}:${serve.Port}/s/${ids[b]}/`;

// ---- the browser ----

const profile = join(tmp, 'chrome');
chrome = spawn(chromeExe, ['--remote-debugging-port=0', `--user-data-dir=${profile}`, '--no-first-run', 'about:blank'], { stdio: 'ignore', detached: true });
let tabs;
for (let i = 0; i < 100 && !tabs; i++) {
  await sleep(100);
  try {
    const cdp = readFileSync(join(profile, 'DevToolsActivePort'), 'utf8').split('\n')[0].trim();
    tabs = await (await fetch(`http://127.0.0.1:${cdp}/json`)).json();
  } catch { /* not yet */ }
}
if (!tabs) die('chrome did not start');
const ws = new WebSocket(tabs.find((t) => t.type === 'page').webSocketDebuggerUrl);
await new Promise((r) => ws.addEventListener('open', r));
let seq = 0;
const waiting = new Map();
const paused = []; // requests held by Fetch (holdHints)
// sent is the page's requests other than GET, with the headers they went
// out with (Origin is put on by the network stack: the extra info).
const sent = new Map();
ws.addEventListener('message', (m) => {
  const d = JSON.parse(m.data);
  if (d.method === 'Network.requestWillBeSent' && d.params.request.method !== 'GET') {
    sent.set(d.params.requestId, { ...(sent.get(d.params.requestId) || {}), method: d.params.request.method, url: d.params.request.url });
  }
  if (d.method === 'Network.requestWillBeSentExtraInfo') sent.set(d.params.requestId, { ...(sent.get(d.params.requestId) || {}), headers: d.params.headers });
  if (d.method === 'Network.responseReceived' && sent.has(d.params.requestId)) sent.get(d.params.requestId).status = d.params.response.status;
  if (d.id && waiting.has(d.id)) { waiting.get(d.id)(d); waiting.delete(d.id); }
  if (d.method === 'Fetch.requestPaused') paused.push(d.params.requestId);
});
const call = (method, params = {}) => new Promise((r) => { const n = ++seq; waiting.set(n, r); ws.send(JSON.stringify({ id: n, method, params })); }).then((d) => d.result || {});
await call('Network.enable');
await call('Network.setCacheDisabled', { cacheDisabled: true });
await call('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-color-scheme', value: 'light' }] });

async function ev(expr) {
  const r = await call('Runtime.evaluate', { expression: `(() => { ${expr} })()`, returnByValue: true });
  if (r.exceptionDetails) throw new Error('page: ' + JSON.stringify(r.exceptionDetails).slice(0, 300));
  return r.result.value;
}
async function size(w, h, dpr = 1) { await call('Emulation.setDeviceMetricsOverride', { width: w, height: h, deviceScaleFactor: dpr, mobile: false }); await sleep(500); }
async function open(b, w, h, dpr = 1) {
  await size(w, h, dpr);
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

async function type(text) { await call('Input.insertText', { text }); await sleep(150); }
// holdHints holds the page's asks for the keys of a line (/api/act) until
// releaseHints: what the page does while the bar waits.
async function holdHints() { await call('Fetch.enable', { patterns: [{ urlPattern: '*/api/act*', requestStage: 'Request' }] }); }
async function releaseHints() {
  await sleep(100);
  while (paused.length) await call('Fetch.continueRequest', { requestId: paused.shift() });
  await call('Fetch.disable');
  await sleep(500);
}
// shot is a screenshot of a part of the page (CSS px), as base64 PNG.
async function shot(x, y, w, h) {
  const r = await call('Page.captureScreenshot', { format: 'png', clip: { x, y, width: w, height: h, scale: 1 } });
  return r.data;
}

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
tests.title = () => checkTitle({ call, ev, sleep, check, reportOf, urlOf });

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

tests.headnear = async () => {
  // A next line whose head is on the screen is gone to at once, even when
  // going there scrolls the page far (a code block taller than the screen),
  // wherever on the screen its head is.
  const CODE = `const c = document.querySelector('.board pre.code'); return c ? c.getBoundingClientRect().top : null`;
  for (const at of [0.55, 0.7, 0.85, 0.95]) {
    await open('headcode', 1280, 700);
    if (!(await goTo('前 23', 30))) { check('headnear: set up', false, 'never reached the last line before the code'); return; }
    const s0 = await state();
    const head = await ev(CODE);
    // Scroll so that the code's head is at that height of the view (the
    // cursor's line stays on the screen).
    await ev(`document.querySelector('.scroller').scrollTop += ${head} - (${s0.vt} + ${at} * ${s0.h})`);
    await sleep(200);
    const s1 = await state();
    const h1 = await ev(CODE);
    log(`headnear ${at}: code head at ${Math.round(h1)}, cursor ${Math.round(s1.ct)}, view ${Math.round(s1.vt)}..${Math.round(s1.vb)}`);
    await key('j');
    const s = await state();
    check(`headnear ${at}: j moves onto it`, s.cur.includes('コードの 0'), `code head at ${Math.round(h1)} of ${Math.round(s1.vt)}..${Math.round(s1.vb)}: cursor "${s.cur.slice(0, 10)}"`);
  }
};

tests.paint = async () => {
  // A row's text is painted at the same pixels with the cursor on it or
  // not (the cursor's row is contained as the others are): rows at
  // fractional heights, on a 2x screen as on the person's.
  await open('body', 1280, 700, 2);
  const T = (i) => `const r = [...document.querySelectorAll('.board > .row')][${i}].querySelector(':scope > .rowbtn > .title').getBoundingClientRect(); return [r.left, r.top, r.width, r.height]`;
  for (const i of [0, 1, 2]) {
    const [x, y, w, h] = await ev(T(i));
    const clip = [Math.floor(x), Math.floor(y) - 2, Math.ceil(w) + 2, Math.ceil(h) + 4];
    const off = await shot(...clip);
    await goTo(`項目 0${i}`, 6);
    const on = await shot(...clip);
    check(`paint: row ${i} is painted alike with the cursor on it`, off === on, `its text moved when the cursor came (y ${y})`);
    await goTo('後 00', 12);
  }
  await open('body', 1280, 700);
  await goTo('開く項目', 10);
  await key('Enter', 400);
  await key('j');
  const L = `const l = document.querySelector('.line.cur'); const g = document.querySelector('.board .row > .rowbtn > .gut'); if (!l || !g) return null; const r = l.getBoundingClientRect(); return [g.getBoundingClientRect().left - 2, r.top, 16, Math.min(r.height, 22)]`;
  const at = await ev(L);
  check('paint: set up', at, 'the cursor is not on a line of the opened row');
  if (!at) return;
  const withMark = await shot(...at);
  await key('j');
  const without = await shot(...at);
  check("paint: the > of a line inside an opened row is painted", withMark !== without, 'the gutter looks the same with the cursor on the line and off it');
  // The page redrawn while that row is far off the screen still puts the
  // line's > in the rows' column (its row is laid out to be measured).
  const COL = `const l = document.querySelector('.line.cur'); const g = document.querySelector('.board .row > .rowbtn > .gut'); return l && g ? [l.getBoundingClientRect().left + parseFloat(getComputedStyle(l, '::before').left), g.getBoundingClientRect().left] : null`;
  await wheel(6000);
  appendFileSync(reportOf('body'), '<Item id="later">後で足した項目</Item>\n');
  await sleep(1500);
  await wheel(-6000);
  await sleep(300);
  const c = await ev(COL);
  check("paint: a line's > stays in the rows' column after a redraw off the screen", c && Math.abs(c[0] - c[1]) <= 1, `line > at ${c && c[0]}, rows' > at ${c && c[1]}`);
  writeFileSync(reportOf('body'), boards.body);
  await sleep(800);
};

tests.oneshot = async () => {
  // The look-ahead is shown again once the bar's keys come, only if the
  // page was not scrolled meanwhile...
  await open('list', 1280, 450);
  for (let i = 0; i < 14; i++) await key('j');
  await holdHints();
  await key('j', 200);
  await wheel(450);
  const a = await state();
  await releaseHints();
  const b = await state();
  check('oneshot: the keys coming after a scroll do not pull the page back', Math.abs(a.top - b.top) <= 1, `${a.top} -> ${b.top}`);
  // ...and only for that move: a later ask (a reload) never does, even when
  // the screen got shorter since.
  await open('list', 1280, 450);
  for (let i = 0; i < 15; i++) await key('j');
  await sleep(500);
  await size(1280, 400);
  await sleep(300);
  const c = await state();
  appendFileSync(reportOf('list'), '<Item id="later">後で足した項目</Item>\n');
  await sleep(1500);
  const d = await state();
  check('oneshot: a reload does not follow the last move again', Math.abs(c.top - d.top) <= 1, `${c.top} -> ${d.top}`);
  writeFileSync(reportOf('list'), boards.list);
  await sleep(800);
};

tests.lastend = async () => {
  // j on the last line, when the quarter below it does not reach the
  // page's end (an opened Ask's options), goes on to the end.
  await open('tail', 1280, 450);
  check('lastend: set up', await goTo('最後の問い', 30), 'no Ask');
  await key('Enter', 400);
  let s = await state();
  check('lastend: set up', s.top < s.max - 20, `already at the end (${s.top}/${s.max})`);
  for (let i = 0; i < 3; i++) await key('j', 400);
  s = await state();
  check('lastend: j reaches the end', s.top >= s.max - 1 && s.cur.includes('最後の問い'), `scroll ${s.top}/${s.max}, cursor "${s.cur}"`);
};

tests.footpad = async () => {
  // At the page's end, j and k between the last two lines (whose keys take
  // different room in the bar) do not move the page.
  await open('bar', 390, 450);
  for (let i = 0; i < 45; i++) await key('j');
  const end = await state();
  check('footpad: last line can be read above the bar', end.cur.includes('どちらに') &&
    end.top >= end.max - 1 && end.cb <= end.vb + .5 && end.ct >= end.vt - .5, JSON.stringify(end));
  for (const k of ['k', 'j']) {
    await holdHints();
    let pending;
    try { await key(k); pending = await state(); } finally { await releaseHints(); }
    for (const s of [pending, await state()]) {
      check(`footpad: ${k} at the end`, Math.abs(s.top - end.top) <= .5 && Math.abs(s.vb - end.vb) <= .5, JSON.stringify(s));
    }
  }
};

tests.narrow = async () => {
  // Under 600px, a right end that takes more than 40% of the row goes
  // below though the title would keep its room beside it.
  await open('narrow', 1280, 700);
  await key('j'); await key('k'); await key('d'); await key('d'); await key('Enter');
  check('narrow: set up (answered)', (await ev(RIGHTS)).ohead, 'the Ask has no answer at its right end');
  await open('narrow', 560, 700);
  const a = await ev(RIGHTS);
  check('narrow 560: the right ends go below', a.lists[0] === true, `below: ${a.lists}`);
  for (const b of a.bad) check('narrow 560', false, b);
  // Beside the title, the answer's text leaves the title its room.
  for (const w of [700, 760, 900, 1000, 1280]) {
    await open('narrow', w, 700);
    const b = await ev(RIGHTS);
    check(`narrow ${w}: set up (beside)`, b.lists[0] === false, `below: ${b.lists}`);
    for (const x of b.bad) check(`narrow ${w}`, false, x);
  }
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
    } else {
      const rb = r.querySelector(':scope > .rowbtn').getBoundingClientRect();
      for (const k of g.children) {
        const kr = k.getBoundingClientRect();
        if (kr.left < tr.left - 0.5 || kr.right > rb.right + 0.5) out.bad.push(name + ': "' + k.textContent + '" leaves the row under the title (' + Math.round(kr.left) + '..' + Math.round(kr.right) + ' of ' + Math.round(tr.left) + '..' + Math.round(rb.right) + ')');
      }
      // The key, the answer and the words on one line when the key and the
      // words fit it (the answer shrinks first).
      const kids = [...g.children];
      const gap = parseFloat(getComputedStyle(g).columnGap) || 0;
      const words = kids.filter((k) => !k.classList.contains('ohead')).reduce((a, k) => a + k.getBoundingClientRect().width, 0) + gap * (kids.length - 1);
      const tops = new Set(kids.map((k) => Math.round(k.getBoundingClientRect().top / 4)));
      if (words <= rb.right - tr.left - 2 && tops.size > 1) out.bad.push(name + ': its right end takes ' + tops.size + ' lines though it fits one');
    }
  }
  out.ohead = !!document.querySelector('.ohead');
  out.words = [...document.querySelectorAll('.board .right')].some((g) => g.children.length >= 2 && !g.querySelector('.ohead'));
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
  check('rights: set up (comment)', await goTo('状態の語が行より', 10), 'no row');
  await key('c', 400); await type('メモ'); await key('Enter', 600);
  check('rights: set up (comment)', (await ev(RIGHTS)).words, 'no right end of several words');
  // Where the Fold's rows go from below to beside: around it is where a
  // measure that depends on the current place would flip on every redraw.
  let lo = 360, hi = 1280;
  while (hi - lo > 1) { const m = (lo + hi) >> 1; if ((await openRights(m)).lists[1]) lo = m; else hi = m; }
  log(`rights: the fold's rows go beside from ${hi}px`);
  for (const w of [360, 640, hi - 12, hi - 9, hi - 6, hi - 3, hi - 1, hi, hi + 3, hi + 6, 900, 1000, 1280]) {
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

// HEADS is every "head: body" line: where its text is (from the line's
// top left), and where its right end is, if any.
const HEADS = `
  const rects = (e) => { const r = document.createRange(); r.selectNodeContents(e); return [...r.getClientRects()]; };
  return [...document.querySelectorAll('.board .hasHead')].map((e) => {
    const line = e.closest('.line, .rowbtn'), lr = line.getBoundingClientRect();
    const hw = rects(e.querySelector('.hw')), hb = rects(e.querySelector('.hb'));
    const box = e.closest('.li') || e.closest('.row') || e;
    const words = [...line.querySelectorAll(':scope > .right > *')].map((k) => k.getBoundingClientRect());
    const out = { name: e.textContent.split(' ')[0], def: e.classList.contains('def'), loose: box.classList.contains('loose'),
      text: JSON.stringify([...hw, ...hb].map((r) => [r.left - lr.left, r.top - lr.top, r.right - lr.left].map(Math.round))), right: null };
    if (words.length) {
      const over = words.some((k) => [...hw, ...hb].some((r) => k.left < r.right - .5 && k.right > r.left + .5 && k.top < r.bottom - 3 && k.bottom > r.top + 3));
      const last = Math.max(...hb.map((r) => r.bottom)), top = Math.min(...words.map((k) => k.top)), bottom = Math.max(...words.map((k) => k.bottom));
      out.right = { over, at: top < hw[0].bottom - 3 ? 'beside' : top >= last - 3 ? 'below' : 'between',
        edge: Math.abs(Math.max(...words.map((k) => k.right)) - lr.right) <= 1, inside: bottom <= lr.bottom + 1 };
    }
    return out;
  });`;

tests.heads = async () => {
  const at = { 1200: { 長: 'below', 中: 'beside', 短: 'beside', 折: 'beside', 混: 'below' }, 400: { 長: 'below', 中: 'below', 短: 'beside', 折: 'beside', 混: 'below' } };
  const plain = {};
  const same = (label, w, hs) => {
    for (const [i, h] of hs.entries()) {
      const p = plain[w][i];
      check(`heads ${label}: ${h.name} keeps its layout`, h.def && h.def === p.def && h.loose === p.loose && h.text === p.text, JSON.stringify([p, h]));
    }
  };
  const marked = async (label, w) => {
    const hs = await ev(HEADS);
    check(`heads ${label}: every line is there`, hs.length === 20, `${hs.length} lines`);
    same(label, w, hs);
    for (const h of hs) {
      const want = at[w][h.name.slice(-1)];
      check(`heads ${label}: ${h.name} has its word ${want}`, h.right && !h.right.over && h.right.at === want && h.right.edge && h.right.inside, JSON.stringify(h.right));
    }
  };
  // What is open is the tab's own: opened again after each load.
  const load = async (w) => {
    await open('heads', w, 900);
    check(`heads ${w}: set up (open)`, await goTo('開く項目', 20), 'no Item');
    await key('Enter', 400);
    await key('g'); await key('g');
  };
  await load(1200);
  plain[1200] = await ev(HEADS);
  check('heads: set up (lines)', plain[1200].length === 20, `${plain[1200].length} lines`);
  await size(400, 900);
  plain[400] = await ev(HEADS);
  await size(1200, 900);
  for (const h of plain[1200]) {
    check(`heads: set up (${h.name})`, await goTo(h.name, 30), 'no line');
    await key('c', 300); await type('メモ'); await key('Enter', 500);
  }
  await marked('1200', 1200);
  await size(400, 900);
  await marked('resized to 400', 400);
  await size(1200, 900);
  await marked('resized back to 1200', 1200);
  await load(400);
  await marked('drawn at 400', 400);
  // One comment taken back, and written again.
  check('heads: set up (long)', await goTo('文長', 60), 'no line');
  const long = async () => (await ev(HEADS)).find((h) => h.name === '文長');
  await key('l', 400);
  check('heads: set up (comments)', await goTo('文長', 40), 'no comment');
  await key('x'); await key('x', 600); await key('l', 400);
  check('heads: taken back', (await long()).right === null, JSON.stringify(await long()));
  same('taken back', 400, await ev(HEADS));
  check('heads: set up (again)', (await state()).cur.includes('文長'), JSON.stringify(await state()));
  await key('c', 300); await type('また'); await key('Enter', 500);
  await marked('written again', 400);
};

tests.comments = async () => {
  const events = Array.from({ length: 16 }, (_, i) => JSON.stringify({
    n: i + 1, op: 'thought', id: i === 15 ? '' : 'target', text: 'Comment ' + (i + 1),
  }));
  writeFileSync(join(work, '.pitboard', ids.comments, 'events.jsonl'), events.join('\n') + '\n');
  await open('comments', 900, 350);
  const origin = (await state()).cur;
  await key('l');
  // Control the keyboard deadline and the age of each cursor placement.
  await ev('window.probeTime = Date.now(); Date.now = () => window.probeTime');
  await key('g');
  await call('Input.dispatchKeyEvent', { type: 'rawKeyDown', key: 'Shift', code: 'ShiftLeft', modifiers: 8 });
  await key('G');
  await call('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Shift', code: 'ShiftLeft' });
  check('comments: g then Shift+g only dismisses goto', (await state()).cur.includes('Comment 16'), (await state()).cur);
  await key('G');
  const bottom = await state();
  check('comments: G aligns the last comment', bottom.cur.includes('Comment 1') && Math.abs(bottom.cb - bottom.vb) <= 1, JSON.stringify(bottom));
  await key('g');
  await ev('window.probeTime += 501');
  await key('g');
  check('comments: late g stays', (await state()).cur === bottom.cur, (await state()).cur);
  await key('g');
  await ev("document.querySelector('.hints [data-act=go]').click()");
  check('comments: goto button opens the folded target', (await state()).cur.includes('Destination'), (await state()).cur);
  await key('g');
  await key('-');
  check('comments: back restores the report cursor', (await state()).cur === origin, (await state()).cur);
  await key('l');
  await key('g');
  await ev('window.probeTime += 500');
  await key('g');
  const top = await state();
  check('comments: gg at deadline aligns the first comment', top.cur.includes('Comment 16') && top.top === 0, JSON.stringify(top));
  await key('o');
  const message = () => ev("return document.querySelector('.status').textContent");
  check('comments: loose comment explains its missing line', (await message()).includes('宛先なし'), await message());
  await key('x');
  check('comments: first x asks for confirmation', (await message()).includes('もう一度押すと取り消します'), await message());
  await key('x');
  check('comments: second x retracts', (await state()).cur.includes('Comment 15'), (await state()).cur);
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

// Measure the rendered key so that the check follows the page's typography.
tests.barfit = async () => {
  async function measure(w, label) {
    const m = await ev(`const bar = document.querySelector('.bar');
      const rect = bar.getBoundingClientRect();
      const toggle = bar.querySelector('.b-comments');
      const key = toggle.getBoundingClientRect();
      const gap = parseFloat(getComputedStyle(bar).rowGap);
      const controls = [...bar.querySelectorAll('.hints > *, .b-comments')].filter(e => e.getClientRects().length);
      const fits = controls.every(e => {
        const r = e.getBoundingClientRect();
        return r.left >= 0 && r.right <= innerWidth + .5 && r.bottom <= rect.bottom + .5 &&
          e.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2));
      });
      return {height: rect.height, expected: innerWidth < 900 ? 2 * key.height + gap : key.height,
        top: document.querySelector('.foot').getBoundingClientRect().top,
        scroll: document.querySelector('.scroller').scrollTop,
        padding: parseFloat(document.querySelector('.app').style.getPropertyValue('--foot-pad')),
        foot: document.querySelector('.foot').offsetHeight,
        toggle: document.elementFromPoint(key.x + key.width / 2, key.y + key.height / 2)?.closest('button') === toggle,
        fits: fits && document.documentElement.scrollWidth <= innerWidth,
        keys: controls.length};`);
    check(`barfit: ${label} (${w}px)`, Math.abs(m.height - m.expected) <= .5 && m.fits && m.toggle, JSON.stringify(m));
    return m;
  }
  for (const w of [320, 390, 640, 899]) {
    await holdHints();
    let first, pending;
    try {
      await open('still', w, 1500);
      first = await measure(w, 'first draw');
      await key('j');
      pending = await measure(w, 'moving before hints arrive');
    } finally { await releaseHints(); }
    const ready = await measure(w, 'hints arrived');
    await key('k');
    const back = await measure(w, 'moving back');
    for (const m of [pending, ready, back]) {
      check(`barfit: reading position (${w}px)`, Math.abs(m.top - first.top) <= .5 && Math.abs(m.scroll - first.scroll) <= .5,
        JSON.stringify([first, m]));
    }
    if (w > 390) continue;
    await key('g'); await measure(w, 'jump list'); await key('Escape');
    await key('m'); await ev('document.activeElement.select()'); await type('入力中'); await measure(w, 'editor');
    check(`barfit: editor text (${w}px)`, await ev("return document.activeElement.value === '入力中'"), 'draft lost');
    await key('Escape');
    await ev("document.querySelector('.b-comments').click()");
    await sleep(200);
    check(`barfit: clicked comments (${w}px)`, await ev("return !document.querySelector('.cpage').hidden"), 'comments closed');
    await measure(w, 'comments');
    await key('l');
  }
  await open('jumpmany', 899, 450);
  await key('j'); await key('g', 700);
  const at899 = await measure(899, 'before resizing');
  for (const w of [900, 1280, 899, 320, 899]) {
    await size(w, 450);
    const m = await measure(w, 'after resizing');
    const s = await state();
    check(`barfit: resize keeps cursor and end padding (${w}px)`,
      s.ct >= s.vt - .5 && s.cb <= s.vb + .5 && m.padding === m.foot, JSON.stringify([s, m]));
    if (w === 320) check('barfit: keys omitted on shrinking', m.keys < at899.keys, JSON.stringify([at899, m]));
    if (w === 899) check('barfit: keys return after resizing', m.keys === at899.keys, JSON.stringify([at899, m]));
  }
};

tests.still = async () => {
  // The cursor changes how a line looks, never where it is: with the
  // cursor on each line in turn, every row and line keeps its place and
  // size (a Door, links and bare URLs in text, look="y" rows, an answered
  // Ask; narrow and wide). The bar keeps its height at both line budgets.
  const RECTS = `const top = document.querySelector('.board').getBoundingClientRect().top; const out = {};
    for (const [i, e] of [...document.querySelectorAll('.board .row, .board .row > .rowbtn > :not(.gut), .board .line')].entries()) {
      const r = e.getBoundingClientRect();
      out[i + ' ' + (e.className || e.tagName).split(' ').filter((c) => c !== 'cur').join(' ') + ' ' + (e.textContent || '').trim().slice(0, 12)] = [r.top - top, r.left, r.width, r.height].map((v) => Math.round(v * 100) / 100);
    }
    return out;`;
  const BAR = `const f = document.querySelector('.foot'); const d = f.querySelector('.dest'); const k = f.querySelector('.hints > .key');
    return { h: f.getBoundingClientRect().height, dest: d && d.getClientRects().length ? d.getBoundingClientRect().height : 0, key: k ? k.getBoundingClientRect().height : 0 };`;
  const chosen = () => ev(`return /●/.test([...document.querySelectorAll('.row.cur .odot')].map((e) => e.textContent).join(''))`);
  for (const w of [390, 640, 899, 900, 1280]) {
    await open('still', w, 2400);
    // The person moves the cursor first (an Ask takes no answer before).
    await key('j'); await key('k');
    check(`still: set up ${w}`, await goTo('答えた問い', 10), 'never reached the Ask');
    // A key just after the cursor came is not taken: again. (The answer
    // stays across the widths: the server keeps it.)
    for (let i = 0; i < 3 && !(await chosen()); i++) await key('a', 600);
    check(`still: set up ${w} (answered)`, await chosen(), 'no option of the Ask is chosen');
    if (await ev(`return document.querySelector('.row.cur').classList.contains('open')`)) await key('Enter', 400);
    await key('g'); await key('g');
    const base = await ev(RECTS);
    const bar0 = await ev(BAR);
    const moved = [], bars = [];
    for (let i = 0; i < 24; i++) {
      await key('j');
      const s = await state();
      const now = await ev(RECTS);
      const bar = await ev(BAR);
      log(w, s.cur, bar);
      for (const [k, v] of Object.entries(base)) {
        const n = now[k];
        if (!n || n.some((x, j) => Math.abs(x - v[j]) > 0.5)) moved.push(`cursor on "${s.cur}": ${k} ${JSON.stringify(v)} -> ${JSON.stringify(n)}`);
      }
      if (Object.keys(now).length !== Object.keys(base).length) moved.push(`cursor on "${s.cur}": ${Object.keys(base).length} -> ${Object.keys(now).length} boxes`);
      if (bar.dest > bar.key + 0.5) bars.push(`cursor on "${s.cur}": the destination is ${bar.dest}px tall, a key ${bar.key}px`);
      if (Math.abs(bar.h - bar0.h) > 0.5) bars.push(`cursor on "${s.cur}": the bar is ${bar.h}px tall, ${bar0.h}px on the title`);
    }
    check(`still: no line moves as the cursor moves (${w}px)`, moved.length === 0, moved.slice(0, 8).join('\n  '));
    check(`still: the bar keeps its height (${w}px)`, bars.length === 0, bars.slice(0, 8).join('\n  '));
  }
};

tests.up = async () => {
  await open('stops', 1280, 900);
  const bar = () => ev(`return [...document.querySelectorAll('.hints [data-act]')].map((b) => b.dataset.act).join(' ')`);
  const status = () => ev(`return document.querySelector('.status').textContent`);
  check('up: reached さらに入れ子', await goTo('さらに入れ子', 120), (await state()).cur);
  check('up: the bar offers [ 上へ on a nested line', (await bar()).split(' ').includes('up'), await bar());
  for (const want of ['入れ子の箇条', '最上位の箇条']) {
    await key('[');
    const cur = (await state()).cur;
    check(`up: [ goes to ${want}`, cur.includes(want) && !cur.includes('さらに'), cur);
  }
  check('up: no [ 上へ on a line in none', !(await bar()).split(' ').includes('up'), await bar());
  await key('[');
  check('up: a line in none stays', (await state()).cur.includes('最上位の箇条'), (await state()).cur);
  check('up: a line in none says so', (await status()).includes('これより上の段はありません'), await status());
  check('up: reached 節の中の入れ子', await goTo('節の中の入れ子', 120), (await state()).cur);
  for (const want of ['節の中の箇条', '節']) {
    await key('[');
    const cur = (await state()).cur;
    check(`up: [ goes to ${want}`, want === '節' ? cur === want : cur.includes(want) && !cur.includes('入れ子'), cur);
  }
};

tests.stops = async () => {
  // j and k stop at the very lines the terminal's do, on the same report
  // (nested "- " lines, numbered ones, an opened body, a Fold): as it is
  // first shown, and with every line that opens opened (a Notice left
  // as it is). The terminal's list comes from the viewer itself
  // (internal/viewer TestStopsOf).
  // $PROBE_STOPS: more reports to compare on (paths, comma-separated).
  const more = (process.env.PROBE_STOPS || '').split(',').filter(Boolean);
  for (const [name, text] of [['stops', boards.stops], ...more.map((f) => [f, readFileSync(f, 'utf8')])]) {
    if (name !== 'stops') {
      // One that does not pass check would leave the page on the last
      // good report (and the terminal draw it anyway): say so instead.
      writeFileSync(reportOf('stops'), text);
      try { execFileSync(bin, ['check', '-s', ids.stops], { cwd: work, env, stdio: 'pipe' }); } catch (e) { check(`stops ${name}: passes check`, false, `${e.stdout}${e.stderr}`); continue; }
      await sleep(800);
    }
    await stopsOn(name);
  }
  writeFileSync(reportOf('stops'), boards.stops);
  await sleep(800);
};

async function stopsOn(name) {
  const out = join(tmp, 'term-stops.txt');
  try {
    execFileSync('go', ['test', './internal/viewer', '-run', '^TestStopsOf$', '-count=1', '-args', '-stops-report', reportOf('stops'), '-stops-out', out], { cwd: repo, stdio: 'pipe' });
  } catch (e) { check(`stops ${name}: the terminal lists its stops`, false, `${e.stdout}${e.stderr}`); return; }
  const [term0, term1] = readFileSync(out, 'utf8').trim().split('\n--\n').map((x) => x.split('\n'));
  const CUR = `const c = document.querySelector('.top .row.cur, .board .row.cur, .board .line.cur'); return c ? (c.dataset.key || c.dataset.nav || '').replaceAll('\\n', '\\\\n') : ''`;
  // walk goes from the first line to the last with j, and says where it
  // stopped; open: enter on each line the bar offers to open (not a
  // notice).
  const walk = async (open) => {
    // gg goes to the report's first line, below the notices: k on up.
    await key('g'); await key('g');
    for (let i = 0, was = ''; i < 6 && (await ev(CUR)) !== was; i++) { was = await ev(CUR); await key('k', 120); }
    const seen = [];
    for (let i = 0, same = 0; i < 800; i++) {
      const k = await ev(CUR);
      // j on a line taller than the view reads on (the cursor stays):
      // the walk ends only when j moves neither the cursor nor the page.
      if (seen.at(-1) === k) {
        const s = await state();
        if (s.top === same || s.top >= s.max - 1) break;
        same = s.top;
        await key('j', 120);
        continue;
      }
      same = -1;
      seen.push(k);
      if (open && await ev(`return !!document.querySelector('.board .row.cur:not(.k-notice)') && [...document.querySelectorAll('.foot .hints > *')].some((x) => /^enter\\s*開く/.test(x.textContent.trim()))`)) await key('Enter', 400);
      await key('j', 120);
    }
    return seen;
  };
  const diff = (a, b) => { const i = a.findIndex((x, j) => x !== b[j]); return i < 0 && a.length === b.length ? '' : `first differs at ${i}: terminal ${JSON.stringify(a.slice(Math.max(i - 1, 0), i + 3))}, browser ${JSON.stringify(b.slice(Math.max(i - 1, 0), i + 3))} (${a.length} vs ${b.length} stops)`; };
  await open('stops', 1280, 900);
  const web0 = await walk(false);
  check(`stops ${name}: as first shown, the browser stops where the terminal does`, !diff(term0, web0), diff(term0, web0));
  await walk(true);
  const web1 = await walk(false);
  check(`stops ${name}: all opened, the browser stops where the terminal does`, !diff(term1, web1), diff(term1, web1));
}

tests.linkclick = async () => {
  await open('links', 1280, 600);
  // openOut clicks an <a> it makes: record where instead of leaving.
  await ev(`window.__opened = []; HTMLAnchorElement.prototype.click = function () { window.__opened.push(this.href); }; return 1`);
  const click = async (sel) => {
    const r = await ev(`const e = document.querySelector(${JSON.stringify(sel)}); if (!e) return null; const b = e.getBoundingClientRect(); return [b.left + b.width / 2, b.top + b.height / 2]`);
    if (!r) return false;
    for (const type of ['mousePressed', 'mouseReleased']) await call('Input.dispatchMouseEvent', { type, x: r[0], y: r[1], button: 'left', clickCount: 1 });
    await sleep(300);
    return true;
  };
  const opened = () => ev(`return window.__opened.slice()`);
  const isOpen = () => ev(`return !!document.querySelector('.row.open .title [data-href]')`);
  check('linkclick: set up', await click('.row .title [data-href="myapp://some/place"]'), 'no span for [text](myapp://…) in the title');
  check('linkclick: [text](url) in a title opens it', JSON.stringify(await opened()) === '["myapp://some/place"]', JSON.stringify(await opened()));
  check('linkclick: the row stays closed', !(await isOpen()), 'the click opened the row');
  check('linkclick: set up (bare)', await click('.row .title [data-href="myapp://bare/place"]'), 'no span for the bare URL in the title');
  check('linkclick: a bare URL in a title opens it', JSON.stringify(await opened()) === '["myapp://some/place","myapp://bare/place"]', JSON.stringify(await opened()));
  check('linkclick: the row stays closed (bare)', !(await isOpen()), 'the click opened the row');
  check('linkclick: set up (cursor)', await goTo('アプリで開く', 5), 'never reached the row');
  await key('g'); await key('2');
  check('linkclick: g 2 opens the bare URL', (await opened()).at(-1) === 'myapp://bare/place', JSON.stringify(await opened()));
  await key('Enter', 350);
  check('linkclick: enter opens the row (the check above sees an open row)', await isOpen(), 'no open row after enter');
  // The cursor on a nested line of an open Item's contents.
  check('linkclick: set up (content line)', await goTo('作業', 10), 'never reached the Item');
  await key('Enter', 350);
  check('linkclick: set up (content line)', await goTo('飛ぶ', 10), 'never reached the content line');
  await key('g');
  const shown = await ev(`return [...document.querySelectorAll('.linknum')].filter((e) => e.getClientRects().length).map((e) => e.textContent + e.nextSibling.textContent)`);
  check('linkclick: g on a content line shows the Item\'s digits', JSON.stringify(shown) === '["1PR","2myapp://tab/x"]', JSON.stringify(shown));
  await key('2');
  check('linkclick: its digit opens the line\'s URL', (await opened()).at(-1) === 'myapp://tab/x', JSON.stringify(await opened()));
  // A row whose text is another's plus "/…" is not that row's line.
  // (the cursor's title is cut at 24 characters: the second "see" row)
  // (the hidden digit sits inside the title's text: match a word alone)
  if (await goTo('see', 10)) await key('j');
  check('linkclick: set up (rows alike)', await ev(`const c = document.querySelector('.row.cur > .rowbtn'); return !!c && c.textContent.includes('example.com/a/b')`), 'never reached the row');
  await key('g');
  const alike = await ev(`return [...document.querySelectorAll('.linknum')].filter((e) => e.getClientRects().length).map((e) => e.textContent + e.nextSibling.textContent)`);
  check('linkclick: only the cursor\'s row shows digits', JSON.stringify(alike) === '["1https://example.com/a/b"]', JSON.stringify(alike));
  await key('Escape');
  // A line nested under a "- " row in a Section: a row of its own, its
  // digits only (SPEC.md 数字の単位).
  check('linkclick: set up (nested line)', await goTo('下', 10), 'never reached the nested line');
  await key('g');
  const nested = await ev(`return [...document.querySelectorAll('.linknum')].filter((e) => e.getClientRects().length).map((e) => e.textContent + e.nextSibling.textContent)`);
  check('linkclick: g on a nested line numbers its own links', JSON.stringify(nested) === '["1https://example.com/p/q","2j"]', JSON.stringify(nested));
  await key('1');
  check('linkclick: 1 opens the nested line\'s URL', (await opened()).at(-1) === 'https://example.com/p/q', JSON.stringify(await opened()));
};

tests.topwithin = async () => {
  await open('list', 1280, 800);
  // The page's clock is the probe's: Date.now returns window.__now.
  await ev(`window.__now = 1e12; Date.now = () => window.__now; return 1`);
  const tick = (ms) => ev(`window.__now += ${ms}; return 1`);
  const mode = () => ev(`return { goto: document.querySelector('.foot .bar').classList.contains('jumps'), top: !!document.querySelector('.foot [data-act="top"]') }`);
  const down = async () => { for (let i = 0; i < 3; i++) await key('j', 120); };
  await ev(`window.__page = null; fetch('api/page').then((r) => r.json()).then((p) => { window.__page = p; }); return 1`);
  for (let i = 0; i < 30 && !(await ev(`return !!window.__page`)); i++) await sleep(100);
  const within = await ev(`return window.__page.TopWithin`);
  check('topwithin: the page is given TopWithin', within === 500, String(within));
  for (const [name, after, top] of [['within', 499, true], ['exactly', 500, true], ['after', 501, false]]) {
    await down();
    const from = (await state()).cur;
    await key('g', 150);
    const m = await mode();
    check(`topwithin ${name}: g waits with g 先頭`, m.goto && m.top, JSON.stringify(m));
    await tick(after);
    await key('g', 250);
    const st = await state();
    const m2 = await mode();
    check(`topwithin ${name}: goto mode left`, !m2.goto, JSON.stringify(m2));
    if (top) check(`topwithin ${name}: g g on the title`, st.cur.includes('一覧') && st.top <= 1, JSON.stringify(st));
    else check(`topwithin ${name}: a late g moves nothing`, st.cur === from, `${st.cur} (was ${from})`);
  }
  // g 先頭 goes from the bar with no key pressed; goto mode is kept, and
  // a g then leaves.
  await down();
  const from = (await state()).cur;
  await key('g', 150);
  await tick(600);
  let m = await mode();
  for (let i = 0; i < 20 && m.top; i++) { await sleep(100); m = await mode(); }
  check('topwithin: g 先頭 gone after the time', m.goto && !m.top, JSON.stringify(m));
  await key('g', 250);
  check('topwithin: g after it leaves', !(await mode()).goto && (await state()).cur === from, JSON.stringify(await state()));
  // g g again at once: the top (A4).
  await key('g', 150);
  await key('g', 250);
  check('topwithin: g g again goes to the top', (await state()).cur.includes('一覧'), (await state()).cur);
  // A rewrite of the report while g waits leaves goto mode and says so;
  // a g within TopWithin of the first then waits anew, not the top (A19).
  await down();
  const at = (await state()).cur;
  await key('g', 150);
  const was = readFileSync(reportOf('list'), 'utf8');
  writeFileSync(reportOf('list'), was.replace('ただの段落の行です。', 'ただの段落の行です (書き換えた)。'));
  const said = () => ev(`return document.querySelector('.foot .status').textContent`);
  for (let i = 0; i < 40 && !(await said()).includes('報告が書き換わりました'); i++) await sleep(100);
  check('topwithin: a rewrite says so', (await said()).includes('報告が書き換わりました'), JSON.stringify(await said()));
  check('topwithin: a rewrite leaves goto mode', !(await mode()).goto, JSON.stringify(await mode()));
  await tick(100);
  await key('g', 250);
  const m3 = await mode();
  check('topwithin: g after the rewrite waits anew', m3.goto && (await state()).cur === at, JSON.stringify([m3, (await state()).cur, at]));
  await key('Escape', 150);
  writeFileSync(reportOf('list'), was);
  // The restore (g already left: nothing is said): wait for the board.
  for (let i = 0; i < 40 && (await ev(`return document.querySelector('.board').textContent.includes('書き換えた')`)); i++) await sleep(100);
  // The letters are a snapshot taken at g: a Section a rewrite removed
  // meanwhile must not be gone to with its letter (the cursor on a line
  // the page no longer has). The rewrite leaves g first, so its letter is
  // only a key again.
  await key('Escape', 150);
  await down();
  await key('g', 150);
  const letter = await ev(`const b = [...document.querySelectorAll('.foot [data-act="jumpTo"]')].find((x) => x.textContent.includes('節')); return b ? b.dataset.key : ''`);
  check('topwithin: set up (the Section has a letter)', !!letter, JSON.stringify(letter));
  writeFileSync(reportOf('list'), '<Title>一覧</Title>\n\n<Item id="z">残った項目</Item>\n');
  for (let i = 0; i < 40 && (await mode()).goto; i++) await sleep(100);
  check('topwithin: the rewrite that removed the Section left g', !(await mode()).goto, JSON.stringify(await mode()));
  if (letter) await key(letter, 300);
  const where = await ev(`const c = document.querySelector('.board .row.cur, .board .line.cur'); return { has: !!c, text: c ? c.textContent.trim().slice(0, 20) : '' }`);
  check('topwithin: the removed Section\'s letter puts the cursor on no missing line', where.has && !(await mode()).goto, JSON.stringify(where));
  writeFileSync(reportOf('list'), was);
  for (let i = 0; i < 40 && !(await ev(`return document.querySelector('.board').textContent.includes('節')`)); i++) await sleep(100);
};

tests.writes = async () => {
  // What the board recorded: its events, one JSON a line.
  const events = () => { try { return readFileSync(join(work, '.pitboard', ids.writes, 'events.jsonl'), 'utf8').trim().split('\n').filter(Boolean).map((l) => JSON.parse(l)); } catch { return []; } };
  for (const h of ['127.0.0.1', 'localhost']) {
    host = h;
    sent.clear();
    const from = events().length;
    await open('writes', 1280, 600);
    // A cursor not yet moved takes no answer: down to the item, back up.
    check(`writes ${h}: set up (item)`, await goTo('コメントを書く', 5), 'never reached the item');
    await key('k');
    check(`writes ${h}: set up (Ask)`, (await state()).cur.includes('どちらにする'), (await state()).cur);
    await key('Enter', 400);
    await key('a', 600);
    await key('j');
    await key('c', 400);
    await type(`${h} からのコメント`);
    await key('Enter', 800);
    const got = events().slice(from);
    log(JSON.stringify(got));
    check(`writes ${h}: the answer is taken`, got.some((e) => e.id === 'q' && JSON.stringify(e).includes('"a"')), JSON.stringify(got));
    check(`writes ${h}: the comment is taken`, got.some((e) => e.op === 'thought' && e.text === `${h} からのコメント`), JSON.stringify(got));
    const posts = [...sent.values()].filter((r) => r.method === 'POST');
    const origin = `http://${h}:${serve.Port}`;
    const of = (r) => r.headers && (r.headers.Origin || r.headers.origin);
    check(`writes ${h}: posts seen`, posts.length >= 2, `${posts.length} posts`);
    const bad = posts.filter((r) => of(r) !== origin || r.status !== 200);
    check(`writes ${h}: every post carries ${origin} and goes through`, bad.length === 0, JSON.stringify(bad.map((r) => [r.url, of(r), r.status])));
    await key('u', 600); // the comment and the answer off again, for the next round
    await key('u', 600);
  }
  host = '127.0.0.1';
};

tests.digits = async () => {
  await open('mixed', 1280, 1400);
  const curKey = `const c = document.querySelector('.notices .cur, .board .cur'); return c ? (c.dataset.key || c.dataset.nav || '') : ''`;
  // Up to the pinned notice, then down through every line, opening what
  // opens.
  for (let i = 0; i < 30; i++) await key('k', 120);
  let last = '';
  for (let i = 0; i < 80; i++) {
    if (await ev(`const c = document.querySelector('.notices .row.cur, .board .row.cur'); return !!c && !c.classList.contains('open') && !!c.querySelector(':scope > .rowbtn .tri.is-closed')`)) await key('Enter', 350);
    await key('j', 150);
    const k = await ev(curKey);
    if (k === last) break;
    last = k;
  }
  await ev(`window.__page = null; fetch('api/page').then((r) => r.json()).then((p) => { window.__page = p; }); return 1`);
  for (let i = 0; i < 30 && !(await ev(`return !!window.__page`)); i++) await sleep(100);
  for (let i = 0; i < 30; i++) await key('k', 120);
  const seen = new Set();
  let stops = 0;
  for (let i = 0; i < 80; i++) {
    const k = await ev(curKey);
    if (seen.has(k)) break;
    seen.add(k);
    stops++;
    await key('g', 300);
    const r = await ev(`
      const find = (ts) => { for (const t of ts || []) { if (t.Key === ${JSON.stringify(k)}) return t; const x = find(t.Body) || find(t.Subs) || find(t.Kids); if (x) return x; } return null; };
      const t = find(window.__page.Notices) || find(window.__page.Things);
      const want = ((t && t.Links) || []).filter((l) => l.Num).map((l) => [String(l.Num), l.Text]);
      const shown = [...document.querySelectorAll('.linknum')].filter((e) => e.getClientRects().length).map((e) => [e.textContent, e.nextSibling ? e.nextSibling.textContent : '']);
      const bad = [];
      if (shown.length !== want.length) bad.push('shown ' + JSON.stringify(shown) + ', want ' + JSON.stringify(want));
      for (const [n, text] of want) {
        const m = shown.filter(([d, after]) => d === n && after.startsWith(text));
        if (m.length !== 1) bad.push(n + text + ' shown ' + m.length + ' times');
      }
      return bad;`);
    for (const b of r) check(`digits ${k}`, false, b);
    await key('Escape', 200);
    await key('j', 150);
  }
  check('digits: walked the board', stops >= 20, `${stops} stops`);
  log(`digits: ${stops} stops: ${[...seen].join(' / ')}`);
};

tests.digitstable = async () => {
  const squash = (x) => (x || '').replace(/[\s\u00a0]+/g, '');
  const curKey = `const c = document.querySelector('.notices .cur, .board .cur'); return c ? (c.dataset.key || c.dataset.nav || '') : ''`;
  for (const st of ['closed', 'folds', 'open']) {
    await open('digits-' + st, 1280, 1400);
    if (st !== 'closed') {
      // Open what opens (folds: the top-level Folds only), top to bottom.
      for (let i = 0; i < 60; i++) await key('k', 80);
      let last = '';
      for (let i = 0; i < 80; i++) {
        const shut = st === 'open'
          ? `const c = document.querySelector('.notices .row.cur, .board .row.cur'); return !!c && !!c.querySelector(':scope > .rowbtn[aria-expanded="false"]')`
          : `const c = document.querySelector('.board .row.cur.k-fold'); return !!c && !c.classList.contains('open') && !c.parentElement.closest('.row')`;
        if (await ev(shut)) await key('Enter', 350);
        await key('j', 120);
        const k = await ev(curKey);
        if (k === last) break;
        last = k;
      }
    }
    await ev(`window.__page = null; fetch('api/page').then((r) => r.json()).then((p) => { window.__page = p; }); return 1`);
    for (let i = 0; i < 30 && !(await ev(`return !!window.__page`)); i++) await sleep(100);
    // The key of each case's line (its text starts with at and a space).
    const keys = await ev(`
      const plain = (t) => t.Kind === 'code' ? (t.Code || []).join(' ') : (t.HeadWord ? t.HeadWord + ': ' : '') + (t.Title || []).map((s) => s.Text).join('');
      const all = [];
      const walk = (ts) => { for (const t of ts || []) { all.push(t); walk(t.Body); walk(t.Subs); walk(t.Kids); } };
      walk(window.__page.Notices); walk(window.__page.Things);
      return ${JSON.stringify(digits.cases.map((c) => c.at))}.map((at) => { const t = all.find((t) => t.Key && (plain(t) === at || plain(t).startsWith(at + ' '))); return t ? t.Key : ''; });`);
    const want = new Map();
    digits.cases.forEach((c, i) => { if ((c.state === st || (c.state === 'both' && st !== 'folds')) && keys[i]) want.set(keys[i], c); });
    digits.cases.forEach((c, i) => { if (!keys[i]) check(`digitstable ${st} ${c.at}`, false, 'no such line'); });
    for (let i = 0; i < 60; i++) await key('k', 80);
    const seen = new Set();
    for (let i = 0; i < 90; i++) {
      await sleep(250); // the bar asks the server for the line's keys
      const k = await ev(curKey);
      if (seen.has(k)) break;
      seen.add(k);
      const c = want.get(k);
      if (c) {
        want.delete(k);
        const name = `digitstable ${st} ${c.at} (${c.rows})`;
        const out = await ev(`
          const foot = document.querySelector('.foot');
          const h = foot.querySelector('[data-act="link"]');
          const d = foot.querySelector('.dest');
          return { hint: h ? h.textContent : '', dest: d ? d.textContent : '' };`);
        check(name + ': hint', squash(out.hint) === c.hint, JSON.stringify(out.hint) + ', want ' + c.hint);
        check(name + ': dest', squash(out.dest).replace(/^https?:\/\//, '') === c.dest, JSON.stringify(out.dest) + ', want ' + c.dest);
        await key('g', 300);
        const g = await ev(`
          const shown = [...document.querySelectorAll('.linknum')].filter((e) => e.getClientRects().length).map((e) => e.textContent + (e.nextSibling ? e.nextSibling.textContent : ''));
          const foot = document.querySelector('.foot');
          const list = [...foot.querySelectorAll('[data-act="follow"]')].map((b) => b.textContent);
          const more = foot.querySelector('.linkmore');
          return { shown, list, more: more ? more.textContent : '' };`);
        const shown = g.shown.map(squash);
        const bad = [];
        if (shown.length !== c.shown.length) bad.push(`shown ${JSON.stringify(shown)}, want ${JSON.stringify(c.shown)}`);
        for (const d of c.shown) if (shown.filter((x) => x.startsWith(d)).length !== 1) bad.push(`${d} shown ${shown.filter((x) => x.startsWith(d)).length} times`);
        check(name + ': digits', !bad.length, bad.join('; '));
        const list = g.list.map(squash);
        check(name + ': list', JSON.stringify(list) === JSON.stringify(c.list), JSON.stringify(list) + ', want ' + JSON.stringify(c.list));
        check(name + ': more', squash(g.more) === (c.more ? '…+' + c.more : ''), JSON.stringify(g.more));
        await key('Escape', 200);
      }
      await key('j', 150);
    }
    for (const [k, c] of want) check(`digitstable ${st} ${c.at}`, false, 'never reached ' + k);
  }
};

tests.inlinemarks = async () => {
  await open('inlinemarks', 390, 700);
  await ev(`document.querySelector('[data-key="m"] > .rowbtn').click(); return true`);
  await sleep(200);
  const result = await ev(`
    const row = document.querySelector('[data-key="m"]');
    const key = row.querySelector('.body kbd');
    const keyStyle = getComputedStyle(key);
    const names = [...row.querySelectorAll('.body .inline-mark')].map(e => {
      const reference = document.createElement('span');
      reference.style.color = 'var(--' + e.classList[1] + ')';
      e.parentElement.append(reference);
      const correct = getComputedStyle(e).color === getComputedStyle(reference).color && getComputedStyle(e).fontWeight === '400';
      reference.remove();
      return correct;
    });
    const inherits = [...document.querySelectorAll('.section kbd,.para.head kbd,.done > .rowbtn .inline-mark')]
      .map(e => getComputedStyle(e).color === getComputedStyle(e.parentElement).color);
    return { key: [key.textContent, keyStyle.fontWeight, keyStyle.whiteSpace, keyStyle.fontFamily,
      keyStyle.borderTopWidth, keyStyle.backgroundColor], names, inherits,
      literal: row.querySelector('.list .lm')?.textContent === '1.' &&
        row.querySelector('.literal-mark')?.textContent.includes('    [jump](#missing)') &&
        getComputedStyle(row.querySelector('.literal-mark')).whiteSpace === 'pre-wrap' && !row.querySelector('.rowlink') };
  `);
  check('inline marks: key element and appearance', result.key[0] === 'cmd+2' && result.key[1] === '700' &&
    result.key[2] === 'nowrap' && result.key[3].includes('monospace') && result.key[4] === '0px' &&
    result.key[5] === 'rgba(0, 0, 0, 0)', JSON.stringify(result.key));
  check('inline marks: body uses all four palette colors at normal weight', result.names.length === 4 && result.names.every(Boolean), JSON.stringify(result.names));
  check('inline marks: headings and done title keep their colors', result.inherits.length === 3 && result.inherits.every(Boolean), JSON.stringify(result.inherits));
  check('inline marks: malformed link stays literal', result.literal, JSON.stringify(result));
};

tests.jumpmarks = async () => {
  await open('jumpmarks', 1280, 700);
  // (all of them: bar.fit leaves some out of a one-line bar)
  const bar = () => ev(`return [...document.querySelectorAll('.foot [data-act="jumpTo"]')].map((b) => b.textContent)`);
  const shownN = () => ev(`return [...document.querySelectorAll('.foot [data-act="jumpTo"]')].filter((b) => !b.hidden).length`);
  const more = () => ev(`const m = document.querySelector('.foot .jmore, .foot .more'); return m ? m.textContent : ''`);
  await key('g');
  const opened = ['aお知らせ', 'bあなたへ', 'c決める？', 'd待つ', 'e読む', 'f一', 'h束', 'i深い？', 'j後', 'k最後の印'];
  const want = ['aお知らせ', 'bあなたへ', 'c決める？', 'd待つ', 'e読む', 'f中に Look', 'h一', 'i束', 'j深い？', 'k後', 'l最後の印'];
  check('jumpmarks: the bar lists the places and the marked lines', JSON.stringify(await bar()) === JSON.stringify(want), JSON.stringify(await bar()));
  // Letters in the rows' > column, a closed line's only in the bar.
  const col = await ev(`
    const g = document.querySelector('.board .row > .rowbtn > .gut').getBoundingClientRect().left;
    const at = (k) => { const e = document.querySelector('[data-key="' + k + '"] > .rowbtn > .gut'); return e ? [e.textContent, e.getBoundingClientRect().left - g] : null; };
    return { q: at('q'), w: at('w'), lk: at('lk'), lkey: document.querySelectorAll('.jumpkey.lkey').length };`);
  check('jumpmarks: a marked row has its letter in the > column', col.q && col.q[0] === 'c' && Math.abs(col.q[1]) <= 1 && col.w && col.w[0] === 'd', JSON.stringify(col));
  check('jumpmarks: the closed Item has a letter; its Look is only in the list', col.lk && col.lk[0] === 'f' && col.lkey === 0, JSON.stringify(col));
  await key('f', 400);
  let st = await state();
  check('jumpmarks: f lands on the closed Item', st.cur.includes('中に Look') && !await ev(`return !!document.querySelector('[data-key="lk"].open')`), JSON.stringify(st));
  await key('g');
  await key('h', 400);
  st = await state();
  check('jumpmarks: h opens the Item and goes to the Look\'s first line', st.cur.includes('一') && await ev(`return !!document.querySelector('[data-key="lk"].open')`), JSON.stringify(st));
  await key('g');
  check('jumpmarks: the open Item only contributes its Look', JSON.stringify(await bar()) === JSON.stringify(opened), JSON.stringify(await bar()));
  const lk = await ev(`
    const g = document.querySelector('.board .row > .rowbtn > .gut').getBoundingClientRect().left;
    const e = document.querySelector('.line > .jumpkey.lkey');
    return e ? [e.textContent, e.getBoundingClientRect().left - g, getComputedStyle(e.parentElement, '::before').content] : null;`);
  check('jumpmarks: a line of text has its letter in the > column, the > gives way', lk && lk[0] === 'f' && Math.abs(lk[1]) <= 1 && lk[2] === 'none', JSON.stringify(lk));
  await key('h', 400);
  await key('Enter', 400);
  await key('g');
  check('jumpmarks: visible closed inner Fold before the Ask', (await bar()).includes('i内') && (await bar()).includes('j深い？'), JSON.stringify(await bar()));
  await key('i', 400);
  st = await state();
  check('jumpmarks: i lands on the closed inner Fold', st.cur.includes('内') && !await ev(`return !!document.querySelector('[data-key="fold:2"].open')`), JSON.stringify(st));
  await key('g');
  await key('j', 400);
  st = await state();
  check('jumpmarks: j opens the inner Fold Folds and goes to the Ask', st.cur.includes('深い') && await ev(`return document.querySelectorAll('[data-key^="fold:"].open').length === 2`), JSON.stringify(st));
  // As space: the line into view, not to the top of the view.
  await key('g');
  await key('k', 600);
  st = await state();
  check('jumpmarks: k goes to the last line, in view (not scrolled to the top)', st.cur.includes('最後の印') && st.ct >= st.vt && st.cb <= st.vb && st.ct > st.vt + st.h / 2, JSON.stringify(st));
  await key('g');
  await key('-', 400);
  check('jumpmarks: g - goes back', (await state()).cur.includes('深い'), JSON.stringify(await state()));
  // The letters stay what they were: read meanwhile (another tab), e
  // still goes to its line.
  await key('g');
  await ev(`window.__read = null; fetch('api/act', { method: 'POST', headers: { 'X-Pitboard-Tab': 'probe-other', 'Content-Type': 'application/json' }, body: JSON.stringify({ Action: 'readall' }) }).then(async (r) => { window.__read = r.status + ' ' + await r.text(); }); return 1`);
  await sleep(1200);
  log('readall', await ev(`return window.__read`));
  const after = await ev(`return document.querySelector('[data-key="u"]').textContent.includes('未読') ? 'marked' : 'read'`);
  check('jumpmarks: set up (read meanwhile)', after === 'read', after);
  check('jumpmarks: the bar keeps its letters', JSON.stringify(await bar()) === JSON.stringify(opened), JSON.stringify(await bar()));
  await key('e', 400);
  check('jumpmarks: a letter whose mark was read goes to its line', (await state()).cur.includes('読む'), JSON.stringify(await state()));

  await open('jumpmany', 1280, 700);
  await key('g');
  let b = await bar();
  check('jumpmarks: 25 letters at most', b.length === 25 && b[24] === 'z印4', JSON.stringify(b));
  const n = await shownN();
  check('jumpmarks: one … +N for the places with no letter and those left out', (await more()) === '… +' + (30 - n), JSON.stringify([n, await more()]));
  await key('Escape');
  await size(390, 700);
  await key('g');
  const nn = await shownN();
  check('jumpmarks: narrow, one … +N with those left out', nn < 25 && (await more()) === '… +' + (30 - nn), JSON.stringify([nn, await more()]));
  await key('z', 400);
  check('jumpmarks: a letter left out of the bar still works', (await state()).cur.includes('印4'), JSON.stringify(await state()));

  await open('jumpone', 1280, 700);
  const hint = await ev(`return [...document.querySelectorAll('.foot .hints > *')].filter((e) => !e.hidden).map((e) => e.textContent).join(' ')`);
  check('jumpmarks: g 飛ぶ with only a marked line', /g\s*飛ぶ/.test(hint), hint);
  await key('g');
  check('jumpmarks: its list', JSON.stringify(await bar()) === '["a読む"]', JSON.stringify(await bar()));
};

tests.jumplayout = async () => {
  await open('jumplayout', 1280, 700);
  await key('g');
  await key('b'); // Open the parent and land on the first Look line.
  await key('g');
  const letters = () => ev(`return [...document.querySelectorAll('.foot [data-act="jumpTo"]')].map(b => b.textContent)`);
  const initial = await letters();
  const seen = [];
  for (const w of [860, 700, 390, 1280]) {
    await size(w, 700);
    const m = await ev(`
      const line = document.querySelector('.line.cur');
      const letter = line.querySelector(':scope > .lkey');
      const digit = line.querySelector('.linknum');
      const gutter = document.querySelector('.board .rowbtn > .gut').getBoundingClientRect();
      const a = letter.getBoundingClientRect(), d = digit.getBoundingClientRect();
      const titles = [...document.querySelectorAll('.foot [data-act="jumpTo"]:not([hidden]) .jtitle')].filter(e => e.textContent.startsWith('012'));
      const widths = titles.map(e => e.getBoundingClientRect().width);
      // The fixture uses digits, so six cells are six zero glyphs in this font.
      const ctx = document.createElement('canvas').getContext('2d');
      ctx.font = getComputedStyle(titles[0]).font;
      return { letter: letter.textContent, digit: digit.textContent, x: a.left - gutter.left, body: line.getBoundingClientRect().left - gutter.left,
        separate: a.width > 0 && d.width > 0 && a.right <= d.left && a.top < d.bottom && a.bottom > d.top,
        widths, six: ctx.measureText('000000').width };`);
    check('jumplayout: nested letter and link digit at ' + w, m.letter === 'a' && m.digit === '1' && Math.abs(m.x) <= 1 && m.separate, JSON.stringify(m));
    check('jumplayout: resize keeps letters at ' + w, JSON.stringify(await letters()) === JSON.stringify(initial), JSON.stringify(initial));
    check('jumplayout: long titles fit equally with at least six cells at ' + w, m.widths.every(x => Math.abs(x - m.widths[0]) < 1 && x + 0.1 >= m.six), JSON.stringify(m));
    seen.push(m);
  }
  check('jumplayout: the gutter changed on resize', Math.abs(seen[0].body - seen[2].body) > 1, JSON.stringify(seen.map(m => m.body)));
  check('jumplayout: titles shrink in steps before dropping places', seen[0].widths.length === 6 && seen[1].widths.length === 6 && seen[2].widths.length < 6 && seen[0].widths[0] > seen[1].widths[0] && seen[1].widths[0] > seen[2].widths[0], JSON.stringify(seen.map(m => m.widths)));
  writeFileSync(reportOf('jumplayout'), boards.jumplayout);
  await sleep(1600);
  check('jumplayout: identical save keeps letters', JSON.stringify(await letters()) === JSON.stringify(initial), JSON.stringify(await letters()));
  writeFileSync(reportOf('jumplayout'), boards.jumplayout.replace('飛び先', '書き換えた題'));
  await sleep(1600);
  check('jumplayout: changed save closes the list with a message', !(await letters()).length && await ev(`return document.querySelector('.foot').textContent.includes('報告が書き換わりました')`), JSON.stringify(await state()));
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
