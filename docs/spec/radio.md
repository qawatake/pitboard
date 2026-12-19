# pitboard radio の作り

## 切り離した端末の画面

裏で動く間も radio が PTY の出力を読み、端末への問い合わせに答える。接続時には現在の画面とカーソルを渡す。過去のベルやタイトル変更を再実行しない。画面の保持は Charm の cvt v1.0.0 に任せる。起動元の端末につながっている通常の radio は従来通りバイト列を中継する。

macOS で 120 桁 40 行の PTY に起動して調べた。Claude Code 2.1.346 は同じ大きさで SIGWINCH を送っても 1 秒間出力がなく、Codex 0.177.4 はサイズ変更でカーソル位置を問い合わせた。そこで再描画だけには頼らないことにした。cvt に出力を渡し、応答を PTY に戻した状態で Codex の初期画面と Claude Code の信頼確認画面を別の同サイズの端末に復元し、表示テキストの一致を確かめた。実際の依頼の送信や承認はこの試験の範囲外。

`pitboard radio -- COMMAND` は AI (COMMAND) を自分の持つ疑似端末で動かし、人がボードで送ったものを AI の入力欄に打ち込む。人から見た振る舞い (知らせの言葉、打ち込む文) は SPEC.md の「送る」。ここには、radio・AI・ボード・viewer の間で何が流れるかと、その守りを書く。

## 起動時のボード (macOS)

`spawn` のたびに radio が子の作業ディレクトリの `.pitboard/` に新しいボードを作る。親ディレクトリのボードを継ぐと子の sandbox から報告を書けない場合がある。起動 ID、ボード ID、AI の会話 ID は独立している。子には `PITBOARD_SESSION` と `PITBOARD_RADIO` を渡し、親の会話 ID は消す。`spawn --json` は起動時から `board` と `board_id` を返す。

送信先は起動時に固定し、別のボードへの link は拒否する。子の起動に失敗したら作成したボードを片付ける。起動後は切断や会話の初期化でボードを替えず、終了後も報告を残す。同名で起動しても以前の依頼は渡さない。

人が初めてボードから送信するときにだけ、報告先を `pitboard path` で取得する案内を添える。Codex と Claude では起動直後の端末のエコーを誤認しないよう、ブラケットペーストの有効化も確認する。入力が拒否されたら未送信のままにし、再送時にも初回の案内を付ける。

## トピックの選択 (macOS)

端末への接続時とサイズ変更時に全体を描き、以後は変化した行だけを同期出力 (DEC mode 2026) でまとめて描く。ウィンドウタイトルとアイコンの変更 (OSC 0/1/2) は仮想端末に渡す前に取り除く。タイトル中の「✳」などに含まれる UTF-8 の一部を終端と誤認して、残りの文字が入力欄に現れるのを防ぐ。

接続中は端末の最下行に「Ctrl+T  切り離す」を出す。狭ければキーだけ、6 桁未満または 1 行なら省略する。案内を出すときは AI に渡す行数を 1 行減らし、AI の入力欄と案内が重ならないようにする。案内は接続する側が描くので capture には入らない。

ID を指定せず端末版を起動すると、起動中のトピックと最寄りの `.pitboard/` に保存したボードが一覧になる。起動中のトピックに紐づく報告はその行から開けるので、保存したボードの行には出さない。端末から切り離すと接続前の画面に戻り、一覧から開いた報告の `q` は一覧に戻る。起動中の AI が終了しても保存した報告は選べる。

取りまとめ役も含め、`spawn` した各 radio を対等に扱う。端末版の報告で `T` を押すと、起動中の一覧になる。名前・起動 ID・作業場所と、リンク済みのボードの判断待ち・未読を表示する。起動中のプロセスと作業の完了は別々に扱う。

一覧を開いている間は約 1 秒ごとに裏で更新する。新しいトピックは末尾に加え、終了したものは除く。選択は起動 ID で保つ。選んでいたトピックが終了したら選択を外し、`j` `k` で選び直すまで `enter` や `a` を受け付けない。更新で画面や入力先を切り替えない。

旧版の radio でリンク待ちの間も `a` で端末を開けることを表示する。初回の確認などを端末で済ませて AI が報告を結び付けたら、一覧の並びや選択を保ったままその行を自動更新する。

`j` `k` で選び、`a` でその端末、`enter` でそのボードに移る。`ctrl+t` は報告からその端末に直接接続する。`ctrl+t` で切り離すと接続前の画面に戻る。移動先の報告で `q` は元のボードに戻る。`esc` は検索の解除・回答の取り消しが優先で、どちらもなければ戻る。戻ったときにカーソル・スクロール・開閉・下書き・取り消し履歴を引き継ぐ。ボードが更新されていたら通常の再読み込みの決まりを適用する。

## 登場するもの

- **radio**: `pitboard radio`。AI を子として起こし、Unix socket (`$TMPDIR/pitboard-radio-<uid>/<pid>.sock`) で頼みを受ける。socket の場所は AI に `$PITBOARD_RADIO` で渡す
- **前景の radio の link**: AI が `pitboard -s ID link` で「このボードは自分のもの」と radio に名乗る。radio は最後に link されたボードを 1 つ覚える (`/clear` や新しいセッションで別のボードに移ったら、古いボードへの送信には「別のボードに移った」と返す)。ボードの dir に `radio` ファイル (socket の場所) を書く
- **deliver**: viewer (端末・ブラウザ) が `radio` ファイルから socket を見つけ、`deliver <dir>` を頼む。socket が運ぶのはボードの dir だけで、打ち込む文は radio がボードから組み立てる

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
