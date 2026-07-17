package app

import (
	"fmt"
	"os"
	"path/filepath"
)

var defaultRepoRoot string
var buildVersion = "dev"
var buildCommit = "dev"

func resolveRepoRoot(override string) (string, error) {
	if override != "" {
		return validateRoot(override)
	}
	if cwd, err := os.Getwd(); err == nil {
		if root, ok := findRootFrom(cwd); ok {
			return root, nil
		}
	}
	if defaultRepoRoot != "" {
		return validateRoot(defaultRepoRoot)
	}
	return "", fmt.Errorf("could not find a deployment repository; run from a Git repository, use --repo <path>, or add .deploy.yaml")
}

func findRootFrom(start string) (string, bool) {
	current, err := filepath.Abs(start)
	if err != nil {
		return "", false
	}
	var gitRoot string
	for {
		if fileExists(filepath.Join(current, ".deploy.yaml")) {
			return current, true
		}
		if gitRoot == "" && fileExists(filepath.Join(current, ".git")) {
			gitRoot = current
		}
		parent := filepath.Dir(current)
		if parent == current {
			return gitRoot, gitRoot != ""
		}
		current = parent
	}
}

func validateRoot(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if !validRoot(abs) {
		return "", fmt.Errorf("%s is not a Git repository and has no .deploy.yaml", abs)
	}
	return abs, nil
}

func validRoot(path string) bool {
	return fileExists(filepath.Join(path, ".deploy.yaml")) || fileExists(filepath.Join(path, ".git"))
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
