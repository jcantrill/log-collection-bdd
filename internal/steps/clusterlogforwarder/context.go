package clusterlogforwarder

import (
	"context"
	"fmt"
	"math/rand"

	"github.com/cucumber/godog"
	obs "github.com/openshift/cluster-logging-operator/api/observability/v1"
	"github.com/openshift/log-collection-bdd/internal/steps/cluster"
	"github.com/openshift/log-collection-bdd/internal/steps/receivers"
	"github.com/openshift/log-collection-bdd/internal/steps/workload/container"
)

// ClusterLogForwarderContext holds state for ClusterLogForwarder-related BDD tests
type ClusterLogForwarderContext struct {
	*cluster.ClusterContext
	workloadContext *container.WorkloadContext
	clf             *obs.ClusterLogForwarder
	clfName         string
	inputTuning     *obs.ContainerInputTuningSpec // Tuning configuration to apply to inputs
}

// NewClusterLogForwarderContext creates a new ClusterLogForwarder context with cluster resources
func NewClusterLogForwarderContext() (*ClusterLogForwarderContext, error) {
	clusterCtx, err := cluster.NewClusterContext()
	if err != nil {
		return nil, err
	}

	// Generate unique name using random suffix for parallel execution
	// Other resource names (ServiceAccount, ClusterRoleBinding, etc.) are derived from this
	randomSuffix := rand.Intn(100000)
	uniqueName := fmt.Sprintf("bdd-%d", randomSuffix)

	// Generate unique namespace for workloads - use openshift-logging prefix to trigger infrastructure input
	workloadNamespace := fmt.Sprintf("openshift-logging-%s", uniqueName)

	fmt.Printf("Initializing ClusterLogForwarder context with unique name: %s\n", uniqueName)
	fmt.Printf("  Workload namespace: %s\n", workloadNamespace)

	return &ClusterLogForwarderContext{
		ClusterContext:  clusterCtx,
		workloadContext: container.NewWorkloadContext(clusterCtx, workloadNamespace),
		clfName:         uniqueName,
	}, nil
}

// getServiceAccountName returns the ServiceAccount name derived from the CLF name
func (cc *ClusterLogForwarderContext) getServiceAccountName() string {
	return fmt.Sprintf("sa-%s", cc.clfName)
}

// GetLogGenerators returns information about all deployed log generators
func (cc *ClusterLogForwarderContext) GetLogGenerators() []container.LogGeneratorInfo {
	return cc.workloadContext.GetLogGenerators()
}

// GetCLFName returns the ClusterLogForwarder name
func (cc *ClusterLogForwarderContext) GetCLFName() string {
	return cc.clfName
}

// RegisterSteps registers all ClusterLogForwarder-related step definitions
func (cc *ClusterLogForwarderContext) RegisterSteps(sc *godog.ScenarioContext) {
	// Register common cluster steps
	cc.ClusterContext.RegisterCommonSteps(sc)

	// Register HTTP receiver step
	sc.Step(`^an Http Receiver is deployed$`, func() error {
		// Use unique name for the receiver
		receiverName := fmt.Sprintf("receiver-%s", cc.clfName)
		receiver, err := receivers.DeployHttpReceiver(cc.ClusterContext, defaultNamespace, receiverName)
		if err != nil {
			return fmt.Errorf("failed to deploy HTTP receiver: %w", err)
		}
		cc.Receiver = receiver
		return nil
	})

	// Register ClusterLogForwarder configuration steps (build spec)
	sc.Step(`^a ClusterLogForwarder with input tuning MaxMessageSize set to (\d+)$`, cc.aClusterLogForwarderWithMaxMessageSize)
	sc.Step(`^a ClusterLogForwarder with default configuration$`, cc.aClusterLogForwarderWithDefaultConfiguration)
	sc.Step(`^a ClusterLogForwarder$`, cc.aClusterLogForwarderWithDefaultConfiguration)
	sc.Step(`^a ClusterLogForwarder collecting (\w+) logs$`, cc.aClusterLogForwarderCollectingLogs)
	sc.Step(`^a ClusterLogForwarder with a pipeline referencing a non-existent output$`, cc.aClusterLogForwarderWithInvalidPipeline)
	sc.Step(`^input tuning MaxMessageSize is set to (\d+)$`, cc.inputTuningMaxMessageSizeIsSetTo)

	// Register ClusterLogForwarder lifecycle steps
	sc.Step(`^I create the ClusterLogForwarder$`, cc.iCreateTheClusterLogForwarder)
	sc.Step(`^a ClusterLogForwarder is collecting logs$`, cc.aClusterLogForwarderIsCollectingLogs)

	// Register workload steps
	cc.workloadContext.RegisterSteps(sc)

	// Register cleanup hook - runs after each scenario
	sc.After(func(ctx context.Context, sc *godog.Scenario, err error) (context.Context, error) {
		cleanupErr := cc.CleanupScenario()
		if cleanupErr != nil {
			// Log cleanup error but don't fail the scenario
			// The scenario result should reflect the test outcome, not cleanup issues
			fmt.Printf("Warning: Scenario cleanup failed: %v\n", cleanupErr)
		}
		return ctx, err
	})
}

// RegisterClusterLogForwarderSteps is a convenience function for registering steps in test files
func RegisterClusterLogForwarderSteps(sc *godog.ScenarioContext) error {
	ctx, err := NewClusterLogForwarderContext()
	if err != nil {
		return err
	}
	ctx.RegisterSteps(sc)
	return nil
}
