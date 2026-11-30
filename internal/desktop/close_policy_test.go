package desktop

import "testing"

func TestClosePolicyKeepsRunningTasksAlive(t *testing.T) {
	cases := []struct {
		name           string
		quitting       bool
		minimizeToTray bool
		active         int
		want           closeAction
	}{
		{"explicit quit always quits", true, false, 3, closeQuit},
		{"tray setting hides", false, true, 0, closeHide},
		{"running tasks hide without asking", false, false, 2, closeHide},
		{"idle window quits", false, false, 0, closeQuit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := closeActionFor(tc.quitting, tc.minimizeToTray, tc.active); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}
