package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	dynamicWorkflowsField    = "dynamicWorkflows"
	dynamicWorkflowAllowLine = "Dynamic workflows are allowed for this version: you may use a workflow for build pieces that share no files."
)

func dynamicFile() string { return filepath.Join(mineDir(), "dynamic-workflows") }

// dynamicEnabled reports whether global Claude Code dynamic workflows are turned on.
// A missing, unreadable, or unrecognized file means off.
func dynamicEnabled() bool {
	text, err := os.ReadFile(dynamicFile())
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(text)) == "on"
}

// dynamicCmd is `arcadery dynamic [on|off]`: prints the current setting or updates mine/dynamic-workflows.
func dynamicCmd(args []string) error {
	switch len(args) {
	case 0:
		if dynamicEnabled() {
			fmt.Println("on")
		} else {
			fmt.Println("off")
		}
		return nil
	case 1:
		if args[0] != "on" && args[0] != "off" {
			return errors.New("usage: arcadery dynamic [on|off]")
		}
		if err := os.MkdirAll(filepath.Dir(dynamicFile()), 0o755); err != nil {
			return err
		}
		if err := replaceFile(dynamicFile(), []byte(args[0]+"\n"), 0o644); err != nil {
			return err
		}
		fmt.Println(args[0])
		return nil
	default:
		return errors.New("usage: arcadery dynamic [on|off]")
	}
}

func projectBuildAllowsDynamic(folder string) bool {
	if folder == "" {
		return true
	}
	cfg, err := loadProjectConfig(folder)
	if err != nil {
		return true
	}
	if sc, ok := cfg.Steps["build"]; ok && strings.TrimSpace(sc.Parallel) == "off" {
		return false
	}
	return true
}

func allowDynamicWorkflow(folder string) bool {
	return dynamicEnabled() && runsOn() == claude && projectBuildAllowsDynamic(folder)
}
