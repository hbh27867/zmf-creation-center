package desktop

// closeAction is what the main window does when the user closes it.
type closeAction int

const (
	closeQuit closeAction = iota
	closeHide
)

// closeActionFor decides the window-close policy. Running tasks are never
// killed by closing the window: it goes to the tray instead, and the tray
// "quit" entry (quitting=true) remains the explicit way to exit.
func closeActionFor(quitting, minimizeToTray bool, activeTasks int) closeAction {
	switch {
	case quitting:
		return closeQuit
	case minimizeToTray, activeTasks > 0:
		return closeHide
	default:
		return closeQuit
	}
}
