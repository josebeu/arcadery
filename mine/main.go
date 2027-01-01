// arcadery: the native helper of Arcadery. It collects each agent's usage limits
// into ~/.cache/mine/<agent>.json, one shape for all, which the mod watches.
//
//	arcadery claude       Claude Code's status line: reads its JSON on stdin, prints a line
//	arcadery agy          Antigravity's status line, the same way
//	arcadery codex        reads the limits out of Codex's newest sessions
//	arcadery grok         reads the plan limit from `grok usage --json`
//	arcadery elsewhere    lists the agents of Orca, Codex and Antigravity (reads only)
//	arcadery prompts      reports average prompt size sent to each harness as JSON
//	arcadery lead <name>  runs a project's shepherd (mine/leads/<name>)
//	arcadery pan          starts Pan, the always-on session, unless he is running
//	arcadery on <agent>   moves Pan and the shepherds to claude, agy (Antigravity), codex, grok or opencode
//	arcadery mode <way>   how every version starts, in all projects: barrage, flock or solo (alone, it prints it)
//	arcadery ask ...      puts a decision with options to the person (run alone, it says how)
//	arcadery paint ...    fits the window's picture and glass to the theme (the mod runs it)
//	arcadery roadmap ...  checks and changes a project's roadmap.json (`arcadery roadmap` lists how)
//	arcadery workflow ... carries a ready version through build, review and test (run alone, it says how)
//	arcadery preview ...  shows a checkout's panel in a second window for a moment, and pictures it (run alone, it says how)
//	arcadery version      prints the compiled build version (from -ldflags or "dev")
//	arcadery update       checks for, installs (SHA-256 verified), or rolls back Arcadery releases
//	arcadery export-clean <dir>  creates a standalone clean shareable git repo (no personal data or Herdr-shipped files)
//	arcadery check-clean [dir]   verifies tracked files contain no private paths, personal data, secrets, or Herdr-shipped files
//	arcadery docs-check [dir]    verifies docs structure, kebab-case naming, relative links, anchors, and media limits
//	arcadery open <url>   opens an http(s) URL (or --app <name> on macOS)
//	arcadery list-leads   lists mine/leads/*/lead.json as JSON
//	arcadery list-asks    lists mine/asks/*.json as JSON
//	arcadery connect      makes the first two the status lines of Claude Code and Antigravity
//	arcadery disconnect   puts back whatever was there before
//
// Build (the mv matters: Pan runs the old file, which must not change under him):
//
//	cd ~/.config/herdr-app/mine && go test ./... && go build -trimpath -ldflags="-s -w -X main.buildVersion=$(git describe --tags --always 2>/dev/null || echo dev)" -o bin/new . && mv bin/new bin/arcadery && ln -sf arcadery bin/jackery
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var buildVersion = "dev"

func main() {
	// Preview stand-in binaries are copies of arcadery named hc or stand-in-shepherd.
	if len(os.Args) > 0 {
		base := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
		switch base {
		case "hc":
			os.Exit(previewHC(os.Args[1:]))
		case "stand-in-shepherd":
			if err := previewShepherd(os.Args[1:]); err != nil {
				fmt.Fprintln(os.Stderr, "arcadery:", err)
				os.Exit(1)
			}
			return
		}
	}
	if os.Getenv("ARCADERY_PREVIEW_GUARD") == "1" {
		if err := previewGuardCheck(os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, "arcadery:", err)
			os.Exit(1)
		}
	}
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "claude":
		in, _ := io.ReadAll(os.Stdin)
		fmt.Println(claudeLine(in, time.Now()))
		forward(in)
	case "agy":
		in, _ := io.ReadAll(os.Stdin)
		fmt.Println(agyLine(in, time.Now()))
	case "codex":
		err = codex()
	case "grok":
		err = grokUsage()
	case "pan", "jack": // deprecated alias: jack
		err = pan()
	case "lead":
		err = leadRun(os.Args[2:])
	case "on":
		err = on(os.Args[2:])
	case "mode":
		err = mode(os.Args[2:])
	case "dynamic":
		err = dynamicCmd(os.Args[2:])
	case "ask":
		err = askRun(os.Args[2:])
	case "answer":
		err = answerRun(os.Args[2:])
	case "paint":
		err = paint(os.Args[2:])
	case "roadmap":
		err = roadmap(os.Args[2:])
	case "steps":
		err = stepsRun(os.Args[2:])
	case "init":
		err = initCmd(os.Args[2:])
	case "setup-status":
		err = setupStatusCmd(os.Args[2:])
	case "automap-run":
		err = automapRunCmd(os.Args[2:])
	case "automap-cancel":
		err = automapCancelCmd(os.Args[2:])
	case "workflow":
		err = workflowRun(os.Args[2:])
	case "flow":
		err = flowRun(os.Args[2:])
	case "pan-run", "jack-run": // deprecated alias: jack-run
		err = panRun()
	case "field":
		err = field(os.Args[2:])
	case "pan-restart", "jack-restart": // deprecated alias: jack-restart
		err = panRestart(os.Args[2:])
	case "pan-view", "jack-view": // deprecated alias: jack-view
		err = panView()
	case "pan-guard", "jack-guard": // deprecated alias: jack-guard
		err = panGuard(os.Stdin, os.Stdout)
	case "elsewhere":
		err = elsewhere()
	case "prompts":
		err = promptsCmd(os.Args[2:])
	case "preview":
		err = previewRun(os.Args[2:])
	case "version":
		fmt.Println(buildVersion)
	case "update":
		err = updateCmd(os.Args[2:])
	case "export-clean":
		err = exportCleanCmd(os.Args[2:])
	case "check-clean":
		err = checkCleanCmd(os.Args[2:])
	case "docs-check":
		err = docsCheckCmd(os.Args[2:])
	case "evidence":
		err = evidenceCmd(os.Args[2:], os.Stdout)
	case "open":
		err = openCmd(os.Args[2:])
	case "list-leads":
		err = listLeadsCmd(os.Stdout)
	case "list-asks":
		err = listAsksCmd(os.Stdout)
	case "_preview-hc":
		os.Exit(previewHC(os.Args[2:]))
	case "_preview-shepherd":
		err = previewShepherd(os.Args[2:])
	case "_preview-sleep":
		err = previewSleep(os.Args[2:])
	case "_preview-ready":
		err = previewReady(os.Args[2:])
	case "connect":
		err = connect()
	case "disconnect":
		err = disconnect()
	default:
		err = fmt.Errorf("usage: arcadery claude | agy | codex | grok | elsewhere | prompts | pan | lead | on | mode | dynamic | ask | answer | paint | roadmap | steps | init | setup-status | automap-run | automap-cancel | workflow | flow | preview | version | update | export-clean | check-clean | docs-check | evidence | open | list-leads | list-asks | connect | disconnect")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "arcadery:", err)
		os.Exit(1)
	}
}
