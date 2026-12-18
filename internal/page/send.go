package page

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/radio"
)

// Send sends what the person has not sent: marks it all as sent (the AI
// gets it from 'changes'), then wakes the AI. progress is told what to
// show while waking takes time. The message says how it went; when it is
// in two parts (what happened, then why and how to fix it) they are split
// by "\n".
//
// When the board is linked to a radio (pitboard radio), the radio types
// what was sent into the AI's chat as the person's message. Otherwise the
// send is recorded, and a 'pitboard wait' waiting for it wakes the AI by
// ending; with none waiting, the person is asked to tell the AI.
func (b *Board) Send(progress func(msg string)) (string, error) {
	if !b.CanWrite() {
		return "", errCannotWrite
	}
	b.Load()
	if b.Unsent == 0 {
		return "未送信のものはありません", nil
	}
	if msg, ok := b.sendByRadio(progress); ok {
		return msg, nil
	}
	if err := b.recordSend(); err != nil {
		return "", err
	}
	if b.Store.Waiter() != 0 {
		return "送りました", nil
	}
	return "送りました。ただ AI が待っていないので、チャットで一言伝えてください。\n" + noWaiterHint, nil
}

// noWaiterHint tells the person how the next send can reach the AI by
// itself.
const noWaiterHint = "次からは AI を pitboard radio -- COMMAND で起動するか、AI に pitboard wait を動かしてもらってください (pitboard help send)"

// sendByRadio hands the send to the radio the board is linked to (see
// package radio), from the terminal viewer and the browser alike. ok:
// the radio took it; otherwise sending goes on as without a radio.
func (b *Board) sendByRadio(progress func(string)) (msg string, ok bool) {
	if radioOff() || radio.Socket(b.Store.Dir) == "" {
		return "", false
	}
	if progress != nil {
		progress("送っています…")
	}
	reply, err := radio.Deliver(b.Store.Dir)
	b.Load()
	if errors.Is(err, radio.ErrNoAnswer) {
		// It may have typed it: delivering it another way could give it twice.
		return "radio に渡しましたが、返事がありません。AI のチャットに届いたか確かめてください", true
	}
	if err != nil {
		return "", false
	}
	word, _, _ := strings.Cut(reply, " ")
	switch word {
	case radio.ReplyOK:
		return "AI の入力欄に打ち込みました (radio)", true
	case radio.ReplyNothing:
		return "未送信のものはありません", true
	case radio.ReplyTypedUnrecorded:
		// Typed already: delivering it another way would give it twice.
		return "AI の入力欄に打ち込みましたが、送ったことを記録できませんでした", true
	case radio.ReplyRefused:
		if strings.HasSuffix(radio.Socket(b.Store.Dir), ".pty") {
			return MsgHeldBack + "\nAI が入力を受け取れません。端末版の ctrl+t または pitboard attach で起動や確認画面を確認してから、もう一度 s", true
		}
		// Nothing recorded: what was to be sent stays unsent for s.
		return MsgHeldBack + "\nAI が打ち込みを受け取りませんでした (ダイアログやメニューが開いているかもしれません)。Enter は押していません。閉じてから、もう一度 s", true
	case radio.ReplyCommand:
		// Nothing typed: what was to be sent stays unsent for s.
		return MsgHeldBack + "\nAI の入力欄が ! (shell) か / (コマンド) で始まっていて、board の文がそれにつながってしまいます。入力欄を ctrl+u か Enter で空けてから、もう一度 s", true
	case radio.ReplyHeld:
		return "AI の入力欄に打ちかけの文があります。空いたら radio が届けます", true
	}
	// An error (the AI has moved on to another board): as without one.
	return "", false
}

// radioOff: tests never reach a real radio (a board in a test is linked
// to none, but a leftover link file must not type into a real AI).
var radioOff = func() bool { return testing.Testing() }

// MsgHeldBack heads the message of a send left unsent: the screens show
// it as needing the person.
const MsgHeldBack = "送っていません。"

// recordSend appends the send mark: what is above it is what the AI gets
// from 'changes', whether or not it can be woken now.
func (b *Board) recordSend() error {
	if _, err := b.Store.Append(board.Event{Op: "send", T: board.SendTime()}); err != nil {
		return fmt.Errorf("送れませんでした: %w", err)
	}
	b.Load()
	return nil
}
