package app

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

var prunedDirectories = map[string]bool{
	".aws-sam":     true,
	".git":         true,
	".next":        true,
	"build":        true,
	"dist":         true,
	"node_modules": true,
	"vendor":       true,
}

func buildCatalog(root string) (*Catalog, error) {
	config, configPath, err := loadConfig(root)
	if err != nil {
		return nil, err
	}
	catalog := &Catalog{
		Root: root, Targets: map[string]*Target{}, Aliases: map[string]string{}, Groups: map[string]*Group{}, ConfigPath: configPath,
	}
	if config.Discovery.Scripts.Enabled {
		if err := discoverScripts(catalog, config); err != nil {
			return nil, err
		}
	}
	if config.Discovery.Vercel {
		if err := discoverVercel(catalog, config); err != nil {
			return nil, err
		}
	}
	if err := applyConfig(catalog, config); err != nil {
		return nil, err
	}
	for _, target := range catalog.Targets {
		if target.Unavailable != "" {
			continue
		}
		for _, command := range target.RequiredCommands() {
			if !commandAvailable(target, command) {
				target.Unavailable = "required command not found: " + command
				break
			}
		}
	}
	return catalog, nil
}

func shouldPrune(entry fs.DirEntry) bool {
	return entry.IsDir() && prunedDirectories[entry.Name()]
}

func discoverScripts(catalog *Catalog, config deployConfig) error {
	return filepath.WalkDir(catalog.Root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if shouldPrune(entry) {
			return filepath.SkipDir
		}
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "deploy") || !strings.HasSuffix(entry.Name(), ".sh") {
			return nil
		}
		rel := relativePath(catalog.Root, path)
		if !matchesDiscovery(rel, config.Discovery.Scripts) {
			return nil
		}
		// A linked Vercel project's deploy.sh may contain required build or migration
		// steps. It is represented by the Vercel target and remains authoritative.
		if entry.Name() == "deploy.sh" && fileExists(filepath.Join(filepath.Dir(path), ".vercel", "project.json")) {
			return nil
		}
		target := &Target{
			ID:         "script:" + strings.TrimSuffix(rel, ".sh"),
			Label:      humanize(strings.TrimPrefix(strings.TrimSuffix(filepath.Base(path), ".sh"), "deploy-")),
			Project:    relativePath(catalog.Root, filepath.Dir(path)),
			Kind:       KindScript,
			Risk:       RiskNormal,
			WorkingDir: filepath.Dir(path),
			SourcePath: path,
			Command:    shellCommand(path),
		}
		applyRules(target, rel, config.Rules)
		return addTarget(catalog, target)
	})
}

func discoverVercel(catalog *Catalog, config deployConfig) error {
	type candidate struct {
		dir       string
		link      *VercelLink
		linkError string
	}
	candidates := map[string]*candidate{}
	err := filepath.WalkDir(catalog.Root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if shouldPrune(entry) {
			return filepath.SkipDir
		}
		if entry.IsDir() || filepath.Base(path) != "project.json" || filepath.Base(filepath.Dir(path)) != ".vercel" {
			return nil
		}
		projectDir := filepath.Dir(filepath.Dir(path))
		candidate := &candidate{dir: projectDir}
		data, err := os.ReadFile(path)
		if err != nil {
			candidate.linkError = err.Error()
		} else {
			var link VercelLink
			if err := json.Unmarshal(data, &link); err != nil || link.ProjectID == "" || link.OrgID == "" {
				if err != nil {
					candidate.linkError = err.Error()
				} else {
					candidate.linkError = "missing projectId or orgId"
				}
			} else {
				candidate.link = &link
			}
		}
		candidates[projectDir] = candidate
		return nil
	})
	if err != nil {
		return err
	}
	dirs := make([]string, 0, len(candidates))
	for dir := range candidates {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	for _, dir := range dirs {
		candidate := candidates[dir]
		rel := relativePath(catalog.Root, dir)
		target := &Target{
			ID: "vercel:" + rel, Label: "Vercel", Project: rel, Kind: KindVercel, Risk: RiskNormal,
			Checks: []Check{CheckVercel}, WorkingDir: dir, Command: []string{"vercel", "--cwd", dir, "--prod"}, Vercel: candidate.link,
		}
		deployScript := filepath.Join(dir, "deploy.sh")
		if fileExists(deployScript) {
			target.Command = shellCommand(deployScript)
			target.SourcePath = deployScript
		}
		if candidate.linkError != "" {
			target.Unavailable = "invalid Vercel link: " + candidate.linkError
		}
		applyRules(target, relativePath(catalog.Root, filepath.Join(dir, ".vercel", "project.json")), config.Rules)
		if target.SourcePath != "" {
			applyRules(target, relativePath(catalog.Root, target.SourcePath), config.Rules)
		}
		if err := addTarget(catalog, target); err != nil {
			return err
		}
	}
	return nil
}

func matchesDiscovery(rel string, config scriptDiscoveryConfig) bool {
	for _, pattern := range config.Exclude {
		if matched, _ := doublestar.Match(pattern, rel); matched {
			return false
		}
	}
	for _, pattern := range config.Include {
		if matched, _ := doublestar.Match(pattern, rel); matched {
			return true
		}
	}
	return false
}

func applyRules(target *Target, rel string, rules []discoveryRule) {
	for _, rule := range rules {
		matched, err := doublestar.Match(rule.Match, rel)
		if err != nil || !matched {
			continue
		}
		if rule.Label != "" {
			target.Label = rule.Label
		}
		if rule.Risk == RiskNormal || rule.Risk == RiskHigh {
			target.Risk = rule.Risk
		}
		if rule.Hidden != nil {
			target.Hidden = *rule.Hidden
		}
		target.Checks = mergeChecks(target.Checks, rule.Checks)
		target.Requires = mergeStrings(target.Requires, rule.Requires)
	}
}

func shellCommand(path string) []string {
	data, err := os.ReadFile(path)
	if err == nil {
		firstLine := strings.SplitN(string(data), "\n", 2)[0]
		if strings.HasPrefix(firstLine, "#!") {
			interpreter := strings.Fields(strings.TrimPrefix(firstLine, "#!"))
			if len(interpreter) > 0 {
				base := filepath.Base(interpreter[0])
				if base == "bash" || base == "zsh" || base == "sh" {
					return append(interpreter, path)
				}
				if base == "env" && len(interpreter) > 1 {
					shell := filepath.Base(interpreter[1])
					if shell == "bash" || shell == "zsh" || shell == "sh" {
						return []string{"/usr/bin/env", shell, path}
					}
				}
			}
		}
	}
	return []string{"/bin/sh", path}
}

func addTarget(catalog *Catalog, target *Target) error {
	if target.ID == "" {
		return fmt.Errorf("empty target ID for %s", target.SourcePath)
	}
	if existing, exists := catalog.Targets[target.ID]; exists {
		return fmt.Errorf("duplicate target ID %q: %s and %s", target.ID, existing.SourcePath, target.SourcePath)
	}
	catalog.Targets[target.ID] = target
	return nil
}

func relativePath(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." {
		return "."
	}
	return filepath.ToSlash(rel)
}

func humanize(value string) string {
	value = strings.TrimPrefix(value, "deploy")
	value = strings.Trim(value, "-_")
	if value == "" {
		return "Deploy"
	}
	return strings.ReplaceAll(value, "-", " ")
}
