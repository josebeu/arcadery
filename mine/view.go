package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// panView puts Pan's terminal back in the layout. Herdr takes a terminal's block out when
// the terminal ends, and a mod can't send a layout this deep back itself.
func panView() error {
	path := filepath.Join(mineDir(), "..", "layouts", "arcadery.json")
	text, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var root map[string]any
	if err := json.Unmarshal(text, &root); err != nil {
		return err
	}
	termName := livePanTerminal()
	if termName == "" {
		termName = "pan"
	}
	changed, err := addPan(root, termName)
	if err != nil || !changed {
		return err
	}
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(path, append(out, '\n'), 0o644)
}

func addPan(root map[string]any, termName string) (bool, error) {
	if termName == "" {
		termName = "pan"
	}
	if existing := find(root, "pan-terminal"); existing != nil {
		if content, ok := existing["content"].(map[string]any); ok {
			if cur, _ := content["terminal"].(string); cur != termName {
				content["terminal"] = termName
				return true, nil
			}
		}
		return false, nil
	}
	view := find(root, "pan-view")
	if view == nil {
		stage := find(root, "stage")
		if stage == nil {
			return false, errors.New("the layout has no stage to put Pan in")
		}
		glass := skins["umbra"].session
		if main := find(root, "main"); main != nil {
			if color, ok := main["background"].(string); ok {
				glass = color
			}
		}
		view = map[string]any{"id": "pan-view", "type": "column", "resizable": false, "background": glass, "children": []any{map[string]any{
			"id": "pan-head", "type": "block", "size": map[string]any{"px": 52},
			"content": map[string]any{"mod": "arcadery", "props": map[string]any{"part": "pan-head"}},
		}}}
		add(stage, view)
	}
	target := find(root, "pan-body")
	if target == nil {
		target = view
	}
	add(target, map[string]any{"id": "pan-terminal", "type": "block",
		"content": map[string]any{"terminal": termName}})
	return true, nil
}

func add(parent, child map[string]any) {
	children, _ := parent["children"].([]any)
	parent["children"] = append(children, child)
}

func find(n map[string]any, id string) map[string]any {
	if n["id"] == id {
		return n
	}
	children, _ := n["children"].([]any)
	for _, c := range children {
		if c, ok := c.(map[string]any); ok {
			if hit := find(c, id); hit != nil {
				return hit
			}
		}
	}
	return nil
}
