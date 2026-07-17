package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"
)

type GitInfo struct {
	Branch     string
	Commit     string
	Dirty      bool
	DirtyFiles int
}

type AWSIdentity struct {
	Account string
	ARN     string
}

type Preflight struct {
	Git      GitInfo
	AWS      *AWSIdentity
	Warnings []string
	Target   *Target
	Group    *Group
	Targets  []*Target
}

func preflightTarget(ctx context.Context, catalog *Catalog, target *Target) (Preflight, error) {
	flight := Preflight{Target: target, Targets: []*Target{target}}
	if err := validateTargetCommands(target); err != nil {
		return flight, err
	}
	git, err := gitInfo(ctx, catalog.Root)
	if err != nil {
		return flight, err
	}
	flight.Git = git
	if target.Unavailable != "" {
		return flight, fmt.Errorf("%s is unavailable: %s", target.ID, target.Unavailable)
	}
	if target.Kind == KindVercel && target.Vercel == nil && target.SourcePath != "" {
		flight.Warnings = append(flight.Warnings, "no local .vercel/project.json; deploy.sh remains authoritative")
	}
	if requiresAWS(target) {
		identity, err := awsIdentity(ctx)
		if err != nil {
			return flight, err
		}
		flight.AWS = &identity
	}
	return flight, nil
}

func preflightGroup(ctx context.Context, catalog *Catalog, group *Group) (Preflight, error) {
	flight := Preflight{Group: group}
	git, err := gitInfo(ctx, catalog.Root)
	if err != nil {
		return flight, err
	}
	flight.Git = git
	awsNeeded := false
	for _, id := range group.Targets {
		target := catalog.Targets[id]
		if target == nil {
			return flight, fmt.Errorf("group %s references missing target %s", group.ID, id)
		}
		if err := validateTargetCommands(target); err != nil {
			return flight, err
		}
		if target.Unavailable != "" {
			return flight, fmt.Errorf("%s is unavailable: %s", target.ID, target.Unavailable)
		}
		if target.Kind == KindVercel && target.Vercel == nil && target.SourcePath != "" {
			flight.Warnings = append(flight.Warnings, target.ID+": no local .vercel/project.json")
		}
		awsNeeded = awsNeeded || requiresAWS(target)
		flight.Targets = append(flight.Targets, target)
	}
	if awsNeeded {
		identity, err := awsIdentity(ctx)
		if err != nil {
			return flight, err
		}
		flight.AWS = &identity
	}
	return flight, nil
}

func validateTargetCommands(target *Target) error {
	for _, command := range target.RequiredCommands() {
		if !commandAvailable(target, command) {
			return fmt.Errorf("%s requires %q on PATH", target.ID, command)
		}
	}
	return nil
}

func commandAvailable(target *Target, command string) bool {
	if filepath.IsAbs(command) {
		_, err := os.Stat(command)
		return err == nil
	}
	if strings.ContainsRune(command, filepath.Separator) {
		_, err := os.Stat(filepath.Join(target.WorkingDir, command))
		return err == nil
	}
	_, err := exec.LookPath(command)
	return err == nil
}

func requiresAWS(target *Target) bool {
	return target.HasCheck(CheckAWS) || target.HasCheck(CheckSAM)
}

func gitInfo(ctx context.Context, root string) (GitInfo, error) {
	branch, err := runOutput(ctx, root, "git", "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return GitInfo{}, fmt.Errorf("read Git branch: %w", err)
	}
	commit, err := runOutput(ctx, root, "git", "rev-parse", "--short", "HEAD")
	if err != nil {
		return GitInfo{}, fmt.Errorf("read Git commit: %w", err)
	}
	status, err := runOutput(ctx, root, "git", "status", "--porcelain")
	if err != nil {
		return GitInfo{}, fmt.Errorf("read Git status: %w", err)
	}
	trimmed := strings.TrimSpace(status)
	dirtyFiles := 0
	if trimmed != "" {
		dirtyFiles = len(strings.Split(trimmed, "\n"))
	}
	return GitInfo{Branch: strings.TrimSpace(branch), Commit: strings.TrimSpace(commit), Dirty: dirtyFiles > 0, DirtyFiles: dirtyFiles}, nil
}

func runOutput(ctx context.Context, dir, name string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, name, args...)
	command.Dir = dir
	output, err := command.Output()
	if err != nil {
		return "", err
	}
	return string(output), nil
}

func awsIdentity(ctx context.Context) (AWSIdentity, error) {
	output, err := runOutput(ctx, "", "aws", "sts", "get-caller-identity", "--output", "json")
	if err != nil {
		return AWSIdentity{}, fmt.Errorf("verify AWS identity: %w", err)
	}
	var raw struct {
		Account string `json:"Account"`
		ARN     string `json:"Arn"`
	}
	if err := json.Unmarshal([]byte(output), &raw); err != nil {
		return AWSIdentity{}, fmt.Errorf("parse AWS identity: %w", err)
	}
	if raw.Account == "" || raw.ARN == "" {
		return AWSIdentity{}, errors.New("AWS identity response is incomplete")
	}
	return AWSIdentity{Account: raw.Account, ARN: raw.ARN}, nil
}

func printPreflight(out io.Writer, catalog *Catalog, flight Preflight) {
	fmt.Fprintln(out, "\nProduction deployment")
	if flight.Group != nil {
		fmt.Fprintf(out, "Group:        %s\n", flight.Group.ID)
	} else {
		fmt.Fprintf(out, "Target:       %s\n", flight.Target.ID)
	}
	fmt.Fprintf(out, "Git:          %s @ %s", flight.Git.Branch, flight.Git.Commit)
	if flight.Git.Dirty {
		fmt.Fprintf(out, " (%d modified/untracked files)", flight.Git.DirtyFiles)
	}
	fmt.Fprintln(out)
	if flight.AWS != nil {
		fmt.Fprintf(out, "AWS account:  %s\nAWS ARN:      %s\n", flight.AWS.Account, flight.AWS.ARN)
	}
	for _, target := range flight.Targets {
		relDir, _ := filepath.Rel(catalog.Root, target.WorkingDir)
		fmt.Fprintf(out, "\n%s [%s]", target.Title(), target.Kind)
		if target.Risk == RiskHigh {
			fmt.Fprint(out, " ⚠ HIGH RISK")
		}
		fmt.Fprintf(out, "\nWorking dir:  %s\nCommand:      %s\n", filepath.ToSlash(relDir), target.CommandString())
		if target.Vercel != nil {
			fmt.Fprintf(out, "Vercel:       %s / %s\n", target.Vercel.OrgID, target.Vercel.ProjectID)
		}
	}
	for _, warning := range flight.Warnings {
		fmt.Fprintf(out, "Warning: %s\n", warning)
	}
}

func confirm(in io.Reader, out io.Writer) (bool, error) {
	fmt.Fprint(out, "\nContinue? [y/N] ")
	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes", nil
}

func stdinIsTTY() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}

func runTarget(ctx context.Context, catalog *Catalog, target *Target, git GitInfo, aws *AWSIdentity) error {
	started := time.Now()
	command := exec.CommandContext(ctx, target.Command[0], target.Command[1:]...)
	command.Dir = target.WorkingDir
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	err := runWithSignals(command)
	finished := time.Now()
	exitCode := 0
	if err != nil {
		exitCode = 1
		var exitError *exec.ExitError
		if errors.As(err, &exitError) {
			exitCode = exitError.ExitCode()
		}
	}
	relDir, _ := filepath.Rel(catalog.Root, target.WorkingDir)
	entry := HistoryEntry{
		TargetID: target.ID, Kind: string(target.Kind), StartedAt: started, FinishedAt: finished,
		DurationMS: finished.Sub(started).Milliseconds(), Branch: git.Branch, Commit: git.Commit,
		Dirty: git.Dirty, DirtyFiles: git.DirtyFiles, WorkingDir: filepath.ToSlash(relDir),
		Command: target.Command, ExitCode: exitCode,
	}
	if aws != nil {
		entry.AWSAccount, entry.AWSARN = aws.Account, aws.ARN
	}
	if historyErr := appendHistory(entry); historyErr != nil {
		fmt.Fprintf(os.Stderr, "warning: could not write deploy history: %v\n", historyErr)
	}
	return err
}

func runWithSignals(command *exec.Cmd) error {
	if err := command.Start(); err != nil {
		return err
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	for {
		select {
		case err := <-done:
			return err
		case received := <-signals:
			if command.Process != nil {
				_ = command.Process.Signal(received)
			}
		}
	}
}

func runGroup(ctx context.Context, catalog *Catalog, group *Group, git GitInfo, aws *AWSIdentity) error {
	started := time.Now()
	var runErr error
	for _, id := range group.Targets {
		if err := runTarget(ctx, catalog, catalog.Targets[id], git, aws); err != nil {
			runErr = err
			break
		}
	}
	finished := time.Now()
	exitCode := 0
	if runErr != nil {
		exitCode = 1
		var exitError *exec.ExitError
		if errors.As(runErr, &exitError) {
			exitCode = exitError.ExitCode()
		}
	}
	entry := HistoryEntry{
		TargetID: group.ID, Kind: "group", StartedAt: started, FinishedAt: finished,
		DurationMS: finished.Sub(started).Milliseconds(), Branch: git.Branch, Commit: git.Commit,
		Dirty: git.Dirty, DirtyFiles: git.DirtyFiles, Command: append([]string(nil), group.Targets...), ExitCode: exitCode,
	}
	if aws != nil {
		entry.AWSAccount, entry.AWSARN = aws.Account, aws.ARN
	}
	if historyErr := appendHistory(entry); historyErr != nil {
		fmt.Fprintf(os.Stderr, "warning: could not write deploy history: %v\n", historyErr)
	}
	return runErr
}
