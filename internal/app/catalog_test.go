package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestBuildCatalogDiscoversScriptsAndVercel(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "services", "api", "deploy-api.sh"), "#!/bin/bash\necho api\n")
	writeFile(t, filepath.Join(root, "apps", "site", ".vercel", "project.json"), `{"projectId":"project_demo","orgId":"team_demo"}`)
	writeFile(t, filepath.Join(root, "apps", "site", "deploy.sh"), "#!/bin/zsh\nvercel --prod\n")
	writeFile(t, filepath.Join(root, "apps", "feed", "deploy.sh"), "echo feed\n")
	writeFile(t, filepath.Join(root, "node_modules", "ignored", "deploy.sh"), "echo ignored\n")
	writeFile(t, filepath.Join(root, ".deploy.yaml"), `version: 1
rules:
  - match: "services/**/deploy*.sh"
    checks: [aws, sam]
    risk: high
    requires: [zip]
targets:
  "script:services/api/deploy-api":
    label: "API"
    aliases: ["demo:api"]
  "vercel:apps/site":
    aliases: ["demo:web"]
groups:
  "demo:app":
    label: "Demo app"
    targets:
      - "script:services/api/deploy-api"
      - "vercel:apps/site"
`)

	catalog, err := buildCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Targets) != 3 {
		t.Fatalf("expected 3 targets, got %d: %#v", len(catalog.Targets), catalog.Targets)
	}
	api := catalog.Targets["script:services/api/deploy-api"]
	if api == nil || api.Command[0] != "/bin/bash" || api.Risk != RiskHigh || !api.HasCheck(CheckAWS) || !api.HasCheck(CheckSAM) {
		t.Fatalf("unexpected API target: %#v", api)
	}
	if !reflect.DeepEqual(api.Requires, []string{"zip"}) {
		t.Fatalf("unexpected requirements: %#v", api.Requires)
	}
	web := catalog.Targets["vercel:apps/site"]
	if web == nil || web.Command[0] != "/bin/zsh" || web.SourcePath == "" || web.Vercel.ProjectID != "project_demo" {
		t.Fatalf("expected script-backed Vercel target, got %#v", web)
	}
	if _, duplicate := catalog.Targets["script:apps/site/deploy"]; duplicate {
		t.Fatal("linked Vercel deploy.sh must not create a duplicate target")
	}
	if feed := catalog.Targets["script:apps/feed/deploy"]; feed == nil || feed.Command[0] != "/bin/sh" {
		t.Fatalf("expected standalone script target, got %#v", feed)
	}
	resolved, _, err := catalog.Resolve("demo:api")
	if err != nil || resolved != api {
		t.Fatalf("alias resolution failed: %#v, %v", resolved, err)
	}
	_, group, err := catalog.Resolve("demo:app")
	if err != nil || group == nil || group.Risk != RiskHigh {
		t.Fatalf("group resolution failed: %#v, %v", group, err)
	}
}

func TestExplicitTargetAndDiscoveryControls(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "ops", ".keep"), "")
	writeFile(t, filepath.Join(root, "ignored", "deploy.sh"), "echo ignored\n")
	writeFile(t, filepath.Join(root, ".deploy.yaml"), `version: 1
discovery:
  scripts:
    enabled: false
  vercel: false
targets:
  "release:manual":
    label: "Manual release"
    cwd: ops
    command: [make, release]
    checks: [docker]
`)
	catalog, err := buildCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	target := catalog.Targets["release:manual"]
	if len(catalog.Targets) != 1 || target == nil || target.CommandString() != "make release" || !target.HasCheck(CheckDocker) {
		t.Fatalf("unexpected explicit target: %#v", target)
	}
}

func TestMalformedVercelMetadataIsUnavailable(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "app", ".vercel", "project.json"), `{not-json}`)
	catalog, err := buildCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	target := catalog.Targets["vercel:app"]
	if target == nil || !strings.Contains(target.Unavailable, "invalid Vercel link") {
		t.Fatalf("expected unavailable target, got %#v", target)
	}
}

func TestManifestValidation(t *testing.T) {
	tests := map[string]string{
		"unknown field":  "version: 1\nunknown: true\n",
		"unknown target": "version: 1\ntargets:\n  missing:\n    hidden: true\n",
		"bad check":      "version: 1\nrules:\n  - match: '**'\n    checks: [kubernetes]\n",
		"escaping cwd":   "version: 1\ntargets:\n  manual:\n    cwd: ../outside\n    command: [echo, no]\n",
	}
	for name, manifest := range tests {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, filepath.Join(root, ".deploy.yaml"), manifest)
			if _, err := buildCatalog(root); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestShellCommandHonorsSupportedShebangs(t *testing.T) {
	root := t.TempDir()
	tests := []struct {
		name    string
		content string
		want    []string
	}{
		{"bash", "#!/bin/bash -e\necho ok\n", []string{"/bin/bash", "-e"}},
		{"env-zsh", "#!/usr/bin/env zsh\necho ok\n", []string{"/usr/bin/env", "zsh"}},
		{"none", "echo ok\n", []string{"/bin/sh"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(root, test.name+".sh")
			writeFile(t, path, test.content)
			got := shellCommand(path)
			if !reflect.DeepEqual(got[:len(test.want)], test.want) || got[len(got)-1] != path {
				t.Fatalf("shellCommand() = %#v", got)
			}
		})
	}
}

func TestHistoryRoundTripAndPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	t.Setenv("DEPLOY_HISTORY_PATH", path)
	entry := HistoryEntry{TargetID: "demo:web", StartedAt: time.Now().UTC(), FinishedAt: time.Now().UTC(), ExitCode: 0}
	if err := appendHistory(entry); err != nil {
		t.Fatal(err)
	}
	entries, err := loadHistory()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].TargetID != entry.TargetID {
		t.Fatalf("unexpected history: %#v", entries)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("history file is too permissive: %o", info.Mode().Perm())
	}
}

func TestFindRootPrefersNearestManifest(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".git", "HEAD"), "ref: refs/heads/main\n")
	nestedRepo := filepath.Join(root, "packages", "app")
	writeFile(t, filepath.Join(nestedRepo, ".deploy.yaml"), "version: 1\n")
	start := filepath.Join(nestedRepo, "src")
	if err := os.MkdirAll(start, 0o755); err != nil {
		t.Fatal(err)
	}
	got, ok := findRootFrom(start)
	if !ok || got != nestedRepo {
		t.Fatalf("findRootFrom() = %q, %v", got, ok)
	}
}

func TestConfirmDefaultsToNo(t *testing.T) {
	for input, want := range map[string]bool{"\n": false, "n\n": false, "y\n": true, "YES\n": true} {
		got, err := confirm(strings.NewReader(input), &strings.Builder{})
		if err != nil || got != want {
			t.Fatalf("confirm(%q) = %v, %v", input, got, err)
		}
	}
}

func TestExitCodePreservesChildStatus(t *testing.T) {
	command := exec.Command("sh", "-c", "exit 42")
	err := command.Run()
	if ExitCode(err) != 42 {
		t.Fatalf("ExitCode() = %d", ExitCode(err))
	}
	if ExitCode(errors.New("ordinary failure")) != 1 {
		t.Fatal("ordinary errors must exit 1")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
