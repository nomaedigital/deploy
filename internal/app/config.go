package app

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"gopkg.in/yaml.v3"
)

type deployConfig struct {
	Version   int                       `yaml:"version"`
	Discovery discoveryConfig           `yaml:"discovery"`
	Rules     []discoveryRule           `yaml:"rules"`
	Targets   map[string]targetOverride `yaml:"targets"`
	Groups    map[string]groupConfig    `yaml:"groups"`
}

type discoveryConfig struct {
	Scripts scriptDiscoveryConfig `yaml:"scripts"`
	Vercel  bool                  `yaml:"vercel"`
}

type scriptDiscoveryConfig struct {
	Enabled bool     `yaml:"enabled"`
	Include []string `yaml:"include"`
	Exclude []string `yaml:"exclude"`
}

type discoveryRule struct {
	Match    string   `yaml:"match"`
	Label    string   `yaml:"label"`
	Checks   []Check  `yaml:"checks"`
	Requires []string `yaml:"requires"`
	Risk     Risk     `yaml:"risk"`
	Hidden   *bool    `yaml:"hidden"`
}

type targetOverride struct {
	Label    string   `yaml:"label"`
	Aliases  []string `yaml:"aliases"`
	Hidden   *bool    `yaml:"hidden"`
	Risk     Risk     `yaml:"risk"`
	Checks   []Check  `yaml:"checks"`
	Requires []string `yaml:"requires"`
	Cwd      string   `yaml:"cwd"`
	Command  []string `yaml:"command"`
}

type groupConfig struct {
	Label   string   `yaml:"label"`
	Targets []string `yaml:"targets"`
}

func defaultConfig() deployConfig {
	return deployConfig{
		Version: 1,
		Discovery: discoveryConfig{
			Vercel: true,
			Scripts: scriptDiscoveryConfig{
				Enabled: true,
				Include: []string{"deploy*.sh", "**/deploy*.sh"},
			},
		},
		Targets: map[string]targetOverride{},
		Groups:  map[string]groupConfig{},
	}
}

func loadConfig(root string) (deployConfig, string, error) {
	path := filepath.Join(root, ".deploy.yaml")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return defaultConfig(), path, nil
	}
	if err != nil {
		return deployConfig{}, path, err
	}
	config := defaultConfig()
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&config); err != nil {
		return deployConfig{}, path, fmt.Errorf("parse %s: %w", path, err)
	}
	if config.Version != 1 {
		return deployConfig{}, path, fmt.Errorf("%s must declare version: 1", path)
	}
	if config.Targets == nil {
		config.Targets = map[string]targetOverride{}
	}
	if config.Groups == nil {
		config.Groups = map[string]groupConfig{}
	}
	if len(config.Discovery.Scripts.Include) == 0 {
		config.Discovery.Scripts.Include = []string{"deploy*.sh", "**/deploy*.sh"}
	}
	for _, pattern := range append(append([]string(nil), config.Discovery.Scripts.Include...), config.Discovery.Scripts.Exclude...) {
		if _, err := doublestar.Match(pattern, "validate"); err != nil {
			return deployConfig{}, path, fmt.Errorf("invalid discovery glob %q: %w", pattern, err)
		}
	}
	for index, rule := range config.Rules {
		if rule.Match == "" {
			return deployConfig{}, path, fmt.Errorf("rule %d must define match", index+1)
		}
		if _, err := doublestar.Match(rule.Match, "validate"); err != nil {
			return deployConfig{}, path, fmt.Errorf("rule %d has invalid match %q: %w", index+1, rule.Match, err)
		}
		if rule.Risk != "" && rule.Risk != RiskNormal && rule.Risk != RiskHigh {
			return deployConfig{}, path, fmt.Errorf("rule %d has invalid risk %q", index+1, rule.Risk)
		}
		if err := validateChecks(rule.Checks); err != nil {
			return deployConfig{}, path, fmt.Errorf("rule %d: %w", index+1, err)
		}
	}
	return config, path, nil
}

func applyConfig(catalog *Catalog, config deployConfig) error {
	for id, override := range config.Targets {
		target, exists := catalog.Targets[id]
		if !exists {
			if len(override.Command) == 0 {
				return fmt.Errorf(".deploy.yaml overrides unknown target %q without command", id)
			}
			if override.Cwd == "" {
				return fmt.Errorf("explicit target %q must define cwd", id)
			}
			workingDir, err := resolveWithinRoot(catalog.Root, override.Cwd)
			if err != nil {
				return fmt.Errorf("explicit target %q: %w", id, err)
			}
			target = &Target{
				ID: id, Label: id, Project: ".", Kind: KindScript, Risk: RiskNormal,
				WorkingDir: workingDir, Command: append([]string(nil), override.Command...),
			}
			if err := addTarget(catalog, target); err != nil {
				return err
			}
		}
		if override.Label != "" {
			target.Label = override.Label
		}
		if override.Cwd != "" {
			workingDir, err := resolveWithinRoot(catalog.Root, override.Cwd)
			if err != nil {
				return fmt.Errorf("target %q: %w", id, err)
			}
			target.WorkingDir = workingDir
		}
		if len(override.Command) > 0 {
			target.Command = append([]string(nil), override.Command...)
		}
		if override.Risk != "" && override.Risk != RiskNormal && override.Risk != RiskHigh {
			return fmt.Errorf("target %q has invalid risk %q", id, override.Risk)
		}
		if override.Risk != "" {
			target.Risk = override.Risk
		}
		if override.Hidden != nil {
			target.Hidden = *override.Hidden
		}
		if err := validateChecks(override.Checks); err != nil {
			return fmt.Errorf("target %q: %w", id, err)
		}
		target.Checks = mergeChecks(target.Checks, override.Checks)
		target.Requires = mergeStrings(target.Requires, override.Requires)
		for _, alias := range override.Aliases {
			if alias == "" {
				return fmt.Errorf("target %q has an empty alias", id)
			}
			if _, exists := catalog.Targets[alias]; exists {
				return fmt.Errorf("alias %q for %q conflicts with a target ID", alias, id)
			}
			if existing, exists := catalog.Aliases[alias]; exists {
				return fmt.Errorf("alias %q for %q already belongs to %q", alias, id, existing)
			}
			catalog.Aliases[alias] = id
			target.Aliases = append(target.Aliases, alias)
		}
	}
	for id, configured := range config.Groups {
		if id == "" || len(configured.Targets) == 0 {
			return fmt.Errorf("group %q must have at least one target", id)
		}
		if _, exists := catalog.Targets[id]; exists {
			return fmt.Errorf("group %q conflicts with a target ID", id)
		}
		group := &Group{ID: id, Label: configured.Label, Targets: configured.Targets, Risk: RiskNormal}
		if group.Label == "" {
			group.Label = id
		}
		for _, targetID := range group.Targets {
			target, ok := catalog.Targets[targetID]
			if !ok {
				return fmt.Errorf("group %q references unknown canonical target %q", id, targetID)
			}
			if target.Risk == RiskHigh {
				group.Risk = RiskHigh
			}
		}
		catalog.Groups[id] = group
	}
	return nil
}

func resolveWithinRoot(root, relative string) (string, error) {
	if filepath.IsAbs(relative) {
		return "", fmt.Errorf("cwd must be repository-relative")
	}
	resolved := filepath.Clean(filepath.Join(root, relative))
	rel, err := filepath.Rel(root, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("cwd %q escapes the repository", relative)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("cwd %q: %w", relative, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("cwd %q is not a directory", relative)
	}
	return resolved, nil
}

func validateChecks(checks []Check) error {
	for _, check := range checks {
		switch check {
		case CheckAWS, CheckDocker, CheckSAM, CheckVercel:
		default:
			return fmt.Errorf("unknown check %q", check)
		}
	}
	return nil
}

func mergeChecks(existing, additional []Check) []Check {
	seen := map[Check]bool{}
	merged := make([]Check, 0, len(existing)+len(additional))
	for _, check := range append(existing, additional...) {
		if !seen[check] {
			seen[check] = true
			merged = append(merged, check)
		}
	}
	return merged
}

func mergeStrings(existing, additional []string) []string {
	seen := map[string]bool{}
	merged := make([]string, 0, len(existing)+len(additional))
	for _, value := range append(existing, additional...) {
		if value != "" && !seen[value] {
			seen[value] = true
			merged = append(merged, value)
		}
	}
	return merged
}
