//go:build darwin

package radio

import "testing"

func TestRadioPID(t *testing.T) {
	for sock, want := range map[string]int{"/t/75448.sock": 75448, "/t/75448.new.sock": 75448, "/t/x.sock": 0, "/t/1.sock": 0} {
		if got := radioPID(sock); got != want {
			t.Errorf("%s: %d, want %d", sock, got, want)
		}
	}
	if TheAI("/t/x.sock", 1) {
		t.Error("no radio pid, yet the AI")
	}
}
