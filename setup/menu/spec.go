package main

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// Level colours a status value or a card: what the person should make of it.
type Level int

const (
	levelInfo Level = iota
	levelOK
	levelWarn
	levelBad
)

func parseLevel(s string) (Level, error) {
	switch s {
	case "", "info":
		return levelInfo, nil
	case "ok":
		return levelOK, nil
	case "warn":
		return levelWarn, nil
	case "bad":
		return levelBad, nil
	}
	return levelInfo, fmt.Errorf("unknown level %q (info, ok, warn or bad)", s)
}

// Status is one entry of the status bar at the top.
type Status struct {
	Label, Value string
	Level        Level
}

// Card is a short fact in an item's pane, such as "Sign-in: from the vault".
type Card struct {
	Label, Value string
	Level        Level
}

// Action is something to choose in an item's pane. Its ID is what pa-menu prints.
type Action struct {
	ID, Label, Hint string
}

// Item is an entry in the menu on the left. An item with an ID is chosen directly; an
// item with actions opens its pane; an item with neither only shows its text.
type Item struct {
	ID, Label, Hint string
	Text            []string
	Cards           []Card
	Actions         []Action
}

// Spec is everything the menu shows, written by the pocketagent script.
type Spec struct {
	Title  string
	Status []Status
	Items  []Item
	Focus  string
}

// parseSpec reads the menu description, one entry per line, fields split by "|":
//
//	title|pocketagent 0.2.0
//	status|LABEL|VALUE|LEVEL        LEVEL: info, ok, warn or bad
//	item|ID|LABEL|HINT              ID may be empty for an item with actions
//	text|A LINE OF TEXT             in the pane of the item above; empty for a blank line
//	card|LABEL|VALUE|LEVEL          in the pane of the item above
//	action|ID|LABEL|HINT            to choose in the pane of the item above
//	focus|ID                        the item or action selected at the start
//
// Lines starting with # and empty lines are skipped.
func parseSpec(r io.Reader) (*Spec, error) {
	spec := &Spec{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	ids := map[string]bool{}
	n := 0
	addID := func(id string) error {
		if id == "" {
			return nil
		}
		if ids[id] {
			return fmt.Errorf("line %d: id %q is used twice", n, id)
		}
		ids[id] = true
		return nil
	}
	for sc.Scan() {
		n++
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		kind, rest, _ := strings.Cut(line, "|")
		var last *Item
		if len(spec.Items) > 0 {
			last = &spec.Items[len(spec.Items)-1]
		}
		needItem := func() error {
			if last == nil {
				return fmt.Errorf("line %d: %s comes before any item", n, kind)
			}
			return nil
		}
		switch kind {
		case "title":
			spec.Title = rest
		case "focus":
			spec.Focus = rest
		case "status":
			f := fields(rest, 3)
			lv, err := parseLevel(f[2])
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", n, err)
			}
			spec.Status = append(spec.Status, Status{Label: f[0], Value: f[1], Level: lv})
		case "item":
			f := fields(rest, 3)
			if f[1] == "" {
				return nil, fmt.Errorf("line %d: an item needs a label", n)
			}
			if err := addID(f[0]); err != nil {
				return nil, err
			}
			spec.Items = append(spec.Items, Item{ID: f[0], Label: f[1], Hint: f[2]})
		case "text":
			if err := needItem(); err != nil {
				return nil, err
			}
			last.Text = append(last.Text, rest)
		case "card":
			if err := needItem(); err != nil {
				return nil, err
			}
			f := fields(rest, 3)
			lv, err := parseLevel(f[2])
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", n, err)
			}
			last.Cards = append(last.Cards, Card{Label: f[0], Value: f[1], Level: lv})
		case "action":
			if err := needItem(); err != nil {
				return nil, err
			}
			f := fields(rest, 3)
			if f[0] == "" || f[1] == "" {
				return nil, fmt.Errorf("line %d: an action needs an id and a label", n)
			}
			if err := addID(f[0]); err != nil {
				return nil, err
			}
			last.Actions = append(last.Actions, Action{ID: f[0], Label: f[1], Hint: f[2]})
		default:
			return nil, fmt.Errorf("line %d: unknown entry %q", n, kind)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(spec.Items) == 0 {
		return nil, fmt.Errorf("the menu has no items")
	}
	for _, it := range spec.Items {
		if it.ID != "" && len(it.Actions) > 0 {
			return nil, fmt.Errorf("item %q has an id and actions: give it one or the other", it.Label)
		}
	}
	return spec, nil
}

// fields splits s at "|" into exactly n fields; the last one keeps any further "|".
func fields(s string, n int) []string {
	f := strings.SplitN(s, "|", n)
	for len(f) < n {
		f = append(f, "")
	}
	return f
}
