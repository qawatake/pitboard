# pitboard radio の作り

`pitboard radio -- COMMAND` は AI (COMMAND) を自分の持つ疑似端末で動かし、人がボードで送ったものを AI の入力欄に打ち込む。人から見た振る舞い (知らせの言葉、打ち込む文) は SPEC.md の「送る」。ここには、radio・AI・ボード・viewer の間で何が流れるかと、その守りを書く。

## 登場するもの

- **radio**: `pitboard radio`。AI を子として起こし、Unix socket (`$TMPDIR/pitboard-radio-<uid>/<pid>.sock`) で頼みを受ける。socket の場所は AI に `$PITBOARD_RADIO` で渡す
- **link**: AI が `pitboard -s ID link` で「このボードは自分のもの」と radio に名乗る。radio は最後に link されたボードを 1 つ覚える (`/clear` や新しいセッションで別のボードに移ったら、古いボードへの送信には「別のボードに移った」と返す)。ボードの dir に `radio` ファイル (socket の場所) を書く
- **deliver**: viewer (端末・ブラウザ) が `radio` ファイルから socket を見つけ、`deliver <dir>` を頼む。socket が運ぶのはボードの dir だけで、打ち込む文は radio がボードから組み立てる

## 起動時にボードを決める場合

`pitboard radio --new-board ID -- COMMAND` は、AI の会話 id と独立した新しいボードを、起動したディレクトリの `.pitboard/ID` に作る。通常の `-s ID` で既存のボードが見つかるときは断る。起動前に socket (`<pid>.new.sock`) を記録し、子に `PITBOARD_SESSION=ID` を渡す。この radio は別のボードへの link を断る。AI が終了してもボードは残る。

同じ場所の `pitboard -s ID` は、先に開いてもボードの作成を検知する。socket があり、初回の送信も報告もまだなら「あなたの番」と依頼の書き方を示す。起動中の端末によるエコーを AI の入力と取り違えないよう、bracketed paste が有効になるまでは打ち込まず未送信のままにする。最初に届く文にだけ、報告先を調べる方法を添える。

## 守り

- **link できるのは radio が起こした AI だけ**: 頼んだプロセスの親をたどって radio の子 (AI) に着くか、同じ session・端末にいるか。外のシェルからの link は断る (`only the AI this radio runs can link a board`)
- **AI が起こした別の agent の link は断る**: 親をたどる途中に agent (`claude` `codex`) が 2 つあれば、AI が自分のシェルから起こした agent (`claude -p` など) なので、そのボードは AI のものではない。ただし、agent の node のスクリプトが同じ名前の native の agent をそのまま起こしているのは 1 つと数える (npm 版の `codex` は node の `codex` が native の `codex` を起こす)。native の agent が別の agent を直に起こしたとき (`codex exec`) や、間にシェルが入るときは 2 つ
- **deliver できるのは AI の外だけ**: AI が自分の発言を人の発言として打ち込ませないよう、AI の中から (と、たどれないものから) の deliver は断る
- **打ち込むのは link されたボードに人が送ったものだけ**

## Claude Code: socket で link する

```mermaid
sequenceDiagram
    actor P as 人
    participant R as pitboard radio
    participant AI as Claude Code
    participant L as pitboard link<br/>(AI のシェル)
    participant B as board の dir<br/>(.pitboard/ID)
    participant V as viewer

    P->>R: pitboard radio -- claude
    R->>R: socket を開く
    R->>AI: 起こす (env: PITBOARD_RADIO=sock)
    AI->>L: pitboard -s ID link (env を継ぐ)
    L->>R: link <dir> (socket)
    R->>R: 相手 (LOCAL_PEERPID) が自分の AI の子孫か確かめる → board = dir
    R-->>L: ok
    L->>B: radio ファイルに sock を書く
    P->>V: 答える・書く → s で送る
    V->>B: radio ファイルを読む
    V->>R: deliver <dir> (socket)
    R->>B: 送られた分を読む
    R->>AI: [board] … を入力欄に打ち込み Enter
    R->>B: send を記録
```

## Codex: sandbox の中からファイルで link する

Codex (0.175 で確かめた) では、そのままでは link が通らない。

- **共有の daemon**: Codex の TUI はふつう、コマンドを共有の background server (daemon) の中で走らせる。daemon の環境は daemon を起こしたときのもので、`$PITBOARD_RADIO` が来ない。daemon の下のコマンドは radio の子孫でもない。`codex --no-daemon` なら、コマンドは Codex 本体の子として走り、env も届く
- **sandbox**: workspace-write の sandbox は、radio の socket への接続を止める (`connect: operation not permitted`)。一方で `$TMPDIR` への書き込みは許す

そこで、link だけは socket の隣の置き場 (`<sock>.link/`) にファイルを置いて頼む。radio が起動時に作り (0700)、終わるときに消す。

```mermaid
sequenceDiagram
    actor P as 人
    participant R as pitboard radio
    participant AI as Codex (--no-daemon)
    participant L as pitboard link<br/>(sandbox の中)
    participant Q as 頼みの置き場<br/>(<sock>.link/)
    participant B as board の dir<br/>(.pitboard/ID)
    participant V as viewer

    P->>R: pitboard radio -- codex --no-daemon
    R->>R: socket を開き、頼みの置き場を作って見張る
    R->>AI: 起こす (env: PITBOARD_RADIO=sock)
    AI->>L: pitboard -s ID link (env が届く)
    L--xR: socket への接続は sandbox が止める (EPERM)
    L->>Q: <pid>-<時刻>.req に「link <dir>」と自分の pid を書く
    R->>Q: 読んで消す
    R->>R: ボードが別の生きた radio に結ばれていないか、pid が<br/>そのボードの pitboard link で、自分の AI の子孫か確かめる → board = dir
    R->>Q: <pid>-<時刻>.reply に返事を書く (ok / 断り)
    L->>Q: 返事を読み、消す
    L->>B: radio ファイルに sock を書く
    P->>V: 答える・書く → s で送る
    V->>B: radio ファイルを読む
    V->>R: deliver <dir> (socket。viewer は sandbox の外)
    R->>AI: [board] … を入力欄に打ち込み Enter
    R->>B: send を記録
```

- `link` は socket への接続が EPERM・EACCES で止められたときだけファイルに回る。radio がいない (ENOENT・ECONNREFUSED) ときは回らない。置き場が無い (古い radio) ときは、新しい pitboard で radio を起こし直すよう言う
- 置き場で受けるのは `link` だけ。`deliver` は AI の外から socket で来るので、ファイルでは受けない
- 返事は 5 秒待つ (socket と同じ)。radio は 50ms ごとに置き場を見る
- ボードが別の radio に結ばれていないかの確かめ (`radio` ファイルの socket が生きているか) も、sandbox の中では接続できず分からない。そのときは link が確かめず、置き場で頼みを受けた radio (sandbox の外) が確かめる。socket のファイルがあるかで見ないのは、`kill -9` で終わった radio はファイルを残すため
- **守りの差**: socket では相手の pid をカーネルが教える (`LOCAL_PEERPID`)。ファイルでは pid は自己申告なので、radio は「その pid が `pitboard … link` を動かしていて、`-s` があれば頼まれたボードのもので、自分の AI の子孫か」を確かめる。`-s` を見るのは、AI が起こした別の agent が、AI の link が待っている間にその pid を名乗って自分のボードを link させるのを防ぐため (`$PITBOARD_SESSION` で `-s` を省いた link は見られない)。それでも、同じ uid で sandbox の外にいるプロセスは、本物の link が待っている間に同じ pid を名乗れる。ただ、そういうプロセスは今でもボードの `events.jsonl` を書いて viewer の外から deliver を頼めるので、守れる範囲は socket のときと実質変わらない
- **id**: AI のツールがくれる id (`$CODEX_THREAD_ID`) のまま。`codex resume --last --no-daemon` で同じ会話に戻ったら、同じボードを link し直す

## 打ち込み: Claude Code と Codex の違い

打ち込み (`typeIn`) は、貼り付け、AI が入力欄に出したのを見てから Enter、の順。AI ごとに違う所だけ合わせる。

| | Claude Code | Codex |
|---|---|---|
| 長い貼り付けの見え方 | `[Pasted text #1 +12 lines]` | `[Pasted Content 1483 chars]` |
| Esc Esc | 入力欄を空にする | 前の発言に戻る。入力欄はそのまま |
| ctrl+c | 入力欄を空にする | 入力欄を空にする |
| 作業中の Enter | 次の発言として待たせる | 作業中の指示に足す |
| ダイアログ・メニュー中 | 文を出さない → Enter を押さない | 同じ |

どの AI かは radio が起こすコマンド (`argv` の先頭、または `npx` などが起こすもの) の名前で見る。

## 選ばなかった道

- **radio が起動時に自分で link する** (`pitboard -s ID radio -- codex …`): daemon の下でも動くが、id が最初の指示にしか無く、compact や resume のあとに AI が別のボードを作ると届かない。`--no-daemon` が使えなくなったときの逃げ道として残す
- **承認で sandbox の外に出す**: Codex の設定で `pitboard … link` だけ外で許す。マシンごとの設定に頼る
- **hook で thread id を知らせる**: #41 で hook を捨てた向きと逆
- **rollout ファイル (`~/.codex/sessions`) から推測する**: 同じ cwd に複数いると外れる
- **sandbox に socket を許す**: 広すぎる
