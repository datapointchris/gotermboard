package gotermboard

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// boundTabKey is a key that goes to one tab from any tab, which BindTabKeys binds.
type boundTabKey struct {
	key string
	at  int
}

// BindTabKeys binds each key to go to the tab it names, from any tab, so a program can take the
// keys from a config file that its reader edits. It refuses a tab that no Tabs holds, and a key
// that the table, the tabs or any tab's board already binds, then binds the rest. The palette
// shows each tab's key beside its name, and the ? overlay lists it.
func (t *Tabs) BindTabKeys(keys map[string]string) error {
	var faults []string
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		name := keys[key]
		at := slices.Index(t.names, name)
		if at < 0 {
			faults = append(faults, fmt.Sprintf("tab key %s names no tab %q, and the tabs are %s", key, name, strings.Join(t.names, ", ")))
			continue
		}
		if taken := t.keyTaken(key); taken != "" {
			faults = append(faults, fmt.Sprintf("tab key %s is left unbound, because %s binds it", key, taken))
			continue
		}
		t.tabKeys = append(t.tabKeys, boundTabKey{key: key, at: at})
	}
	t.hostActions()
	if len(faults) > 0 {
		return fmt.Errorf("%s", strings.Join(faults, "; "))
	}
	return nil
}

// keyTaken names what already binds key: the table, the tabs, or the board of a tab, which would
// each hide a tab key or lose its own key to it.
func (t *Tabs) keyTaken(key string) string {
	if key == "esc" || slices.Contains(TableKeys(), key) {
		return "the table"
	}
	if slices.Contains(t.Keys(), key) {
		return "the tabs"
	}
	for i, model := range t.models {
		keyed, ok := model.board.(Keyed)
		if !ok {
			continue
		}
		for _, action := range keyed.Actions() {
			if slices.Contains(action.Keys, key) {
				return "the " + t.names[i] + " tab"
			}
		}
	}
	return ""
}

// tabKeyActions are the keys BindTabKeys bound, which join each view's one action table.
func (t *Tabs) tabKeyActions() []Action {
	actions := make([]Action, 0, len(t.tabKeys))
	for _, bound := range t.tabKeys {
		actions = append(actions, Action{Keys: []string{bound.key}, Label: "go to the " + t.names[bound.at] + " tab", Run: t.goToTab(bound.at)})
	}
	return actions
}

// keysFor is each key BindTabKeys bound to the tab at, for the palette to show.
func (t *Tabs) keysFor(at int) string {
	var keys []string
	for _, bound := range t.tabKeys {
		if bound.at == at {
			keys = append(keys, bound.key)
		}
	}
	return strings.Join(keys, " ")
}

// goToTab shows the tab at, as a click on its name does, which forgets the way back.
func (t *Tabs) goToTab(at int) func(*Model) tea.Cmd {
	return func(*Model) tea.Cmd {
		if at == t.at {
			return nil
		}
		t.forgetBack()
		return t.show(at)
	}
}

// SayFault puts err on the footer of the tab showing until the next key, as a theme file that
// will not read is said. A nil err says nothing.
func (t *Tabs) SayFault(err error) {
	if err != nil {
		t.active().said = strings.ReplaceAll(err.Error(), "\n", "; ")
	}
}
