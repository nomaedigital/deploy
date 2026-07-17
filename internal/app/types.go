package app

import (
	"fmt"
	"sort"
	"strings"
)

type Kind string

const (
	KindScript Kind = "script"
	KindVercel Kind = "vercel"
)

type Risk string

const (
	RiskNormal Risk = "normal"
	RiskHigh   Risk = "high"
)

type Check string

const (
	CheckAWS    Check = "aws"
	CheckDocker Check = "docker"
	CheckSAM    Check = "sam"
	CheckVercel Check = "vercel"
)

type VercelLink struct {
	ProjectID string `json:"projectId"`
	OrgID     string `json:"orgId"`
}

type Target struct {
	ID          string
	Aliases     []string
	Label       string
	Project     string
	Kind        Kind
	Risk        Risk
	Checks      []Check
	Requires    []string
	WorkingDir  string
	Command     []string
	SourcePath  string
	Vercel      *VercelLink
	Unavailable string
	Hidden      bool
}

func (t Target) Title() string {
	return t.Project + " · " + t.Label
}

func (t Target) FilterValue() string {
	return strings.Join(append([]string{t.ID, t.Project, t.Label, string(t.Kind)}, t.Aliases...), " ")
}

func (t Target) CommandString() string {
	return strings.Join(t.Command, " ")
}

func (t Target) HasCheck(check Check) bool {
	for _, configured := range t.Checks {
		if configured == check {
			return true
		}
	}
	return false
}

func (t Target) RequiredCommands() []string {
	set := map[string]bool{}
	if len(t.Command) > 0 {
		set[t.Command[0]] = true
	}
	for _, command := range t.Requires {
		set[command] = true
	}
	for _, check := range t.Checks {
		switch check {
		case CheckAWS:
			set["aws"] = true
		case CheckDocker:
			set["docker"] = true
		case CheckSAM:
			set["sam"] = true
			set["aws"] = true
		case CheckVercel:
			set["vercel"] = true
		}
	}
	commands := make([]string, 0, len(set))
	for command := range set {
		commands = append(commands, command)
	}
	sort.Strings(commands)
	return commands
}

type Group struct {
	ID      string
	Label   string
	Targets []string
	Risk    Risk
}

func (g Group) Title() string { return "group · " + g.Label }

type Catalog struct {
	Root       string
	Targets    map[string]*Target
	Aliases    map[string]string
	Groups     map[string]*Group
	Warnings   []string
	ConfigPath string
}

func (c *Catalog) Resolve(id string) (*Target, *Group, error) {
	if target, ok := c.Targets[id]; ok {
		return target, nil, nil
	}
	if canonical, ok := c.Aliases[id]; ok {
		return c.Targets[canonical], nil, nil
	}
	if group, ok := c.Groups[id]; ok {
		return nil, group, nil
	}
	return nil, nil, fmt.Errorf("unknown deployment target %q", id)
}

func (c *Catalog) VisibleItems(showHidden bool) []CatalogItem {
	items := make([]CatalogItem, 0, len(c.Targets)+len(c.Groups))
	for _, target := range c.Targets {
		if !target.Hidden || showHidden {
			items = append(items, CatalogItem{Target: target})
		}
	}
	for _, group := range c.Groups {
		items = append(items, CatalogItem{Group: group})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID() < items[j].ID() })
	return items
}

type CatalogItem struct {
	Target *Target
	Group  *Group
}

func (i CatalogItem) ID() string {
	if i.Target != nil {
		return i.Target.ID
	}
	return i.Group.ID
}

func (i CatalogItem) FilterValue() string {
	if i.Target != nil {
		return i.Target.FilterValue()
	}
	return strings.Join(append([]string{i.Group.ID, i.Group.Label, "group"}, i.Group.Targets...), " ")
}
