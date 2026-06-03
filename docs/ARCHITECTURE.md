# Architecture

## Context Hierarchy

The BDD test framework uses a layered context pattern to promote code reuse and maintain clean separation of concerns.

```
┌─────────────────────────────────┐
│      ClusterContext             │
│  (internal/steps/cluster/)      │
│                                 │
│  - K8sClient                    │
│  - PromClient                   │
│  - Config                       │
│  - Ctx                          │
│                                 │
│  Common Steps:                  │
│  - a running OpenShift cluster  │
│  - cluster-logging-operator     │
│    is deployed                  │
│  - Prometheus monitoring        │
│    is available                 │
└─────────────────────────────────┘
            ▲
            │ embeds
            │
┌───────────┴─────────────────────────────┐
│      ClusterLogForwarderContext         │
│  (internal/steps/clusterlogforwarder/)  │
│                                         │
│  Feature-specific state:                │
│  - clf (ClusterLogForwarder)            │
│  - clfName (unique per test)            │
│  - inputTuning                          │
│  - workloadContext                      │
│  - Receiver                             │
│                                         │
│  CLF-specific steps:                    │
│  - CLF creation and configuration       │
│  - Input/output/pipeline setup          │
│  - ServiceAccount and RBAC              │
│  - Resource cleanup                     │
└─────────────────────────────────────────┘
            ▲
            │ embeds
            │
┌───────────┴─────────────────────┐
│      MetricsContext             │
│  (internal/steps/metrics/)      │
│                                 │
│  Feature-specific state:        │
│  - alertsFired (map of alerts)  │
│                                 │
│  Metrics-specific steps:        │
│  - Alert validations            │
│  - Alert label verification     │
└─────────────────────────────────┘
```

## File Organization Pattern

Each feature package follows a consistent structure:

```
internal/steps/<feature>/
├── context.go           # Context type, constructor, RegisterSteps(), and convenience Register*Steps()
└── *_steps.go          # Step implementation functions, organized by scenario or functional area
```

**Benefits**:
- **context.go** - Single source of truth for context definition and step registration
- **Separation** - Context setup separated from step implementations
- **Scalability** - Easy to split step implementations across multiple files as features grow
- **Discoverability** - Clear entry point (context.go) for understanding the feature

**Example** (metrics package):
```
internal/steps/metrics/
├── context.go                 # MetricsContext, NewMetricsContext(), RegisterSteps()
└── discarded_logs_steps.go    # Step implementations for discarded logs scenarios
```

As the metrics feature grows, you might add:
```
internal/steps/metrics/
├── context.go
├── discarded_logs_steps.go
├── throughput_steps.go        # New step implementations
└── latency_steps.go           # More step implementations
```

All sharing the same `MetricsContext` and registered via `context.go`.

## Components

### ClusterContext

**Purpose**: Provides cluster-wide resources and common background steps

**Location**: 
- Context type and initialization: `internal/steps/cluster/context.go`
- Kubernetes client creation: `internal/steps/cluster/kubernetes_client.go`
- Kubernetes step implementations: `internal/steps/cluster/kubernetes_steps.go`
- Prometheus client creation: `internal/steps/cluster/prometheus_client.go`
- Prometheus step implementations: `internal/steps/cluster/prometheus_steps.go`

**File Organization**:
```
internal/steps/cluster/
├── context.go              # ClusterContext type, initialization, step registration
├── kubernetes_client.go    # Kubernetes client creation (in-cluster + local)
├── kubernetes_steps.go     # Kubernetes-related step implementations
├── prometheus_client.go    # Prometheus client creation
└── prometheus_steps.go     # Prometheus-related step implementations
```

**Responsibilities**:
- Initialize Kubernetes client (supports both in-cluster and local execution)
- Initialize Prometheus client (configurable via PROMETHEUS_URL env var)
- Provide REST config for advanced scenarios
- Implement common background steps that all features need

**Exports**:
```go
type ClusterContext struct {
    K8sClient  *kubernetes.Clientset  // Kubernetes API client
    PromClient promv1.API              // Prometheus API client
    Config     *rest.Config            // Kubernetes REST config
    Ctx        context.Context         // Context for all operations
}
```

**Common Steps**:
- `a running OpenShift cluster` - Verifies cluster accessibility by checking nodes
- `the cluster-logging-operator is deployed` - Verifies deployment exists, has ready replicas, and at least one pod is ready
- `Prometheus monitoring is available` - Validates Prometheus is responding to queries

**Kubernetes Client Creation** (`kubernetes_client.go`):

The `newKubernetesClient()` function provides automatic environment detection:

```go
// Returns: (*kubernetes.Clientset, *rest.Config, error)
client, config, err := newKubernetesClient()
```

**Execution Modes**:
1. **In-Cluster** (Pod execution):
   - Detects `KUBERNETES_SERVICE_HOST` environment variable
   - Uses ServiceAccount credentials from `/var/run/secrets/kubernetes.io/serviceaccount/`
   - Returns client and config immediately

2. **Out-of-Cluster** (Local development):
   - Falls back when in-cluster config unavailable
   - Checks `$KUBECONFIG` environment variable
   - Defaults to `~/.kube/config`
   - Builds config from kubeconfig file

**Benefits**:
- Single function handles both execution modes
- No conditional logic in calling code
- Clear error messages indicating which mode failed
- Returns both client and config for flexibility

**Prometheus Client Creation** (`prometheus_client.go`):

The `newPrometheusClient()` function provides configurable Prometheus access:

```go
// Returns: promv1.API, error
promClient, err := newPrometheusClient()
```

**Configuration**:
- Uses `PROMETHEUS_URL` environment variable if set
- Defaults to `https://prometheus-k8s.openshift-monitoring.svc:9091` (in-cluster)
- For local development, set `PROMETHEUS_URL=http://localhost:9091`

**Usage**:
```bash
# In-cluster (default)
# Uses OpenShift monitoring service

# Local development with port-forward
oc port-forward -n openshift-monitoring svc/prometheus-k8s 9091:9091 &
PROMETHEUS_URL="http://localhost:9091" go test -v
```

### ClusterLogForwarderContext

**Purpose**: Manages ClusterLogForwarder creation, configuration, and lifecycle

**Location**: 
- Context definition: `internal/steps/clusterlogforwarder/context.go`
- CLF steps: `internal/steps/clusterlogforwarder/clusterlogforwarder_steps.go`
- ServiceAccount setup: `internal/steps/clusterlogforwarder/serviceaccount.go`
- Cleanup: `internal/steps/clusterlogforwarder/cleanup.go`

**Responsibilities**:
- Create and configure ClusterLogForwarder resources
- Auto-configure inputs based on deployed workloads
- Manage ServiceAccount and RBAC bindings
- Configure outputs to receivers
- Clean up all created resources

**Embeds**: `ClusterContext`, `WorkloadContext`, `Receiver`

**Key Features**:
- Unique naming for parallel test execution (bdd-{random})
- Auto-configuration of application vs infrastructure inputs
- Input tuning (MaxMessageSize) application
- Pipeline validation

### WorkloadContext

**Purpose**: Manages test workload deployments (log generators)

**Location**: 
- Context definition: `internal/steps/workload/container/context.go`
- Log generator: `internal/steps/workload/container/log_generator.go`

**Responsibilities**:
- Deploy log generator workloads
- Track deployed generators and namespaces
- Determine log type (application vs infrastructure) based on namespace
- Clean up workloads and namespaces

**Key Features**:
- Unique namespace generation (app-bdd-{random})
- Configurable log line size
- BDD test labeling for cleanup

### MetricsContext

**Purpose**: Handles alert validation test scenarios

**Location**: 
- Context definition: `internal/steps/metrics/context.go`
- Step implementations: `internal/steps/metrics/discarded_logs_steps.go`

**Responsibilities**:
- Verify alerts fire or don't fire
- Validate alert labels match deployed workloads
- Query Prometheus Alerts API

**Embeds**: `ClusterLogForwarderContext`

**Key Features**:
- Alert state checking (Firing, Pending)
- Label matching by app_kubernetes_io_instance (CLF name)
- Stashing alerts for multi-step verification
- Query and validate Prometheus metrics
- Verify alert behavior

**Extends**: `ClusterContext` (via embedding)

**File Organization**:
- `context.go` - Context definition, initialization, and step registration
- `*_steps.go` - Step implementation functions grouped by feature/scenario

**Additional State**:
```go
type MetricsContext struct {
    *cluster.ClusterContext        // Inherit cluster resources
    namespace      string           // Current test namespace
    clfName        string           // ClusterLogForwarder name
    maxMessageSize int              // ClusterLogForwarder input tuning MaxMessageSize
    testAppPods    map[string]*Pod  // Test application pods
    metricValues   map[string]float64 // Captured metric values
    alertsFired    []string         // Alerts that have fired
}
```

## Adding New Feature Contexts

When adding a new feature test suite (e.g., log forwarding, collection, etc.):

### 1. Create the package structure

```bash
mkdir -p internal/steps/<feature-name>
```

### 2. Create context.go

File: `internal/steps/<feature-name>/context.go`

```go
package myfeature

import (
    "fmt"
    
    "github.com/cucumber/godog"
    "github.com/openshift/log-collection-bdd/internal/steps/cluster"
)

// MyFeatureContext holds the state for your feature tests
type MyFeatureContext struct {
    *cluster.ClusterContext
    // Add feature-specific fields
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
    sc.Step(`^my feature step$`, fc.myFeatureStep)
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

### 3. Create step implementation files

File: `internal/steps/<feature-name>/my_scenario_steps.go`

```go
package myfeature

import (
    "fmt"
    "github.com/cucumber/godog"
)

// Step implementations
func (fc *MyFeatureContext) myFeatureStep() error {
    // Access inherited cluster resources
    nodes, err := fc.K8sClient.CoreV1().Nodes().List(fc.Ctx, ...)
    
    // Access feature-specific state
    fc.myState = "updated"
    
    return nil
}
```

**File Organization Pattern**:
- `context.go` - Context type, constructor, and registration
- `<scenario>_steps.go` - Step implementations grouped by scenario/feature area
- Split steps into multiple files as the feature grows

### 4. Wire into main_test.go

```go
import (
    "github.com/openshift/log-collection-bdd/internal/steps/metrics"
    "github.com/openshift/log-collection-bdd/internal/steps/myfeature"
)

func InitializeScenario(sc *godog.ScenarioContext) {
    metrics.RegisterDiscardedLogsSteps(sc)
    myfeature.RegisterMyFeatureSteps(sc)
}
```

## Benefits of This Architecture

### 1. Code Reuse
- Common cluster setup logic is written once in `ClusterContext`
- Feature contexts inherit all cluster resources automatically
- No duplication of client initialization or common steps

### 2. Separation of Concerns
- `ClusterContext`: cluster-level resources
- Feature contexts: domain-specific test logic
- Clear ownership and responsibility boundaries

### 3. Testability
- Each context can be tested independently
- Mock cluster resources for unit testing
- Feature contexts can mock inherited behavior if needed

### 4. Maintainability
- Changes to cluster setup affect all features automatically
- New cluster resources are immediately available to all contexts
- Easy to add new feature test suites

### 5. Consistency
- All features use the same cluster clients
- Consistent error handling patterns
- Uniform approach to resource management

## Testing Patterns

### Background Steps (Common)

Background steps that appear in multiple features should be in `ClusterContext`:

```gherkin
Background:
  Given a running OpenShift cluster
  And the cluster-logging-operator is deployed
  And Prometheus monitoring is available
```

### Feature-Specific Steps

Steps unique to a feature belong in the feature context:

```gherkin
Scenario: Metrics test
  Given a ClusterLogForwarder with max_line_bytes set to 1024
  When the application logs a line exceeding 1024 bytes
  Then the log_discarded_bytes_total metric should increase
```

### Shared Resources

Access cluster resources through the embedded context:

```go
func (mc *MetricsContext) queryMetric(name string) error {
    // Use inherited PromClient
    result, _, err := mc.PromClient.Query(mc.Ctx, name, time.Now())
    if err != nil {
        return err
    }
    
    // Store in feature-specific state
    mc.metricValues[name] = extractValue(result)
    return nil
}
```

## Future Extensions

### Potential New Contexts

- **ForwardingContext** - Log forwarding scenarios
- **CollectionContext** - Log collection behavior
- **TransformationContext** - Log transformation/filtering
- **AuthContext** - Authentication and authorization

### Cross-Feature Scenarios

If scenarios span multiple domains:

```go
type IntegrationContext struct {
    *cluster.ClusterContext
    *metrics.MetricsContext
    *forwarding.ForwardingContext
}
```

Or compose at the scenario level by registering multiple contexts.

## Guidelines

### When to Add to ClusterContext

Add to `ClusterContext` when:
- The resource/step is needed by multiple features
- It's truly cluster-level (not feature-specific)
- It provides foundational capabilities

### When to Create a Feature Context

Create a new feature context when:
- You have a distinct functional area to test
- The state doesn't belong in existing contexts
- The steps are cohesive and related

### When to Extend Existing Context

Extend an existing feature context when:
- The new scenarios fit the existing domain
- The state naturally belongs together
- You're adding variations of existing behavior
