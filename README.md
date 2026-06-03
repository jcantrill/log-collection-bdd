# Log Collection BDD Tests

Behavior-Driven Development (BDD) tests for OpenShift Cluster Logging using [Godog](https://github.com/cucumber/godog).

## Overview

This test suite validates the cluster logging functionality using Gherkin-style feature files. The tests assume:
- An OpenShift cluster is running and accessible
- The cluster-logging-operator is deployed
- Prometheus monitoring is available

## Prerequisites

- Go 1.23 or later
- Access to an OpenShift cluster with cluster-logging-operator deployed
- Valid kubeconfig configured (in-cluster config when running as a pod)

## Project Structure

```
.
├── features/
│   └── clusterlogforwarder/
│       └── discarded_logs_metric.feature  # Feature definitions in Gherkin
├── internal/
│   └── steps/
│       ├── cluster/
│       │   ├── context.go                 # Cluster context type and initialization
│       │   ├── kubernetes_client.go       # Kubernetes client creation (in-cluster + local)
│       │   ├── kubernetes_steps.go        # Kubernetes-related step implementations
│       │   ├── prometheus_client.go       # Prometheus client creation
│       │   └── prometheus_steps.go        # Prometheus-related step implementations
│       ├── clusterlogforwarder/
│       │   ├── context.go                 # CLF context and step registration
│       │   ├── clusterlogforwarder_steps.go  # CLF creation and configuration steps
│       │   ├── cleanup.go                 # Resource cleanup logic
│       │   └── serviceaccount.go          # ServiceAccount and RBAC setup
│       ├── metrics/
│       │   ├── context.go                 # Metrics context and step registration
│       │   └── discarded_logs_steps.go    # Alert verification steps
│       ├── receivers/
│       │   └── http_receiver.go           # HTTP/HTTPS receiver deployment
│       └── workload/
│           └── container/
│               ├── context.go             # Workload context and step registration
│               └── log_generator.go       # Log generator deployment
├── go.mod
├── main_test.go                            # Test entry point
├── Makefile                                # Build and test targets
└── README.md
```

## Running Tests

### Run all tests

```bash
go test -v
```

### Run specific feature

```bash
go test -v --godog.format=pretty --godog.paths=features/clusterlogforwarder/discarded_logs_metric.feature
```

### Run tests with specific tags

```bash
# Run alert-related tests
make test-tags TAGS=@alert

# Run default configuration tests
make test-tags TAGS=@default-config

# Run only @alert scenario (excluding other scenarios)
make test-tags TAGS='@alert&&~@default-config'
```

### Generate test reports

```bash
# JUnit XML format (for CI/CD)
go test -v --godog.format=junit > report.xml

# Cucumber JSON format
go test -v --godog.format=cucumber > cucumber.json

# HTML report (requires additional tools)
go test -v --godog.format=pretty --godog.format=cucumber:cucumber.json
```

## Feature: LOG-6384 - Discarded Log Metrics and Alerts

The main feature file tests the discarded log metrics and alerting functionality:

**User Story**: As a user of ClusterLogForwarder, I want to be alerted when logs are discarded at the source so that I can investigate and take action.

**Current Scenarios**:

1. **@alert** - Alert is generated when logs are discarded from a specific namespace
   - Sets MaxMessageSize to 1024 bytes
   - Deploys application that logs lines exceeding 10240 bytes
   - Verifies CollectorSourceDiscardedLogs alert fires within 10 minutes
   - Validates alert includes component labels (namespace, component_id, app_kubernetes_io_instance)

2. **@default-config** - Alerts are silent with default configuration and sane logs
   - Uses default CLF configuration (no explicit tuning)
   - Deploys application that logs lines exceeding 1024 bytes (within default limits)
   - Verifies CollectorSourceDiscardedLogs alert does NOT fire within 10 minutes

### Available Tags

- `@alert` - Alert generation and validation scenarios
- `@default-config` - Default configuration behavior tests

## Architecture

### Context Pattern

The test framework uses a layered context pattern:

**ClusterContext** (`internal/steps/cluster/context.go`)
- Provides cluster-wide resources: Kubernetes client, Prometheus client, REST config
- Implements common background steps used across all features
- Should be embedded in feature-specific contexts

**Feature-Specific Contexts** (e.g., `MetricsContext` in `internal/steps/metrics/`)
- Embed `ClusterContext` to inherit cluster resources
- Add feature-specific state and helper methods
- Register both common and feature-specific steps

This pattern:
- Eliminates code duplication across features
- Provides consistent cluster access patterns
- Makes it easy to add new feature test suites
- Allows feature contexts to focus on domain-specific logic

### Available Context Resources

When you embed `ClusterContext`, you get:
- `K8sClient` - Kubernetes clientset for cluster operations
- `PromClient` - Prometheus API client for metrics queries
- `Config` - Kubernetes REST config
- `Ctx` - Context for all operations

## Development

### Adding New Features

1. Create a new `.feature` file in `features/clusterlogforwarder/`:

```gherkin
@my-feature
Feature: My New Feature
  As a user
  I want X
  So that Y

  Scenario: Test scenario
    Given some precondition
    When I do something
    Then something should happen
```

2. Create a context file `internal/steps/<category>/context.go`:

```go
package myfeature

import (
    "fmt"
    
    "github.com/cucumber/godog"
    "github.com/openshift/log-collection-bdd/internal/steps/cluster"
)

// MyFeatureContext holds the state for your feature tests
type MyFeatureContext struct {
    *cluster.ClusterContext  // Embed cluster context for common resources
    // Add your feature-specific state here
    myState string
}

// NewMyFeatureContext creates a new context
func NewMyFeatureContext() (*MyFeatureContext, error) {
    clusterCtx, err := cluster.NewClusterContext()
    if err != nil {
        return nil, fmt.Errorf("failed to create cluster context: %w", err)
    }
    
    return &MyFeatureContext{
        ClusterContext: clusterCtx,
    }, nil
}

// RegisterSteps registers all step definitions for this feature
func (fc *MyFeatureContext) RegisterSteps(sc *godog.ScenarioContext) {
    // Register common cluster steps (if needed)
    fc.ClusterContext.RegisterCommonSteps(sc)
    
    // Register feature-specific steps
    sc.Step(\`^some precondition$\`, fc.somePrecondition)
    sc.Step(\`^I do something$\`, fc.iDoSomething)
    sc.Step(\`^something should happen$\`, fc.somethingShouldHappen)
}

// RegisterMyFeatureSteps is a convenience function for main_test.go
func RegisterMyFeatureSteps(sc *godog.ScenarioContext) {
    fc, err := NewMyFeatureContext()
    if err != nil {
        panic(fmt.Sprintf("failed to create feature context: %v", err))
    }
    
    fc.RegisterSteps(sc)
}
```

3. Create step implementations in `internal/steps/<category>/<steps>.go`:

```go
package myfeature

import "github.com/cucumber/godog"

// Step implementations
func (fc *MyFeatureContext) somePrecondition() error {
    // You have access to fc.K8sClient, fc.PromClient, fc.Ctx, etc.
    return nil
}

func (fc *MyFeatureContext) iDoSomething() error {
    // Access feature-specific state
    fc.myState = "something"
    return nil
}

func (fc *MyFeatureContext) somethingShouldHappen() error {
    if fc.myState != "something" {
        return fmt.Errorf("expected state 'something', got '%s'", fc.myState)
    }
    return nil
}
```

4. Register your steps in `main_test.go`:

```go
import (
    "github.com/openshift/log-collection-bdd/internal/steps/metrics"
    "github.com/openshift/log-collection-bdd/internal/steps/myfeature"
)

func InitializeScenario(sc *godog.ScenarioContext) {
    metrics.RegisterDiscardedLogsSteps(sc)
    myfeature.RegisterMyFeatureSteps(sc)  // Add this line
}
```

### Implementing New Steps

To add new step implementations:

1. Add the step definition to the appropriate context's `RegisterSteps()` method
2. Implement the step function using the context's resources
3. Use Kubernetes and Prometheus clients to interact with the cluster
4. Return `nil` on success or an error on failure

Example:

```go
func (cc *ClusterLogForwarderContext) aClusterLogForwarderWithMaxMessageSize(maxBytes int) error {
    // Start with default configuration
    if err := cc.aClusterLogForwarderWithDefaultConfiguration(); err != nil {
        return err
    }
    
    // Store tuning configuration for later application
    cc.inputTuning = &obs.ContainerInputTuningSpec{
        MaxMessageSize: resource.NewQuantity(int64(maxBytes), resource.BinarySI),
    }
    
    return nil
}
```

## Running in CI/CD

### As a Kubernetes Job

```yaml
apiVersion: batch/v1
kind: Job
metadata:
  name: log-collection-bdd-tests
  namespace: openshift-logging
spec:
  template:
    spec:
      serviceAccountName: cluster-logging-operator
      containers:
      - name: test-runner
        image: log-collection-bdd:latest
        command: ["go", "test", "-v", "--godog.format=junit"]
        env:
        - name: GODOG_TAGS
          value: "@smoke"
      restartPolicy: Never
  backoffLimit: 1
```

### Integration with CI Pipeline

```bash
#!/bin/bash
set -e

# Run tests
go test -v --godog.format=junit > junit-report.xml

# Archive results
tar czf test-results.tar.gz junit-report.xml

# Upload to artifact storage
aws s3 cp test-results.tar.gz s3://my-bucket/test-results/
```

## Troubleshooting

### Tests can't connect to cluster

Ensure your kubeconfig is properly configured:
```bash
export KUBECONFIG=/path/to/kubeconfig
oc whoami
```

### Prometheus queries fail

Verify Prometheus is accessible:
```bash
oc get svc -n openshift-monitoring prometheus-k8s
```

### Step definitions not found

Make sure all steps are registered in `main_test.go`:
```go
func InitializeScenario(sc *godog.ScenarioContext) {
    steps.RegisterDiscardedLogsSteps(sc)
    // Add other step registrations here
}
```

## Contributing

When adding new test scenarios:
1. Follow Gherkin best practices (declarative, user-focused)
2. Use tags to organize tests by category
3. Implement steps incrementally (start with `godog.ErrPending`)
4. Add documentation for new features in this README

## Additional Documentation

See the [`docs/`](docs/) directory for additional documentation:

- [QUICKSTART.md](docs/QUICKSTART.md) - Quick start guide
- [ARCHITECTURE.md](docs/ARCHITECTURE.md) - Architecture and context hierarchy
- [RUNNING.md](docs/RUNNING.md) - Running tests
- [CLEANUP.md](docs/CLEANUP.md) - Resource cleanup
- [HTTP_RECEIVER.md](docs/HTTP_RECEIVER.md) - HTTP receiver implementation
- [SERVICEACCOUNT_SETUP.md](docs/SERVICEACCOUNT_SETUP.md) - ServiceAccount and RBAC
- [CLF_CREATION_WORKFLOW.md](docs/CLF_CREATION_WORKFLOW.md) - CLF creation workflow
- [CONTEXT_HIERARCHY.md](docs/CONTEXT_HIERARCHY.md) - Context pattern details
- [STEP_SEPARATION_PATTERN.md](docs/STEP_SEPARATION_PATTERN.md) - Step organization
- [ENVIRONMENT_DETECTION.md](docs/ENVIRONMENT_DETECTION.md) - Environment detection
- [TERMINOLOGY.md](docs/TERMINOLOGY.md) - Terminology and concepts
- [VALIDATION.md](docs/VALIDATION.md) - Validation patterns
- [BUILDER_PATTERN_EXAMPLES.md](docs/BUILDER_PATTERN_EXAMPLES.md) - Builder pattern examples
- [IMPLEMENTATION_LOG.md](docs/IMPLEMENTATION_LOG.md) - Implementation history
- [REFACTORING_SUMMARY.md](docs/REFACTORING_SUMMARY.md) - Refactoring summary

## References

- [Godog Documentation](https://github.com/cucumber/godog)
- [Gherkin Syntax](https://cucumber.io/docs/gherkin/reference/)
- [OpenShift Logging Documentation](https://docs.openshift.com/container-platform/latest/logging/cluster-logging.html)
- [JIRA: LOG-6384](https://redhat.atlassian.net/browse/LOG-6384)
