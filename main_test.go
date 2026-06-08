package main

import (
	"os"
	"testing"

	"github.com/cucumber/godog"
	"github.com/openshift/log-collection-bdd/internal/steps/metrics"
)

func TestFeatures(t *testing.T) {
	// Get suite options from environment
	suite := godog.TestSuite{
		ScenarioInitializer: InitializeScenario,
		Options: &godog.Options{
			Format:   getFormat(),
			Paths:    getPaths(),
			Tags:     getTags(),
			TestingT: t,
		},
	}

	// Run the test suite
	if suite.Run() != 0 {
		t.Fatal("non-zero status returned, failed to run feature tests")
	}
}

// InitializeScenario registers step definitions for each scenario
func InitializeScenario(sc *godog.ScenarioContext) {
	// Register metrics steps (which includes CLF and cluster steps)
	metrics.RegisterDiscardedLogsSteps(sc)
}

// getFormat returns the godog format from environment or default
func getFormat() string {
	if format := os.Getenv("GODOG_FORMAT"); format != "" {
		return format
	}
	return "pretty"
}

// getPaths returns the feature paths from environment or default
func getPaths() []string {
	if paths := os.Getenv("GODOG_PATHS"); paths != "" {
		return []string{paths}
	}
	return []string{"features"}
}

// getTags returns the tags expression from environment or empty
func getTags() string {
	return os.Getenv("GODOG_TAGS")
}

func TestMain(m *testing.M) {
	// Run tests
	status := m.Run()

	// Exit with the test status
	os.Exit(status)
}
