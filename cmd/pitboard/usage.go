package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/report"
)

// usage is pitboard -h: what every session needs, read in full. What is
// needed only now and then is a topic of 'pitboard help TOPIC', listed at
// its end. The keys an Option cannot use come from report.ViewerKeys and the
// lines about typed sends from board.TypedHead and board.DeliveredNote, so
// they never disagree.
var usage = fill(usageText) + "\n" + topicList()

// helpTopic is one part of the manual read only when it is needed.
type helpTopic struct {
	name    string
	summary string // one line: when to read it
	text    string
}

var topics = []helpTopic{
	{"format", "every part and attribute, colors, ids, text rules; read when check reports a problem", formatText},
	{"changes", "every line 'changes' prints (retract, edit, \"→ now:\"), \"AI の番\"; read when one arrives", changesText},
	{"rows", "show, set, new, ask, rm in full: every flag, the marks they put, where a row goes; read when you first change or read a row with them", rowsText},
	{"send", "pitboard radio and wait in detail; read when a send does not reach you or the person asks how it does", sendText},
	{"browser", "pitboard serve, and files (a picture, Markdown, HTML) to show the person by URL; read when the person would rather see the board in a browser, or before you show them a file", browserText},
	{"ime", "PITBOARD_IME_OFF; read when the person's input method composes the viewer's keys after a comment", imeText},
}

var filler = strings.NewReplacer("{viewerKeys}", report.ViewerKeyList(),
	"{typedHead}", board.TypedHead, "{deliveredNote}", board.DeliveredNote)

func fill(s string) string { return filler.Replace(s) }

// topicList is the end of -h and what 'pitboard help' prints.
func topicList() string {
	var b strings.Builder
	b.WriteString("Topics (pitboard help TOPIC):\n")
	for _, t := range topics {
		fmt.Fprintf(&b, "  %-9s %s\n", t.name, t.summary)
	}
	return b.String()
}

// runHelp is 'pitboard help [TOPIC]'.
func runHelp(args []string, out io.Writer) error {
	switch len(args) {
	case 0:
		fmt.Fprint(out, topicList())
		return nil
	case 1:
		for _, t := range topics {
			if t.name == args[0] {
				fmt.Fprint(out, fill(t.text))
				return nil
			}
		}
	}
	names := make([]string, len(topics))
	for i, t := range topics {
		names[i] = t.name
	}
	return fmt.Errorf("no help topic %q (topics: %s)", strings.Join(args, " "), strings.Join(names, " "))
}

const usageText = `pitboard - a board beside an AI session: the AI reports, the person answers

Contents: Usage, Starting, Writing report.md, A layout to start from,
Manners, Reading 'changes', Thoughts, Send, Topics (read with
'pitboard help TOPIC' when the situation named there comes up).

Usage:
  pitboard [-s SESSION] [view]     the viewer (without -s: the latest session; -s may follow the command)
  pitboard [-s SESSION] serve      the same board in a browser (pitboard help browser)
  pitboard -s SESSION path         print the path of the session's report.md
  pitboard -s SESSION check        check report.md; prints problems with line numbers, exit 1 if any
  pitboard -s SESSION changes      print what the person has sent since the last call, one per line
  pitboard -s SESSION settle N [--doing|--hold|--done] TEXT
                                   set thought N's state and what you did with it
                                   (several: --STATE N TEXT --STATE N TEXT ...)
  pitboard -s SESSION show [ID|SECTION]
                                   the board one row a line (id [state] title; ● unread,
                                   ? awaiting), or one row or Section as written
  pitboard -s SESSION set ID [TITLE] [NAME=VALUE ...] [--add LINE] [--in SECTION | --before ID | --after ID]
                                   change one row; also new ID TITLE ..., ask ID QUESTION
                                   a=OPTION b=OPTION ..., rm ID... (pitboard help rows)
  pitboard -s SESSION unread       list the board's unread marks and Asks awaiting a response
  pitboard -s SESSION open         list the thoughts still --doing or --hold (nothing if none)
  pitboard -s SESSION wait [--timeout DURATION]
                                   wait for the person's send, then print what 'changes' prints
  pitboard hook nudge              the AI's Stop hook: inside a radio, hold it back once when it
                                   got comments and wrote no row since (pitboard help send)
  pitboard radio -- COMMAND        run the AI (COMMAND, e.g. claude, codex --no-daemon) inside
                                   pitboard, so that sends on its board are typed into its chat (macOS)
  pitboard -s SESSION link         inside pitboard radio: link this board to it (works in Codex's
                                   sandbox: no need to run it outside)
  pitboard help [TOPIC]            one topic of this manual (the list is at the end)
  pitboard -h                      this help
  pitboard --skill                 print the Claude Code skill (SKILL.md)

The board holds what must not scroll away in the chat: where things stand,
what the person must decide, what they should look at. You (the AI) write
report.md; the person answers Asks and writes thoughts on the board (into
events.jsonl, which you never edit). You read them with 'changes', rewrite
the report yourself, and answer thoughts with 'settle'.

Starting:
  1. If $PITBOARD_SESSION is set, it is your board id: leave -s out.
     It can differ from your AI session id (radio --new-board ID).
     Otherwise read the id from your tool (Claude
     Code: $CLAUDE_CODE_SESSION_ID; Codex: $CODEX_THREAD_ID) and give its
     first 8 characters with -s (ID below), e.g. -s 0a1b2c3d for
     0a1b2c3d-4e5f-... Never guess it from a path (a scratchpad, a temp
     directory): if you cannot read it, ask the person.
  2. 'pitboard path' (or 'pitboard -s ID path') prints where the report
     goes (the first call makes the board in the nearest .pitboard/ above,
     or here). Write that file with Edit/Write. Commands find the board
     from here upwards.
  3. If $PITBOARD_RADIO is set, run 'pitboard link' once per session,
     including on resume. With --new-board you are already linked.
  4. Ask the person to open the viewer beside the chat: pitboard -s ID
     If you open it yourself in a new pane or tab, type the id itself:
     the new shell does not have your $PITBOARD_SESSION. A viewer opened
     before the board exists says so, and shows the board once it is made.

Writing report.md:
  A line starting with <Name ...> opens a part and </Name> closes it.
  Every other line is text: paragraphs and "- " list lines (2 spaces per
  level), with inline Markdown (` + "`code`" + `, **bold**, [title](url));
  [text](#id) is a jump to the row with that id. Attributes are name="value";
  write " as &quot;. (Tags and text in full: pitboard help format.)
  Mark words by meaning with <kbd>cmd+2</kbd>, <ok>, <warn>, <bad>, <quiet>.

    <Title>Build the minimal pitboard</Title>

    <Section title="For you">
      <Ask id="hook">Install the hook? (it touches ~/.claude/settings.json)
        <Option key="a">install it</Option>
        <Option key="b">look at it first</Option>
      </Ask>

      <Item id="a-cli" look="y">> When does the CLI come?
        Next, after the viewer: [Add the CLI](#cli)
      </Item>
    </Section>

    <Section title="In progress">
      <Item id="impl" state="doing">Implement the viewer</Item>
      <Door id="pr" url="https://example.com/pull/1">The pull request</Door>
      <Item id="cli" status="queued">Add the CLI
        <Look>
          Moved after the hook: it needs the hook.
        </Look>
      </Item>
      <Item id="parts" status="waiting on you" wait="you" note="needs the answer above">Fix the part list</Item>
    </Section>

    <Fold id="decided" title="Decided (1)">
      <Item id="r-chat" state="done">Rule: in the chat, one or two lines; details go on the board</Item>
    </Fold>

  Parts (anything else is an error; every attribute and rule: pitboard help format):
    Title     the page title, one line
    Section   title (required); top level only. Holds Item Ask Door Code
              Fold Look and text.
    Fold      title (required), id (optional). Like a Section, anywhere;
              starts closed.
    Item      id (required), state = todo | doing | done, status, note,
              wait="you", look="y". First line: the item; the lines after
              it show when the person opens it.
    Ask       id (required). First line: the question, clear without the
              options. Then 2+ Option.
    Option    key (required, one letter a-z, unique in its Ask). One line.
    Door      id (required), path or url. One line: its title (a way out
              of the board, to a file or URL).
    Notice    id (required), at="YYYY-MM-DD HH:MM". Top level, 3 at most.
    Code      lang (optional; "sh" (bash, zsh, shell) and "diff" are
              colored by part). Raw until </Code>.
    Look      wraps whole lines of text and Code; tag at their depth.
  id: 1-16 of a-z 0-9 -, unique in the page.

  Marks: a yellow ● beside each Ask not answered yet; a green ● beside a
  look="y" line (its title, state, status or note) and whole lines you
  wrap in <Look>...</Look>, until the person reads them. So: make an Ask
  of exactly what you need answered, put look="y" on a line new as a
  whole (an answer, a result), and when you change the contents of a
  line they saw, wrap the changed lines in <Look>. Leave read Looks in
  place; wrap the next change in a new Look. Never mark progress lines.
  quiet="y" on a Section or Fold: the person need not read what is in it
  (a record, a routine job; never "For you"). It can hold no mark, Ask or
  wait="you", and set and new mark nothing there.

A layout to start from:
  The layout is yours; from the top:
    1. The title only; no summary (it repeats and goes stale).
    2. Notices, only when there is one (see Manners).
    3. "For you": what the person is to answer or do (Ask, Item with
       wait="you"), then your answers to what they asked. Empty: nothing
       for them to do.
    4. "In progress": what you do now (state="doing") and next.
    5. "Decided": a Fold, one decision per line with its reason, and the
       person's standing rules. It is your memory too: read it after a
       resume or a summary of your context.
  The more a section needs the person's hand, the higher it goes; leave out
  an empty one.

Manners:
  - The report is skimmed, not read. One item per line, its title one
    sentence; details go in its contents (they should fit one screen). A
    long explanation gets a Section of its own, pointed to from a short
    line in "For you", and removed once it has served.
  - Contents of more than 3 lines show their structure: lists, bold head
    words ("- **head**: body"), nesting for what you compare. One list line
    says one thing.
  - Whatever needs the person's decision or check goes near the top, as an
    Ask (its Options say what each choice means: "install it" / "look at
    it first") or an Item with wait="you". Never only in the chat:
    decisions, answers and requests to the person go in the report too.
  - A Notice is for what the person must know first: the tools or the
    environment need something from them (reopen the viewer, set something
    up), or your work is stuck; not for ordinary questions or answers. Its
    title says what they are to do; steps go in its contents. Give it
    at="..." from date '+%Y-%m-%d %H:%M' (to tell it anew: pitboard help
    format). Remove it once done.
  - Write a status only to say something else than 作業中 (a doing Item
    shows it itself), never "done". Drop a done line from "In progress"
    (git keeps the history).
  - Questions: when the person asks something in a thought, answer at the
    bottom of "For you" with <Item id="a-..." look="y">, titled "> " and
    their question (shortened at a clause boundary). Its first line of
    contents is your conclusion in one sentence; details follow.
    One answer Item may cover several thoughts asking the same thing.
    Settle the thought with "answered (in For you)". You may drop an
    answer the person replied to once you judge it settled. Jump to the
    row of work an answer mentions ([Add the CLI](#cli)), not restate it.
  - Put a link or a Door where the line needs it (a link in its contents,
    a Door right under it); never make a section of them.
  - What arrives from the board is answered in the report; in the chat say
    only a line or two ("Answered in the report; now doing X"). What the
    person writes in the chat is answered in the chat.
  - Keep ids stable while a line means the same thing (answers are tied to
    them); never reuse one for a different line. Rewrite an Ask once you
    have acted on its answer (the answer stops showing), and when it is
    settled drop it, keeping what was decided as one line in "Decided".
  - When "hide" arrives for a line, drop it unless you still use it
    yourself; always drop an answer the person hid. On "warning: row ...
    was removed but ...", put it back if removing it was wrong.
  - Change a row with set, new, ask or rm, and read one with show, not
    the whole file (pitboard help rows): they check the report, write
    nothing that fails, and mark what they change (-q: a progress line).
    For a larger rewrite use the Edit tool, its old_string holding the
    row's id (<Item id="x"), then run 'pitboard check'.
  - A report that fails check is not shown (the person sees the last one
    that passed); it is your turn until you fix it. Meanwhile 'changes',
    'settle' and 'wait' end with "report.md has N problem(s).
    Run: pitboard -s ID check".

Reading 'changes':
  It prints only what the person sent, and nothing twice:
    answer hook = a (install it)
    thought 7 on hook (Install the hook?): only post-tool
    thought 8: maybe drop the log
      continues here (the following lines of a thought are indented)
    thought 9: like this one? [Image #3]
      image 3: /abs/path/.pitboard/ID/images/3.png
    hide (2): Drop the log / Retry once in impl
    unhide (1): Drop the log
  thought N: "on ID" on that row, 'on fold "TITLE"' on a Fold without
  an id, 'on line "TEXT" in ID' on a line of text in it. Open an image's
  path (Read). hide: the person no longer needs that line;
  unhide: they want to see it again (keep it). The text in parentheses is
  the title the person saw; "→ now: ..." means you rewrote it since.
  Lines starting with retract, edit or unretract, and every detail:
  pitboard help changes.

Thoughts:
  (The board calls them comments; commands and their output say thought.)
  Answer a thought on the board, as a row (new, set or ask),
  not in the chat alone; then settle it. The settle ties to it the rows
  you wrote since it came (and since your last settle), and the board
  shows them under its note as jumps: settle each answer apart to keep
  them apart. Settle every thought you received, never leave one:
    pitboard -s ID settle N TEXT        (e.g. "answered", "not doing it")
  A state goes before TEXT: --done (the default), --doing (working on it)
  or --hold (put off, say why); the latest settle counts. Without a state
  first, every word after N is its text ('settle 9 fixed 5 bugs' settles 9
  with "fixed 5 bugs"). Several in one call only with a state before each
  number (two states for one thought are an error):
    pitboard -s ID settle --doing 50 "looking into it" --done 51 "answered"
  Settle --doing at once when work takes long, and --done with the result
  when it is finished (rewrite its answer line too): the board shows
  "AI の番" (your turn) meanwhile (pitboard help changes). 'changes' and
  'wait' end with the numbers still --doing or --hold (open: 186 201
  (oldest 2h)); 'pitboard -s ID open' lists them:
    doing 186 (12m): the comments…

Send:
  The person answers at their own pace, then sends it all at once (s on the
  board). How it reaches you:
  1. Inside a linked pitboard radio ($PITBOARD_RADIO is set), the radio
     types it into your chat. A chat message
     starting with "{typedHead}" is what the person sent: act on it as on
     'changes'. Nothing to run before you stop.
  2. Otherwise, before every stop, run 'pitboard -s ID wait' in the
     background (Bash with run_in_background); it ends with what was sent
     and wakes you.
  Details: pitboard help send.
`

const rowsText = `pitboard help rows: show, set, new, ask, rm

They read or change one row of report.md, so you need not read or write
the whole file. Each one that writes checks the report first and writes
nothing when the edit would make it fail ("not written: ..." and the
problem, exit 1); otherwise it prints nothing (or the warnings of
'changes', such as a row removed before the person read it).

  pitboard show                    the board one row a line:
                                     ## In progress
                                     impl [doing] Implement the viewer
                                     ●a-cli > When does the CLI come?
                                     q1 ask: Install the hook?
                                     [Fold decided] Decided (1)
                                   ● unread, ? an Ask awaiting an answer;
                                   "(3 lines)" for text; titles are cut at 40
  pitboard show ID                 that row as written (an Item with its contents)
  pitboard show SECTION            a Section or Fold as written

  pitboard set ID|SECTION [TITLE] [NAME=VALUE ...] [--clear] [--add LINE ...] [PLACE] [-q]
    NAME=VALUE    state status note wait look path url at title, and quiet
                  (a Section or Fold); an empty VALUE removes it (note=).
                  A new state without a status drops the old status
    TITLE         a word without NAME=: the row's new first line (for a
                  Section or Fold, its title); --title TEXT when it starts
                  with NAME=
    --clear       take out its lines of text first (an Item's contents
                  after its title; a Section's or Fold's text, not its
                  rows): with --add, rewrite them
    --add LINE    a line added at the end of its contents ("- a point",
                  "  - nested"); give it again for more
  pitboard new ID TITLE [NAME=VALUE ...] [--add LINE ...] PLACE [-q]
                  a new Item
  pitboard ask ID QUESTION a=OPTION b=OPTION ... PLACE
                  a new Ask (keys: one letter each, not a viewer key)
  pitboard rm ID...
                  take rows out (an Ask, an answer, a done line)

  PLACE is one of:
    --in SECTION  at the end of a Section or Fold: its title, the start of
                  it (any case; "decided" finds "Decided (3)"), or a
                  Fold's id. --top: before its first row instead
    --before ID / --after ID
  set moves the row when given a PLACE (not a Section); new and ask need
  one.

Marks (Writing report.md, Marks): set and new mark what is new to the
person unless you give -q:
  - a new Item, and a row given a new TITLE, get look="y"
  - lines added with --add are wrapped in a new <Look>
  - changing only NAME=VALUE (state, status, note) or moving a row marks
    nothing; give look=y yourself when the change is news
Give -q for progress lines ("Never mark progress lines").

In a quiet="y" Section or Fold (pitboard help format) nothing is marked:
  - set and new add no mark there, with or without -q
  - look=y, wait=you and ask are refused there
  - a row moved in (or what a part holds when you set quiet=y on it) loses
    the marks the person has read; the lines in a <Look> stay. If one is
    unread, or there is an Ask or wait="you", nothing is written, and the
    message lists them all: leave the row outside until the person has
    read it. Marks taken off do not come back when it moves out

A Section or Fold whose title ends in the number of rows it holds
("Decided (3)") is counted again when a row goes in or out.

Examples:
  pitboard set impl state=done --in decided --add "- merged in #12"
  pitboard set Checks quiet=y
  pitboard set Now --clear --add "- **You**: nothing (waiting for CI)" --add "- next: the docs" -q
  pitboard new a-cli "> When does the CLI come?" --in "For you" --add "Next, after the viewer"
  pitboard new tests "Write the e2e tests" status=queued --in "In progress" -q
  pitboard ask hook "Install the hook?" a="install it" b="look at it first" --in "For you" --top
  pitboard rm hook a-cli
`

const formatText = `pitboard help format: the report format in full

Tags: a line starting with <Name ...> opens a part and </Name> closes it.
  Tags go at the start of a line (indentation is fine); part names start
  with a capital letter. Attributes are name="value"; write " as &quot;.

Text (paragraphs, an Item's contents, text in a Section or Fold):
    lines between blank lines     one paragraph (lines are joined); a blank
                                  line between paragraphs stays
    - text                        a list line (·)
    - text, indented 2 per level  nested list, 3 levels at most (· - ·)
    1. text                       numbered (the number is shown as written);
                                  may nest too
    a line indented under a list  continues that list line
    line (deeper than its mark)
    **word**: text                "word" in bold as a head word; such a line
                                  starts a paragraph of its own
    **...** alone on a line       a small heading (a blank line above it)
    two spaces or \ at the end    a line break (the next line is not joined)
    ` + "`code`" + `, **bold**              inline Markdown (code in its own color, as Claude Code's)
    <kbd>cmd+2</kbd>              a key to press, bold teal, kept together
    <ok>passed</ok>               good or passed (green)
    <warn>take care</warn>        needs attention (yellow)
    <bad>failed</bad>             failed or broken (red)
    <quiet>as before</quiet>      an aside (faint)
                                  Say the meaning in words too. Use paired
                                  lowercase tags around plain text on one line.
                                  Unknown or mismatched tags, nesting, < inside,
                                  or combining with bold or a link are shown
                                  as written; check warns. Code stays literal.
                                  Done and hidden rows and headings keep their
                                  own color. Expanded body text uses the marks.
    [text](#id)                   a jump: to the row with that id (an Item,
                                  Ask, Door, Notice or Fold of this report;
                                  check refuses one no row has). In a title
                                  or contents. The person follows it with g
                                  and its digit (1-9: the jumps and links
                                  of the line's part, title then contents,
                                  in order), and comes back with g -
    [title](url)                  a link: out of the board, to a URL as on
                                  Door (check refuses the schemes Door
                                  refuses, and spaces), or a relative path
                                  (fine, but not opened). Drawn as a Door's
                                  title (underlined; a click, or g and its
                                  digit, opens it). The URL shows on the key
                                  line while the cursor is on the line; with
                                  2 or more, the g list shows them
    https://... myapp://...       a bare URL (scheme://, no []) is a link
                                  too, its title the URL; it ends
                                  before a space, non-ASCII text, **, a
                                  [title](url), and a final . , : ; ! ?
                                  ' * or unopened ) ].
                                  One whose scheme can't be opened stays
                                  text (no error). Not in code or [](url)
  Indentation counts from the first text line of the part (of an Item: its
  first line of contents). A first-level "- " line, in a Section or Fold
  or in the contents of an Item, can be hidden by the person
  (with its nested lines); nested and numbered lines can only take
  comments, as every other line of text. A line hidden in an Item stays
  hidden only there: the same text in another Item or in a Section is
  another line. When you rewrite a hidden line (its text, or its nested
  lines), it shows again as new. Inside Code nothing of this applies.

Parts (anything else is an error):
  Notice    id (required), at="YYYY-MM-DD HH:MM" (local time it was put
            up, zero-padded; shown at its right end). Like an Item: the
            first line is the title, the lines after it (text and Code) what
            opening it shows. At the top level only, 3 at most. The board
            shows it above the page, in yellow, however far the person
            scrolls; the title is never cut. E.g.
              <Notice id="reopen" at="2026-11-23 21:46">Reopen pitboard
                I installed a new version: quit with q and run pitboard again.
              </Notice>
            When you rewrite it to tell something anew, give it a new at;
            a new at alone does not show a Notice the person hid again:
            change its title too.
  Title     the page title, one line
  Section   title="..." (required), quiet="y" (see Quiet). Holds Item Ask
            Door Code Fold Look and text. Not inside another Section or a
            Fold.
  Item      id (required), state = todo (default) | doing | done,
            status (a short word shown at the right end),
            note (why the status; shown when opened),
            wait="you" (it cannot move on until the person does
            something; not on a done Item),
            look="y" (you want the person to read it: see Marks;
            changing its contents does not mark it again: wrap the
            change in Look).
            The status is colored by attributes, not by its words:
            yellow with wait="you" (needs the person), green when
            state="doing" (moving), faint otherwise (queued, on hold).
            So mark with wait="you" every Item that needs the person's hand.
            First line: the item. Following lines: what opening it shows
            (text and Code only).
            The head says what can be done with it: ▸ / ▾ when it opens (it
            has contents or a note), a faint · when it does not, ✓ when done.
  Ask       id (required). First line: the question, written to make sense
            without the options. Then 2 or more Option. The board shows
            an Ask closed, as its first line only, until the person opens
            it. (look="y" is allowed but adds nothing: an Ask is marked
            anyway.) ask="y" on an Item was removed: write an Ask.
  Option    key (required, one letter a-z, unique in its Ask; not one of
            the viewer's own keys {viewerKeys}). One line. Key n is fine
            when it reads naturally.
  Door      id (required), and exactly one of path (a file, shown as
            written) or url (a URL with a scheme: https://..., or an app's
            own, e.g. myapp://...; not javascript: data: vbscript:
            file: blob: filesystem: about:). One line: its title, with
            no link or jump in it (one place to go: put another in a Door
            of its own, or in an Item's text). A way out of the board,
            nothing more (no button). It was called Link: <Link> is now
            an error.
            The board draws one line, the title (a URL's underlined: a
            click, or g and its digit, opens it); the path or URL shows
            on the key line while the cursor is on it. Files are not
            opened: put what must be read in the board in Code.
            look="y" as on Item.
  Fold      title (required), id (optional; keeps it open when folds above
            it are added or removed), look="y" (as on Item; read means
            everything it holds), quiet="y" (see Quiet). Holds what a
            Section holds; may be at the top, in a Section or in a Fold.
            Starts closed.
  Code      lang (optional). Raw until </Code>; the indentation of the
            <Code> tag is removed from its lines. Give commands to
            run lang="sh" (or bash, zsh, shell): both screens color them
            as Claude Code does: strings red, comments green, builtin
            commands cyan, keywords and a command's options blue.
            "diff" colors + green, - red, @@ faint. No lang, or any other
            language: all in one color, a pale purple.
  Look      no attributes. Wraps whole lines of text and Code inside an
            Item, or in a Section, a Fold or the top level: the lines you
            want the person to look at, e.g. what you changed in a line
            they have read. <Look> starts a line, </Look> starts or ends
            one. A one-line paragraph may be wrapped on its own line:
            <Look>The whole new sentence.</Look> Never around part of a
            line, a part (use look="y" on it), an Item's title, nor in a
            Notice or another Look.
            The lines inside read from the tag's depth, as an Item's
            contents read from their first line: put <Look> at the depth
            of the first line it wraps (a nested list line: that line's
            depth). Inside, write the lines at the tag's depth or 2
            deeper; both read the same. A tag ends a paragraph, not a
            list. The tags are not shown; the wrapped lines get a green ●
            (the first) and a green │ (the others), and the Item or Fold
            holding them a green ●, until the person reads them.
  id: 1-16 of a-z 0-9 -, unique in the page. The person acts on Item, Ask,
  Door and Notice through their id: an Option key on an Ask (the one way to
  answer), and thoughts written on any of them; they may also hide a line
  or say it is read. They may write thoughts on a Fold too: through its id,
  or by its title if it has none.

Marks: the board puts a yellow ● beside each Ask not answered yet (on
  what it says now: no option chosen and no comment written on it) and a
  green ● (unread) beside each line with look="y" that they have not read
  since it last changed. Only the person clears a mark: by answering or
  writing on the line, or (green) with r (read) on it; the cursor does
  not. space takes them to the nearest marked line below the cursor
  (yellow, green, or an Item with wait="you"; all alike), from the top
  when there is none below. Lines without look="y" get no green mark,
  whatever changes. Rewriting a look="y" line's title, state, status or
  note marks it unread again; rewriting its contents does not. To show
  what you changed inside, wrap those lines in <Look>; the person reads
  them with r on one of them (or on the Item, which reads all it holds).
  A Look counts as one in the unread count, however many lines it wraps.
  Leave a read <Look> in place (it shows nothing once read; removing it
  marks nothing either); rewrite inside it and it is unread again.
  'pitboard -s ID unread' lists these marks in board order, including closed
  Folds and Items. Each line gives unread or awaiting, the row id (- if
  absent), and its title. A Look gives its enclosing row id, Lstart-Lend in
  report.md (including both tags), and the beginning of its visible text.
  An unsent choice or comment clears awaiting too. To read sent answers
  and comments, use changes. Listing marks keeps them unread and preserves
  the next delivery from changes.

Quiet: quiet="y" on a Section or a Fold says the person need not read what
  is in it. Give it to what you keep for the record or for yourself: a
  routine job (a periodic check), a log, decisions already told. Not to
  "For you", nor to a part with a row that needs the person's hand. It
  goes for all it holds, Folds in it too, and check refuses in it:
  look="y", <Look>, an Ask (answered or not) and wait="you" (and look="y"
  on the quiet Fold itself). Take the mark off, or move the row out. It is
  drawn as any other Section or Fold; whether a Fold is closed is another
  matter. The row commands keep to it (pitboard help rows).

check: a report that fails it is not shown; the person keeps seeing the
  last one that passed, with a line saying you are fixing it. check also
  warns (without changing its exit code) of a row removed while the person
  still had business with it (an Ask not answered, a mark not read, a
  comment not done): "warning: row ... was removed but ...". check repeats
  it each time; the next other command says it once, and then it is
  forgotten. Put the row back if removing it was wrong.

Hidden lines: the viewer hides a line by what it says: when you change its
  title, state or status, it shows again as new. Changing only its
  contents, note, path or options does not bring it back; neither does
  adding to a hidden Fold. A hidden list line (in a Section, a Fold, or
  the contents of an Item) shows again when you change its text or the
  lines nested under it; one in an Item also when you move it to another
  Item or change the Item's id. To have the person look at a changed line
  again, change its title or state.
`

const changesText = `pitboard help changes: every line 'changes' prints

'changes' (and 'wait') prints lines like:
    answer unit = a (per session)
    answer hook = b (look at it first; question: Install the hook? → now: Install the hook now?)
    thought 7 on hook (Decide whether to install the hook): only post-tool
    thought 8: maybe drop the log
    thought 9: a thought written on two lines
      continues here (the following lines of a thought are indented)
    thought 10: like this one? [Image #3]
      image 3: /abs/path/.pitboard/SESSION/images/3.png
    hide (2): Drop the log / Retry once in impl
    unhide (1): Drop the log
    retract thought 7: only post-tool
    edit thought 8: maybe drop the log, and the history too
    unretract thought 7: only post-tool
    retract answer unit = a (per session)
    retract hide: Drop the log

answer is the option chosen, with its text. The text in parentheses (or
after "question:") is the line's title when the person pressed the key (or
began writing). "→ now: ..." means you have rewritten the line since: the
person judged the old title, so think about which one the answer is for
before applying it. "→ now gone" means the line is gone.
An Ask the person answered more than once (one option, then another) is
told once, with the last.

thought N is a thought; "on ID" when written on that line (the titles are
cut to 30 characters there), 'on fold "TITLE"' when written on a Fold
without an id, 'on line "TEXT" in ID' when written on a line of text (a
paragraph, a heading, a list line, a line of an Item's contents: the person
can point at every line on screen) inside row ID ("in fold" for a Fold
without an id; nothing at the top level; "(now gone)" when no line says
that any more). A thought may hold images, "[Image #N]" in its text: the
line under it gives the image's path; open it (Read) to see it.

hide / unhide come last, all on one line (titles cut to 20 characters).
"in ID" follows the title of a list line of the contents of Item ID, as for
a thought on a line of text.
hide means the person decided they no longer need to see that line: drop it
from report.md unless you still need it (always drop an answer). unhide
means they want to see it again.

edit thought N means the person rewrote a thought you already received: the
text is the whole new thought. Act on the new text; if you had settled it,
settle it again (the board shows it as 既読 again, with no state from you).
(A thought rewritten before it reached you just arrives as "thought N" with
the new text.)

retract thought N means the person took that thought back. If you were
acting on it, stop. It needs no settle. "unretract thought N" means a
retract you were told was undone: the thought stands again.

retract followed by an answer, hide or unhide line means the person took
back that one, which you were told before (u or esc on the board): act as
if it had not been given. For an Ask, "retract answer" means it has no
answer now; when an earlier answer stands again, that one is told as an
answer instead.
Taking back a rewrite is an "edit thought N" with the text before it.
Whatever the person takes back before you were told it is never told.

Your turn: the board shows the person "AI の番" from their send until you
rewrite the report or settle (--done or --hold) every thought it carried,
and while a thought is --doing. It is also "AI の番" whenever report.md
fails 'pitboard check' or is missing. 'pitboard -s ID open' lists the
thoughts still --doing or --hold, one a line, oldest first:
    doing 186 (12m): the comments pane sits too low…

The board shows, at the right end of a line, the state of the person's
latest input on it: 未送信 (not sent), 送信済 (sent), 既読 (you read it),
then for a thought 対応中 / 保留 / 対応済 (doing / hold / done).
`

const sendText = `pitboard help send: how a send reaches you

For the person (setting it up): start the AI inside pitboard radio, e.g.

  pitboard radio -- claude
  pitboard radio -- codex --no-daemon
  pitboard radio -- codex resume --last --no-daemon   (back to the last one)

To open both panes together, choose a fresh board id (e.g. uuidgen).
In the same working directory, using the same id in both panes:

  pitboard radio --new-board ID -- codex --no-daemon
  pitboard -s ID

The radio creates .pitboard/ID here and links it before starting the AI.
An existing board or an id that resolves to one is refused. The AI gets
$PITBOARD_SESSION and uses 'pitboard path' without -s. The link is fixed.
The viewer can start first. Send the first request with m, Enter, s.
The first delivery includes a short setup hint. This mode requires an AI
that enables bracketed paste. If still starting, try s again once ready.

Codex needs --no-daemon: without it, Codex runs its commands in a shared
background server that neither has $PITBOARD_RADIO nor runs under the
radio, so the AI cannot link its board.

The AI runs as it does on its own (the same screen, keys and ctrl+c), and
what you send on its board (s), from the terminal viewer or the browser
board alike, is typed into the AI's chat as your own message. Without --new-board,
the AI links its board with 'pitboard link'. macOS only for
now. An AI the radio cannot run can run 'pitboard wait' instead (below).
With neither, a send is recorded and the board asks you to tell the AI in
the chat.

For you (the AI): nothing the person does on the board reaches you until
they send it: s on the board marks everything so far as sent (a "send" in
events.jsonl). 'changes' delivers only what comes before the latest send;
what the person does after it waits for the next send. How you are woken:

1. Inside pitboard radio ($PITBOARD_RADIO is set): run 'pitboard link'
   once on start or resume unless --new-board already linked you.
   In Codex, run it as any command, in the
   sandbox: where the sandbox stops it from reaching the radio's socket,
   it leaves its request in a file beside the socket and the radio
   answers there (nothing to approve). The radio types what was sent
   into your chat as a message of one line. It starts with "{typedHead}",
   followed by what 'changes' would print, its lines (and the lines of a
   thought) joined by " / ", except that an answer reads
   'answer to "QUESTION": OPTION TEXT' (no option key):

     {typedHead} answer to "Push?": ok / thought 12 on impl (Build it): looks good

   It is the person's own message: act on it as you would on 'changes'
   (answer its thoughts on the board and settle them as usual). When it
   brings thoughts, or thoughts sent before are still not settled at all,
   a reminder follows "{typedHead}":
   "(AI: answer on the board as rows (pitboard new, set or ask), then
   settle thoughts 12 15 with pitboard -s ID settle) / ".
   It counts as delivered: 'changes' does not give it again, and a
   waiting 'wait' ends printing only:

     {deliveredNote}

   The radio types at once, whatever is in your input box: a draft the
   person left half-typed there is sent with it, joined to it (a space
   apart). When the person's line there starts with ! (shell mode) or /
   (a command), it types nothing and the send stays unsent. It presses
   Enter only once the text shows in your input box: with a
   selection dialog or a menu open, the text is not taken, Enter is not
   pressed, and the send stays unsent for the person to send again
   with s. The text is one line because Claude Code shows a paste of
   4 lines or more as pasted content, which the AI may not take as the
   person's own words. A send longer than about 700 characters reaches it
   so too: keep approvals short.
2. 'pitboard -s SESSION wait [--timeout DURATION]', outside a radio. Run
   it in the background before your first stop, and again before each
   stop. If a send has not been delivered yet, it prints what 'changes'
   prints and ends at once; otherwise it waits for the next send, then
   prints and ends (exit 0). With --timeout (e.g. 30m; default: none) or on
   SIGINT / SIGTERM it ends quietly.

While 'wait' waits, .pitboard/SESSION/waiting holds its pid, and the board
shows "AI 待機中" at the top right. A second 'wait' on the same session
ends at once (exit 0, printing "already waiting (pid N)"), leaving it to
the first. The radio does not type a send of only hide / unhide (nothing
to wake you for): it goes with the next delivery.

The Stop hook (for the person, optional): inside a radio, 'pitboard hook
nudge' holds the AI back once when it is about to stop after a send that
brought comments without writing a row since (new, set or ask, -q or
not, or report.md rewritten): it tells it to write its answer on the
board. The next stop goes through, and so do the turns after it until
the next such send. A send typed while the AI is in a turn counts only
once the AI has been given it, as its transcript (transcript_path in the
hook's input) shows. Outside a radio, or on a board not linked to it, it
does nothing. Claude Code (~/.claude/settings.json) and Codex
(~/.codex/hooks.json) take the same entry under "hooks":

  "Stop": [{"hooks": [{"type": "command", "command": "pitboard hook nudge"}]}]
`

const browserText = `pitboard help browser: the board in a browser

'pitboard -s ID serve [--port N] [--no-open] [--foreground]' shows the same
board in the person's browser: the same parts, words, marks and rules as the
viewer, and the two may run at once (each sees what the other does). It
does not change what you do: write report.md, read 'changes'. If the person
would rather use a browser than a terminal pane, tell them to run:

  pitboard -s ID serve

There is one server per user, in the background: serve starts it if it is
not running, adds the board to it, prints the board's URL
(http://127.0.0.1:7482/s/<short id>/, always the same, with no key), opens
it (--no-open: only prints it) and returns at once. Run for another session
or project, it adds that board to the same server; nothing restarts. The
index (/) lists every board added. It listens on 127.0.0.1 only, answers
only to 127.0.0.1 or localhost as the address, and takes a change (a
comment, an answer, a key) only from its own pages: another site open in
the browser cannot write to the board. That is all it guards: other users
and programs on the same machine are trusted (whatever reaches 127.0.0.1
can read and write every board). An open tab comes back by itself
after a restart, and serve then opens no second one.
Its port is 7482 ("PITB" on a phone keypad), or the next free one up to
7491, else any free one; --port N is exact.
The server runs until 'pitboard serve --stop' (or the person logs out);
'pitboard serve --status' shows it and its boards (--url: with their URLs),
'pitboard -s ID serve --forget' takes a board off it, --foreground keeps it
in the terminal (ctrl+c stops it). Its state and log:
$XDG_STATE_HOME/pitboard/ (or ~/.local/state/pitboard/): serve.json,
serve.log, boards.json (the boards added, shown again when it starts again,
unless their directory is gone). 'pitboard serve -h' lists its flags.

Files to show the person: a picture, a Markdown note, an HTML page (a
mockup, a chart) that would not fit on a row. Put it in the folder files/
beside report.md (the folder of 'pitboard path'; folders inside are fine),
and link it on a row. Its URL is the board's URL as
'pitboard -s ID serve --no-open' prints it (its id may be shorter than
ID, and its port another), then files/ and its name. If serve printed
http://127.0.0.1:7482/s/0a1b2c3d/:

  - 出典: [設計の図](http://127.0.0.1:7482/s/0a1b2c3d/files/design.png)

Markdown (.md) is shown rendered (<details> with a <summary> folds; other
HTML in it is shown as text); pictures and HTML as they are, and a
relative link or <img> reaches the files beside it. An open tab of a
Markdown, HTML or picture file shows the new contents by itself when the
file (or, for a page, any file under files/) is written, where the person
had scrolled to: write the file again and do not ask for a reload. Only
what is under
files/ is served: no "..", no dot file, no link leading out of it, no
folder listing. Each file is shown sandboxed, apart from the board: an
HTML page's scripts run, but it cannot read or change a board or another
file, and loads nothing from other sites (a picture from the web does not
show: put it in files/). In some browsers it can still go to another page
by itself (location, meta refresh), so do not put a page there that you
did not write and read. The person needs the server running
('pitboard -s ID serve').
`

const imeText = `pitboard help ime: the input method after a comment

After writing a comment in Japanese, the input method is still on, so the
viewer's keys that follow (s, j, x...) are composed instead of read. A
terminal program cannot turn it off; the terminal viewer runs a command the
person gives for it, each time its comment editor closes (placed with enter,
given up with esc, or back from $EDITOR):

  export PITBOARD_IME_OFF="osascript -e 'tell application \"System Events\" to key code 102'"

This presses the macOS 英数 key (key code 102) with nothing to install; the
first run asks to give the terminal app Accessibility permission (System
Settings > Privacy & Security > Accessibility). Tools such as macism or
im-select work too. macOS shows an あ/A indicator on each switch; turn it
off with defaults write -g TSMLanguageIndicatorEnabled -bool false (after
logging in again).

It is run with sh -c, in the background, cut off after 2 seconds; its
output is discarded and a failure is ignored. Unset: nothing is run. The
browser (serve) cannot run commands and does not do this.
`
