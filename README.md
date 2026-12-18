# pitboard

AI のセッションの横のペインに置く報告の画面。チャットは流れるので、流れては困るもの (いまの状況、あなたが決めること、見てほしいもの) を AI がここに書く。

名前の見立て: レース中のドライバーには話しかけられないので、周回ごとにボードの前を通るときに読ませる。

- 報告は AI だけが書く。あなたは pitboard の上で応える: 問いへの答え (選択肢のキー)、行についてのコメント (`c`)、宛先なしのコメント (`m`)、行を隠す (`x`)、直前の操作を取り消す (`u`)。コメントには画像も貼れる (`ctrl+v`、画像ファイルのパスの貼り付け)。`ctrl+o` でファイルを選ぶと、その絶対パスが入る (macOS)
- 答えやコメントは書いただけでは AI に届かない。まとめて `s` で送る。AI が待っていれば (右上に `AI 待機中`) すぐ届く
- 緑の `●` は AI が読んでほしい行。読んだら `r` で消す
- コメントには状態が付く (未送信 → 送信済 → 既読 → 対応中 / 保留 / 対応済)。書いたら忘れてよい
- ほかのキーは viewer で `?`

AI がトピックを増やしても、人のフォーカスを奪わない。別のボードや AI の端末を表示するのは、自分で選んだときだけ。

Go の標準ライブラリと、macOS のバックグラウンド端末用に [Charm の cvt](https://github.com/charmbracelet/cvt) を使う。

仕様の回帰テスト (ビルドした pitboard を CLI と pty で動かす) は `go test ./e2e` (`go test ./...` にも入る)。

## 端末を開かずに AI を起動する (macOS)

```sh
pitboard spawn --name auth -C ~/project -- codex --no-daemon
pitboard spawn --name docs -- claude
pitboard
```

`spawn` は作業ディレクトリに専用ボードを作って接続し、起動 ID を返す。起動時の依頼文は省略できる。報告がまだなくても、ボードで `m` → 依頼を入力 → Enter → `s` で話し始められる。初回は AI に `pitboard -h` と `pitboard path` の使い方も伝える。起動中や確認画面で送れなかったら、端末を開いて確認してから再送する。

AI には環境変数 `PITBOARD_SESSION` で専用ボードの ID を渡す。`-s` も `link` も要らない。`/clear` しても同じボードを使う。AI が終了しても報告は残り、同じ名前で起動し直すと別のボードができる。

一覧では `j` `k` で選び、Enter で報告、`a` で端末を開く。報告で `q` を押すと一覧へ戻る。起動中の AI だけをテキストで見るなら `pitboard ps` または `pitboard ls`。端末を直接開くには `pitboard attach auth`。

接続には起動 ID、名前、リンク中のボード ID が使える。ID は一意な先頭部分でもよい。操作できる端末は一度に一つ。`ctrl+t` かタブを閉じて切り離す。AI を終了するには AI 自身の終了操作を使う。`pitboard kill auth` はそのプロセスグループを強制終了する。

接続中は最下行に切り離すキーが出る。小さな端末に接続して確認内容が見切れたら、切り離して `pitboard capture --before-resize auth` で直近の縮小前の画面を読める。全桁の起動 ID は名前やボード ID に優先する。

起動元が `NO_COLOR=1` を設定していると、Codex は色を省く。色を使う場合は `env -u NO_COLOR pitboard spawn -- codex --no-daemon` で起動する。

起動・接続にはローカルの Unix socket を使える環境が必要。socket の作成が制限される sandbox からは、許可を得て外で起動する。通常の `radio` と同じく、起動した Codex の sandbox 内からの `link` はファイル経由でも通る。

端末版の報告画面で `T` を押すと、起動中のトピックが並ぶ。一覧は自動で更新され、新しいトピックは末尾に加わる。`j` `k` で選び、`enter` で報告、`a` で端末へ。`esc` で一覧を閉じる。移った先の報告では `ctrl+t` でその AI の端末、`q` で元の報告に戻る。

取りまとめ役の pitwall も一つのトピック。同じように `spawn` で起動して一覧から選べる。自動化の手順は `pitboard help spawn`。`spawn --json` は起動時に `id`、`board` (絶対パス)、`board_id` を返す。`capture --json ID` は端末の大きさや接続先を変えずに、現在の画面を文字で返す。

## 入れる

```sh
go install github.com/qawatake/pitboard/cmd/pitboard@latest
```

AI に使わせるには skill を入れる。skill は「`pitboard -h` を読む」と要点、どの場面でどの話題 (`pitboard help TOPIC`) を読むかだけを書いた薄いもので、AI は入っている版の `-h` から使い方を読む。

```sh
gh skill install qawatake/pitboard pitboard
# または
pitboard --skill > ~/.claude/skills/pitboard/SKILL.md
```

## 開く

AI に「pitboard に報告して」と頼むと、AI が報告を書き始め、開き方を伝えてくる。AI を動かしているディレクトリで、横のペインに開いたままにする。

```sh
pitboard            # 起動中の AI と最寄りの .pitboard/ にあるボードの一覧
pitboard -s ID      # セッションを選ぶ (id は先頭数文字でよい)
```

`spawn` 以外では通常、セッションの id は、AI の道具がそのセッションに付けたもの (Claude Code なら `CLAUDE_CODE_SESSION_ID`、Codex なら `CODEX_THREAD_ID`)。`PITBOARD_SESSION` に入れておくと `-s` の代わりになる。AI を外から起動するときは `claude --session-id <uuid>` で id を先に決め、同じ id でビューアを開いておける。ボードができる前は「まだありません」と出て、できたら切り替わる。

未読と反応待ちの問いを端末に一覧するには `pitboard -s ID unread`。緑の印は `unread`、黄色の問いは `awaiting` と出る。閉じた項目内の `<Look>` には、いまの `report.md` の行範囲と本文の冒頭が付く。一覧は何度でも読める。

ブラウザで見たいときは `pitboard -s ID serve`。サーバーはユーザーに 1 つで、裏で動く。動いていなければ起動し、そのボードを加えて、ボードの URL (`http://127.0.0.1:7482/s/<短い id>/`。鍵は無く、いつも同じ) を 1 行出してブラウザで開き、すぐ戻る (`--no-open` で開かずに URL だけ)。別のセッションや別のプロジェクトで実行すれば、同じサーバーにそのボードが加わる (起動し直さない。開いているタブもそのまま)。`/` は加えたボードの一覧。サーバーは自分では止まらず、`pitboard serve --stop` (かログアウト) まで動く。止めるのは `pitboard serve --stop`、サーバーとボードの一覧は `pitboard serve --status`、ボードを外すのは `pitboard -s ID serve --forget`、端末に付けたまま動かすのは `--foreground` (ctrl+c で止まる)。状態とログは `$XDG_STATE_HOME/pitboard/` (無ければ `~/.local/state/pitboard/`) に置き、加えたボードは次に起動したときも出る (ディレクトリが消えたものは黙って外す)。端末の画面と同じ部品・同じ言葉・同じ決まりで、端末とブラウザを同時に開いてもよい (片方でしたことはもう片方にすぐ出る)。キーは端末と同じで、マウスでも操作できる。127.0.0.1 だけで待ち受け、アドレスが `127.0.0.1` か `localhost` でない要求は断る。ボードを変える操作 (コメント・答えなど) は、サーバー自身のページからのもの (`Origin` がサーバー自身) だけ受けるので、ブラウザで開いているほかのサイトがボードに書き込むことはできない。URL はいつも同じなのでブックマークでき、サーバーが起動し直しても開いていたタブはひとりでにつながり直す (そのときは `serve` は 2 つ目のタブを開かない。`--open` で必ず開く)。ポートは既定で 7482 (電話のキーで「PITB」)、ふさがっていれば 7491 までの次の空き、それも無ければ空いているもの。`--port N` はその番号だけ。

## 届け方

AI を `pitboard radio` の中で起動しておくと、`s` で送ったものがその AI のチャットに人の発言として打ち込まれる (端末の viewer からもブラウザの board からも同じ)。

```sh
pitboard radio -- claude    # 端末で動く AI ならどれでも
pitboard radio -- codex --no-daemon    # Codex は --no-daemon を付ける (戻るときは codex resume --last --no-daemon)
```

- 見た目も操作も AI を直に起動したときと同じ。ボードとの紐づけは AI が `pitboard link` でする (`pitboard -h` に書いてある)
- いつでもすぐ打ち込む。人が入力欄に書きかけていれば、それとつながって一緒に送られる (カーソルの位置に、空白 1 つを空けて入る。人が何か打っていたと分かる時だけ空ける)。人が打った行が `!` (shell) か `/` (コマンド) で始まっていれば打ち込まず、送らなかったことにする (ctrl+u か Enter で空けてからもう一度 `s`)。ダイアログやメニューが開いていて文が入らなければ Enter は押さず、送らなかったことにする (閉じてからもう一度 `s`)
- Codex は `--no-daemon` が要る。付けないと、コマンドが共有の background server の中で走り、radio の中にいることが AI のコマンドに伝わらない。sandbox の中からの `pitboard link` は、radio の socket の隣にファイルを置いて通る (承認は要らない。作りは docs/spec/radio.md)
- いまは macOS だけ

`radio` で動かせない AI には、止まる前に `pitboard wait` を裏で動かしてもらう。`s` で `wait` が終わり、AI が起きる。どちらも無いと `s` で送っても届かない (画面にそう出る。チャットで一言伝えれば読む)。

以前の Claude Code の hook (`pitboard hook ...`) は無くなった。`~/.claude/settings.json` に残っていても何もせずに終わるので、害はないが外してよい。

## 日本語でコメントを書くとき

コメントを置いたあとも IME が日本語のままだと、続けて押す `s` などが変換に取られる。入力ソースを英数に切り替えるコマンドを `PITBOARD_IME_OFF` に置くと、端末の viewer はコメントのエディタが閉じるたびにそれを実行する (詳しくは `pitboard help ime`):

    export PITBOARD_IME_OFF="osascript -e 'tell application \"System Events\" to key code 102'"

macOS の英数キー (key code 102) を押すだけで、何も入れなくてよい。初回は端末アプリにアクセシビリティの許可を求められる (システム設定 > プライバシーとセキュリティ > アクセシビリティ)。切り替えのたびに出る「あ/A」の表示は `defaults write -g TSMLanguageIndicatorEnabled -bool false` で消せる (再ログイン後に効く)。

## 文書

- [仕様](docs/spec/SPEC.md)
- [報告の書き方](docs/spec/SPEC-format.md)
- AI 向けの使い方: `pitboard -h` (毎回読む分) と `pitboard help TOPIC` (format / changes / send / browser / ime。要るときに読む分)
