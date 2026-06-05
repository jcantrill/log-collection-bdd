package container

import (
	"fmt"
	"math/rand"

	"github.com/cucumber/godog"
	"github.com/openshift/log-collection-bdd/internal/steps/cluster"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// WorkloadContext holds state for workload-related BDD tests
type WorkloadContext struct {
	*cluster.ClusterContext
	logGenerators    map[string]*LogGenerator // Track multiple log generators by name/namespace
	defaultNamespace string                   // Unique default namespace for this test scenario
}

// NewWorkloadContext creates a new workload context with a unique default namespace
func NewWorkloadContext(cc *cluster.ClusterContext, uniqueNamespace string) *WorkloadContext {
	return &WorkloadContext{
		ClusterContext:   cc,
		logGenerators:    make(map[string]*LogGenerator),
		defaultNamespace: uniqueNamespace,
	}
}

// RegisterSteps registers workload-related step definitions
func (wc *WorkloadContext) RegisterSteps(sc *godog.ScenarioContext) {
	// When steps - deploy and start logging (action)
	sc.Step(`^an application continuously logs lines exceeding (\d+) bytes$`, wc.anApplicationContinuouslyLogsLinesExceeding)
	sc.Step(`^a test application in namespace "([^"]*)" continuously logs lines exceeding (\d+) bytes$`, wc.aTestApplicationInNamespaceContinuouslyLogsLinesExceeding)

	// Given/And steps - deploy only (setup)
	sc.Step(`^a test application that generates log lines greater than (\d+) bytes$`, wc.aTestApplicationThatGeneratesLogLinesGreaterThanBytes)
	sc.Step(`^a test application in namespace "([^"]*)" that generates log lines greater than (\d+) bytes$`, wc.aTestApplicationInNamespaceThatGeneratesLogLinesGreaterThanBytes)

	// Test application steps for normal-sized logs
	sc.Step(`^a test application generating normal-sized logs$`, wc.aTestApplicationGeneratingNormalSizedLogs)

	// Legacy/deprecated steps - kept for backwards compatibility
	sc.Step(`^a test application that generates oversized log lines$`, wc.aTestApplicationThatGeneratesOversizedLogLines)
	sc.Step(`^a test application in namespace "([^"]*)" that generates oversized log lines$`, wc.aTestApplicationInNamespaceThatGeneratesOversizedLogLines)
	sc.Step(`^a test application that generates oversized logs$`, wc.aTestApplicationThatGeneratesOversizedLogLines)
	sc.Step(`^a test application generating oversized log lines$`, wc.aTestApplicationGeneratingOversizedLogLines)
	sc.Step(`^a test application that has generated discarded logs$`, wc.aTestApplicationThatHasGeneratedDiscardedLogs)
}

// LogGeneratorInfo contains information about a deployed log generator
type LogGeneratorInfo struct {
	Name      string
	Namespace string
}

// GetLogGeneratorNamespaces returns a list of unique namespaces where log generators are deployed
func (wc *WorkloadContext) GetLogGeneratorNamespaces() []string {
	namespaces := make(map[string]bool)

	for _, generator := range wc.logGenerators {
		if generator.Deployment != nil {
			namespaces[generator.Deployment.Namespace] = true
		}
	}

	result := make([]string, 0, len(namespaces))
	for ns := range namespaces {
		result = append(result, ns)
	}

	return result
}

// GetLogGenerators returns information about all deployed log generators
func (wc *WorkloadContext) GetLogGenerators() []LogGeneratorInfo {
	result := make([]LogGeneratorInfo, 0, len(wc.logGenerators))

	for _, generator := range wc.logGenerators {
		if generator.Deployment != nil {
			result = append(result, LogGeneratorInfo{
				Name:      generator.Deployment.Name,
				Namespace: generator.Deployment.Namespace,
			})
		}
	}

	return result
}

// DetermineLogType determines whether a namespace should collect application or infrastructure logs
// Based on cluster-logging-operator conventions:
// - openshift-*, kube-*, default namespaces = infrastructure logs
// - All other namespaces = application logs
func (wc *WorkloadContext) DetermineLogType(namespace string) string {
	// Check exact match for "default"
	if namespace == "default" {
		return "infrastructure"
	}

	// Check prefix matches
	if len(namespace) >= 5 && namespace[:5] == "kube-" {
		return "infrastructure"
	}
	if len(namespace) >= 10 && namespace[:10] == "openshift-" {
		return "infrastructure"
	}

	// Default to application logs
	return "application"
}

// CleanupWorkloads cleans up all log generators and their namespaces
func (wc *WorkloadContext) CleanupWorkloads() error {
	var cleanupErrors []error

	if len(wc.logGenerators) == 0 {
		return nil
	}

	fmt.Printf("Cleaning up %d workload(s) and their namespaces\n", len(wc.logGenerators))

	// Collect unique namespaces from generators
	namespacesToDelete := make(map[string]bool)

	// 1. Delete log generators and collect their namespaces
	for key, generator := range wc.logGenerators {
		if generator.Deployment != nil {
			namespacesToDelete[generator.Deployment.Namespace] = true
		}

		if err := generator.Delete(); err != nil {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("failed to delete log generator %s: %w", key, err))
		}
	}

	// Clear the map
	wc.logGenerators = make(map[string]*LogGenerator)

	// 2. Delete namespaces (only those with managed=bdd-tests label)
	for namespace := range namespacesToDelete {
		// Verify namespace has BDD test label before deleting
		ns, err := wc.K8sClient.CoreV1().Namespaces().Get(wc.Ctx, namespace, metav1.GetOptions{})
		if err != nil {
			if !errors.IsNotFound(err) {
				cleanupErrors = append(cleanupErrors, fmt.Errorf("failed to get namespace %s: %w", namespace, err))
			}
			continue
		}

		// Only delete if it has our managed label
		if ns.Labels["managed"] == "bdd-tests" {
			fmt.Printf("  Deleting namespace %s\n", namespace)
			err := wc.K8sClient.CoreV1().Namespaces().Delete(wc.Ctx, namespace, metav1.DeleteOptions{})
			if err != nil && !errors.IsNotFound(err) {
				cleanupErrors = append(cleanupErrors, fmt.Errorf("failed to delete namespace %s: %w", namespace, err))
			}
		} else {
			fmt.Printf("  Skipping namespace %s (not managed by bdd-tests)\n", namespace)
		}
	}

	if len(cleanupErrors) > 0 {
		return fmt.Errorf("cleanup encountered %d error(s): %v", len(cleanupErrors), cleanupErrors)
	}

	fmt.Println("Workload cleanup complete")
	return nil
}

// Step implementations

// anApplicationContinuouslyLogsLinesExceeding deploys a log generator in an application namespace
// This is a "When" step that deploys the workload and starts log generation
func (wc *WorkloadContext) anApplicationContinuouslyLogsLinesExceeding(size int) error {
	// Generate unique application namespace (not openshift-* or kube-* to ensure it's application logs)
	randomSuffix := rand.Intn(100000)
	appNamespace := fmt.Sprintf("app-bdd-%d", randomSuffix)
	return wc.deployLogGeneratorWithSize(appNamespace, size)
}

// aTestApplicationInNamespaceContinuouslyLogsLinesExceeding deploys a log generator in a specific namespace
// This is a "When" step that deploys the workload and starts log generation
func (wc *WorkloadContext) aTestApplicationInNamespaceContinuouslyLogsLinesExceeding(namespace string, size int) error {
	return wc.deployLogGeneratorWithSize(namespace, size)
}

// aTestApplicationThatGeneratesLogLinesGreaterThanBytes deploys a log generator with logs exceeding the specified size
func (wc *WorkloadContext) aTestApplicationThatGeneratesLogLinesGreaterThanBytes(size int) error {
	return wc.deployLogGeneratorWithSize(wc.defaultNamespace, size)
}

// aTestApplicationInNamespaceThatGeneratesLogLinesGreaterThanBytes deploys a log generator in a specific namespace with logs exceeding the specified size
func (wc *WorkloadContext) aTestApplicationInNamespaceThatGeneratesLogLinesGreaterThanBytes(namespace string, size int) error {
	return wc.deployLogGeneratorWithSize(namespace, size)
}

// aTestApplicationThatGeneratesOversizedLogLines deploys a log generator that produces oversized logs
// DEPRECATED: Use aTestApplicationThatGeneratesLogLinesGreaterThanBytes instead
// Uses a default MaxMessageSize of 1024 bytes for oversized calculation
func (wc *WorkloadContext) aTestApplicationThatGeneratesOversizedLogLines() error {
	return wc.deployOversizedLogGenerator(wc.defaultNamespace, 1024)
}

// aTestApplicationInNamespaceThatGeneratesOversizedLogLines deploys a log generator in a specific namespace
func (wc *WorkloadContext) aTestApplicationInNamespaceThatGeneratesOversizedLogLines(namespace string) error {
	return wc.deployOversizedLogGenerator(namespace, 1024)
}

// aTestApplicationThatGeneratesOversizedLogs is an alias for oversized log generation
func (wc *WorkloadContext) aTestApplicationThatGeneratesOversizedLogs() error {
	return wc.aTestApplicationThatGeneratesOversizedLogLines()
}

// aTestApplicationGeneratingOversizedLogLines is an alias for oversized log generation
func (wc *WorkloadContext) aTestApplicationGeneratingOversizedLogLines() error {
	return wc.aTestApplicationThatGeneratesOversizedLogLines()
}

// aTestApplicationGeneratingNormalSizedLogs is an alias for normal log generation
func (wc *WorkloadContext) aTestApplicationGeneratingNormalSizedLogs() error {
	return wc.deployNormalLogGenerator(wc.defaultNamespace)
}

// aTestApplicationThatHasGeneratedDiscardedLogs deploys a log generator that has been running
// This is for past-tense scenarios where logs have already been generated
func (wc *WorkloadContext) aTestApplicationThatHasGeneratedDiscardedLogs() error {
	// Deploy oversized log generator and let it run
	return wc.deployOversizedLogGenerator(wc.defaultNamespace, 1024)
}

// Helper functions

// ensureNamespace creates the namespace if it doesn't exist
func (wc *WorkloadContext) ensureNamespace(namespace string) error {
	// Check if namespace exists
	_, err := wc.K8sClient.CoreV1().Namespaces().Get(wc.Ctx, namespace, metav1.GetOptions{})
	if err == nil {
		// Namespace already exists
		return nil
	}

	// Create namespace with BDD test labels
	ns := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: namespace,
			Labels: map[string]string{
				"app":     "log-collection-bdd",
				"managed": "bdd-tests",
			},
		},
	}

	_, err = wc.K8sClient.CoreV1().Namespaces().Create(wc.Ctx, ns, metav1.CreateOptions{})
	if err != nil {
		return fmt.Errorf("failed to create namespace %s: %w", namespace, err)
	}

	fmt.Printf("Created namespace: %s\n", namespace)
	return nil
}

// deployLogGeneratorWithSize deploys a log generator that produces logs exceeding the specified size
func (wc *WorkloadContext) deployLogGeneratorWithSize(namespace string, size int) error {
	// Ensure namespace exists
	if err := wc.ensureNamespace(namespace); err != nil {
		return err
	}

	generator, err := DeployLogGeneratorWithOversizedLogs(wc.ClusterContext, namespace, size)
	if err != nil {
		return fmt.Errorf("failed to deploy log generator with size %d: %w", size, err)
	}

	// Track the generator
	key := fmt.Sprintf("%s/%s", namespace, generator.Deployment.Name)
	wc.logGenerators[key] = generator

	return nil
}

// deployOversizedLogGenerator deploys a log generator that produces oversized logs
// DEPRECATED: Use deployLogGeneratorWithSize instead
func (wc *WorkloadContext) deployOversizedLogGenerator(namespace string, maxSize int) error {
	return wc.deployLogGeneratorWithSize(namespace, maxSize)
}

// deployNormalLogGenerator deploys a log generator that produces normal-sized logs
func (wc *WorkloadContext) deployNormalLogGenerator(namespace string) error {
	// Ensure namespace exists
	if err := wc.ensureNamespace(namespace); err != nil {
		return err
	}

	generator, err := DeployNormalSizedLogGenerator(wc.ClusterContext, namespace)
	if err != nil {
		return fmt.Errorf("failed to deploy normal log generator: %w", err)
	}

	// Track the generator
	key := fmt.Sprintf("%s/%s", namespace, generator.Deployment.Name)
	wc.logGenerators[key] = generator

	return nil
}
