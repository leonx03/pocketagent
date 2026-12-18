package main

// key is one key press, decoded from the terminal's bytes.
type key int

const (
	keyNone key = iota
	keyUp
	keyDown
	keyLeft
	keyRight
	keyEnter
	keyBack // Esc or Backspace
	keyHome
	keyEnd
	keyPageUp
	keyPageDown
	keyQuit // Ctrl+C
)

// model is the menu's state: which item is selected, and whether the person is choosing
// among the actions in its pane.
type model struct {
	spec   *Spec
	sel    int  // selected item
	inPane bool // the actions in the pane have the focus
	act    int  // selected action, when inPane
}

func newModel(spec *Spec) *model {
	m := &model{spec: spec}
	if spec.Focus == "" {
		return m
	}
	for i, it := range spec.Items {
		if it.ID == spec.Focus {
			m.sel = i
			return m
		}
		for j, a := range it.Actions {
			if a.ID == spec.Focus {
				m.sel, m.inPane, m.act = i, true, j
				return m
			}
		}
	}
	return m
}

func (m *model) item() *Item { return &m.spec.Items[m.sel] }

// handle applies one key. It returns the chosen id when the person picked something,
// and quit when they asked to leave the menu.
func (m *model) handle(k key) (chosen string, quit bool) {
	if k == keyQuit {
		return "", true
	}
	if m.inPane {
		acts := m.item().Actions
		switch k {
		case keyUp:
			m.act = (m.act - 1 + len(acts)) % len(acts)
		case keyDown:
			m.act = (m.act + 1) % len(acts)
		case keyHome, keyPageUp:
			m.act = 0
		case keyEnd, keyPageDown:
			m.act = len(acts) - 1
		case keyEnter, keyRight:
			return acts[m.act].ID, false
		case keyBack, keyLeft:
			m.inPane = false
		}
		return "", false
	}
	n := len(m.spec.Items)
	switch k {
	case keyUp:
		m.sel = (m.sel - 1 + n) % n
	case keyDown:
		m.sel = (m.sel + 1) % n
	case keyHome, keyPageUp:
		m.sel = 0
	case keyEnd, keyPageDown:
		m.sel = n - 1
	case keyEnter, keyRight:
		it := m.item()
		if len(it.Actions) > 0 {
			m.inPane, m.act = true, 0
		} else if it.ID != "" {
			return it.ID, false
		}
	}
	return "", false
}

// decodeKeys turns the bytes of one read from the terminal into keys. A Linux console,
// a serial line and SSH all send an escape sequence in one piece, so a lone ESC is the
// Esc key.
func decodeKeys(b []byte) []key {
	var keys []key
	for len(b) > 0 {
		k, n := decodeKey(b)
		if k != keyNone {
			keys = append(keys, k)
		}
		b = b[n:]
	}
	return keys
}

func decodeKey(b []byte) (key, int) {
	switch b[0] {
	case '\r', '\n':
		return keyEnter, 1
	case 0x7f, 0x08:
		return keyBack, 1
	case 0x03:
		return keyQuit, 1
	case 'k':
		return keyUp, 1
	case 'j':
		return keyDown, 1
	case 0x1b:
	default:
		return keyNone, 1
	}
	if len(b) == 1 {
		return keyBack, 1
	}
	if b[1] != '[' && b[1] != 'O' {
		// Alt+key, or two presses of Esc: Esc, and look at the rest again.
		return keyBack, 1
	}
	// CSI or SS3: parameters, then a final byte from @ to ~.
	i := 2
	for i < len(b) && (b[i] < 0x40 || b[i] > 0x7e) {
		i++
	}
	if i >= len(b) {
		return keyNone, len(b)
	}
	seq := string(b[2:i])
	final := b[i]
	n := i + 1
	switch final {
	case 'A':
		return keyUp, n
	case 'B':
		return keyDown, n
	case 'C':
		return keyRight, n
	case 'D':
		return keyLeft, n
	case 'H':
		return keyHome, n
	case 'F':
		return keyEnd, n
	case '~':
		switch seq {
		case "1", "7":
			return keyHome, n
		case "4", "8":
			return keyEnd, n
		case "5":
			return keyPageUp, n
		case "6":
			return keyPageDown, n
		}
	}
	return keyNone, n
}
