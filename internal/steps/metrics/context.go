package metrics

import (
	"fmt"

	"github.com/cucumber/godog"
	"github.com/openshift/log-collection-bdd/internal/steps/clusterlogforwarder"
	promv1 "github.com/prometheus/client_golang/api/prometheus/v1"
	corev1 "k8s.io/api/core/v1"
)

// MetricsContext holds the state for metrics-related BDD tests
type MetricsContext struct {
	*clusterlogforwarder.ClusterLogForwarderContext
	namespace    string
	testAppPods  map[string]*corev1.Pod
	metricValues map[string]float64
	alertsFired  map[string]promv1.Alert // Map of alert name to full alert object
}

// NewMetricsContext creates a new test context for metrics tests
func NewMetricsContext() (*MetricsContext, error) {
	clfCtx, err := clusterlogforwarder.NewClusterLogForwarderContext()
	if err != nil {
		return nil, fmt.Errorf("failed to create clusterlogforwarder context: %w", err)
	}

	return &MetricsContext{
		ClusterLogForwarderContext: clfCtx,
		testAppPods:                make(map[string]*corev1.Pod),
		metricValues:               make(map[string]float64),
		alertsFired:                make(map[string]promv1.Alert),
	}, nil
}

// RegisterSteps registers all step definitions for metrics-related tests
func (mc *MetricsContext) RegisterSteps(sc *godog.ScenarioContext) {
	// Register ClusterLogForwarder steps (includes cluster steps)
	mc.ClusterLogForwarderContext.RegisterSteps(sc)

	// Alert steps - generic (named alert)
	sc.Step(`^the ([A-Za-z0-9_]+) alert should be triggered within (\d+) minutes$`, mc.theNamedAlertShouldBeTriggeredWithinMinutes)
	sc.Step(`^the ([A-Za-z0-9_]+) alert should not be triggered$`, mc.theNamedAlertShouldNotBeTriggered)
	sc.Step(`^the ([A-Za-z0-9_]+) alert should not be triggered within (\d+) minutes$`, mc.theNamedAlertShouldNotBeTriggeredWithinMinutes)
	sc.Step(`^the ([A-Za-z0-9_]+) alert should include component labels "([^"]*)"$`, mc.theNamedAlertShouldIncludeComponentLabels)
}

// RegisterDiscardedLogsSteps registers all step definitions for discarded logs tests
// This is a convenience function that creates a context and registers steps
func RegisterDiscardedLogsSteps(sc *godog.ScenarioContext) {
	mc, err := NewMetricsContext()
	if err != nil {
		panic(fmt.Sprintf("failed to create metrics context: %v", err))
	}

	mc.RegisterSteps(sc)
}
