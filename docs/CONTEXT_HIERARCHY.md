# Context Hierarchy

This document explains the hierarchical context structure used in the BDD test framework.

## Overview

The test framework uses a **layered context pattern** where specialized contexts build upon more general ones through composition. This allows:

- **Code reuse** - Common functionality is defined once in base contexts
- **Separation of concerns** - Each layer handles a specific domain
- **Flexibility** - Tests can use the appropriate level of context for their needs

## Context Layers

```
┌─────────────────────────────────────┐
│       ClusterContext                │  Base layer
│  - K8s client                       │
│  - Prometheus client                │
│  - Common cluster steps             │
└──────────────┬──────────────────────┘
               │ embedded in
               ↓
┌─────────────────────────────────────┐
│  ClusterLogForwarderContext         │  CLF layer
│  - ClusterContext (embedded)        │
│  - CLF name                          │
│  - MaxMessageSize                    │
│  - CLF management steps              │
└──────────────┬──────────────────────┘
               │ embedded in
               ↓
┌─────────────────────────────────────┐
│      MetricsContext                 │  Metrics layer
│  - ClusterLogForwarderContext       │
│  - Test applications                │
│  - Metric values                    │
│  - Alert state                      │
│  - Metrics validation steps         │
└─────────────────────────────────────┘
```

## Layer Details

### 1. ClusterContext (Base Layer)

**Package**: `internal/steps/cluster`

**Purpose**: Provides cluster-level resources and operations

**Responsibilities**:
- Kubernetes client creation and configuration
- Prometheus client creation and authentication
- Environment detection (in-cluster vs local)
- Common cluster validation steps

**State**:
```go
type ClusterContext struct {
    K8sClient  *kubernetes.Clientset  // Kubernetes API client
    PromClient promv1.API              // Prometheus API client
    Config     *rest.Config            // K8s REST config
    Ctx        context.Context         // Go context
}
```

**Steps Provided**:
- `a running OpenShift cluster`
- `the cluster-logging-operator is deployed`
- `Prometheus monitoring is available`

**Usage**: Used by tests that only need basic cluster access without CLF or metrics

### 2. ClusterLogForwarderContext (CLF Layer)

**Package**: `internal/steps/clusterlogforwarder`

**Purpose**: Manages ClusterLogForwarder custom resources

**Responsibilities**:
- Creating and updating ClusterLogForwarder CRs
- Configuring input tuning (MaxMessageSize, etc.)
- Managing log collection settings
- Verifying CLF operational status

**State**:
```go
type ClusterLogForwarderContext struct {
    *cluster.ClusterContext       // Embedded - provides cluster access
    clfName        string          // Name of the CLF instance
    maxMessageSize int             // Input tuning MaxMessageSize setting
}
```

**Steps Provided**:
- `a ClusterLogForwarder with input tuning MaxMessageSize set to <n>`
- `input tuning MaxMessageSize is set to <n>`
- `a ClusterLogForwarder with default configuration`
- `a ClusterLogForwarder collecting <type> logs`
- `a ClusterLogForwarder is collecting logs`

**Usage**: Used by tests focused on CLF configuration without metrics validation

### 3. MetricsContext (Metrics Layer)

**Package**: `internal/steps/metrics`

**Purpose**: Validates Prometheus metrics and alerts

**Responsibilities**:
- Managing test applications that generate logs
- Querying Prometheus for metric values
- Validating metric labels and values
- Checking alert firing and resolution
- Verifying metric behavior over time

**State**:
```go
type MetricsContext struct {
    *clusterlogforwarder.ClusterLogForwarderContext  // Embedded - provides CLF + cluster
    namespace    string                              // Namespace for test resources
    testAppPods  map[string]*corev1.Pod              // Test application pods
    metricValues map[string]float64                  // Cached metric query results
    alertsFired  []string                            // List of fired alerts
}
```

**Steps Provided**:
- All CLusterLogForwarderContext steps (inherited)
- Test application management steps
- Metric validation steps (`log_discarded_bytes_total`, `log_logged_bytes_total`)
- Alert validation steps
- Prometheus query steps

**Usage**: Used by tests that validate metrics behavior (like LOG-6384 discarded logs metric)

## Composition Pattern

### Embedding (Not Inheritance)

Go doesn't have inheritance, but uses **embedding** to compose types:

```go
type MetricsContext struct {
    *clusterlogforwarder.ClusterLogForwarderContext  // Embedded pointer
    // ... additional fields
}
```

**What this provides**:
1. **Automatic field access** - `mc.K8sClient` works even though K8sClient is in ClusterContext
2. **Method promotion** - Methods on embedded types are automatically available
3. **Explicit when needed** - Can still access `mc.ClusterContext.K8sClient` explicitly

### Initialization Chain

Each context initializes its parent:

```go
// 1. MetricsContext creation
func NewMetricsContext() (*MetricsContext, error) {
    // 2. Creates ClusterLogForwarderContext
    clfCtx, err := clusterlogforwarder.NewClusterLogForwarderContext()
    
    return &MetricsContext{
        ClusterLogForwarderContext: clfCtx,  // Embeds CLF context
        // ... initialize metrics-specific state
    }
}

// 3. ClusterLogForwarderContext creation
func NewClusterLogForwarderContext() (*ClusterLogForwarderContext, error) {
    // 4. Creates ClusterContext
    clusterCtx, err := cluster.NewClusterContext()
    
    return &ClusterLogForwarderContext{
        ClusterContext: clusterCtx,  // Embeds cluster context
        // ... initialize CLF-specific state
    }
}

// 5. ClusterContext creation (base)
func NewClusterContext() (*ClusterContext, error) {
    // Creates K8s client, Prometheus client, etc.
    // No parent to initialize - this is the base
}
```

### Step Registration Chain

Each context registers its steps AND parent steps:

```go
// MetricsContext.RegisterSteps
func (mc *MetricsContext) RegisterSteps(sc *godog.ScenarioContext) {
    // 1. Register CLF steps (which includes cluster steps)
    mc.ClusterLogForwarderContext.RegisterSteps(sc)
    
    // 2. Register metrics-specific steps
    sc.Step(`^a test application...`, mc.aTestApplication...)
    sc.Step(`^the log_discarded_bytes_total metric should increase$`, ...)
}

// ClusterLogForwarderContext.RegisterSteps
func (cc *ClusterLogForwarderContext) RegisterSteps(sc *godog.ScenarioContext) {
    // 1. Register common cluster steps
    cc.ClusterContext.RegisterCommonSteps(sc)
    
    // 2. Register CLF-specific steps
    sc.Step(`^a ClusterLogForwarder with...`, cc.aClusterLogForwarderWith...)
}

// ClusterContext.RegisterCommonSteps
func (cc *ClusterContext) RegisterCommonSteps(sc *godog.ScenarioContext) {
    // Register base cluster steps
    sc.Step(`^a running OpenShift cluster$`, cc.aRunningOpenShiftCluster)
    sc.Step(`^the cluster-logging-operator is deployed$`, ...)
}
```

**Result**: A test using MetricsContext gets ALL steps from all three layers.

## Usage Examples

### Example 1: Metrics Test (Uses All Layers)

```gherkin
Feature: Discarded Logs Metric
  Background:
    Given a running OpenShift cluster              # ClusterContext
    And the cluster-logging-operator is deployed   # ClusterContext
    And Prometheus monitoring is available         # ClusterContext

  Scenario: Metric increases when logs discarded
    Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024  # CLF Context
    And a test application that generates oversized log lines                 # MetricsContext
    When the application logs a line exceeding 1024 bytes                     # MetricsContext
    Then the log_discarded_bytes_total metric should increase                 # MetricsContext
```

### Example 2: CLF Test (Uses CLF + Cluster Layers)

```gherkin
Feature: ClusterLogForwarder Configuration
  Background:
    Given a running OpenShift cluster              # ClusterContext
    And the cluster-logging-operator is deployed   # ClusterContext

  Scenario: Configure MaxMessageSize
    Given a ClusterLogForwarder with default configuration      # CLF Context
    When input tuning MaxMessageSize is set to 2048             # CLF Context
    Then a ClusterLogForwarder is collecting logs               # CLF Context
```

### Example 3: Cluster Test (Uses Only Base Layer)

```gherkin
Feature: Cluster Validation
  Scenario: Operator is deployed
    Given a running OpenShift cluster              # ClusterContext
    Then the cluster-logging-operator is deployed  # ClusterContext
```

## Benefits

### 1. Code Reuse

**Before** (without hierarchy):
```go
// MetricsContext would need to duplicate cluster client creation
func NewMetricsContext() (*MetricsContext, error) {
    k8sClient, config, err := newKubernetesClient()  // Duplicated
    promClient, err := newPrometheusClient(config)   // Duplicated
    // ... metrics-specific setup
}

// ClusterLogForwarderContext would also duplicate
func NewClusterLogForwarderContext() (*ClusterLogForwarderContext, error) {
    k8sClient, config, err := newKubernetesClient()  // Duplicated again!
    promClient, err := newPrometheusClient(config)   // Duplicated again!
    // ... CLF-specific setup
}
```

**After** (with hierarchy):
```go
// Cluster client creation happens ONCE in ClusterContext
// All other contexts inherit it through embedding
```

### 2. Separation of Concerns

Each layer has a clear, single responsibility:

- **ClusterContext**: "How do I talk to the cluster?"
- **ClusterLogForwarderContext**: "How do I manage ClusterLogForwarder resources?"
- **MetricsContext**: "How do I validate metrics and alerts?"

### 3. Testability

You can test each layer independently:

```go
// Test cluster connectivity without CLF or metrics
func TestClusterConnection(t *testing.T) {
    ctx, err := cluster.NewClusterContext()
    // Test K8s client, Prometheus client, etc.
}

// Test CLF operations without metrics validation
func TestCLFCreation(t *testing.T) {
    ctx, err := clusterlogforwarder.NewClusterLogForwarderContext()
    // Test CLF CR creation, updates, etc.
}

// Test metrics validation (uses full stack)
func TestMetricsValidation(t *testing.T) {
    ctx, err := metrics.NewMetricsContext()
    // Test metric queries, alert validation, etc.
}
```

### 4. Flexibility

Tests can use the appropriate level:

- Simple cluster tests → `ClusterContext`
- CLF configuration tests → `ClusterLogForwarderContext`
- Metrics validation tests → `MetricsContext`

No test is forced to include unnecessary complexity.

## Adding New Layers

To add a new context layer:

1. **Create the package**:
   ```bash
   mkdir -p internal/steps/newlayer
   ```

2. **Define the context** (`context.go`):
   ```go
   package newlayer
   
   import "github.com/openshift/log-collection-bdd/internal/steps/parentlayer"
   
   type NewLayerContext struct {
       *parentlayer.ParentContext  // Embed parent
       // ... new fields
   }
   
   func NewNewLayerContext() (*NewLayerContext, error) {
       parent, err := parentlayer.NewParentContext()
       if err != nil {
           return nil, err
       }
       
       return &NewLayerContext{
           ParentContext: parent,
           // ... initialize new fields
       }, nil
   }
   
   func (nc *NewLayerContext) RegisterSteps(sc *godog.ScenarioContext) {
       // Register parent steps
       nc.ParentContext.RegisterSteps(sc)
       
       // Register new steps
       sc.Step(`^new step pattern$`, nc.newStepImplementation)
   }
   ```

3. **Implement steps** (`newlayer_steps.go`):
   ```go
   package newlayer
   
   func (nc *NewLayerContext) newStepImplementation() error {
       // Access parent fields: nc.K8sClient, nc.PromClient, etc.
       // Access new fields: nc.newField
       return nil
   }
   ```

## File Organization

```
internal/steps/
├── cluster/                    # Base layer
│   ├── context.go              # ClusterContext definition
│   ├── kubernetes_client.go    # K8s client creation
│   ├── kubernetes_steps.go     # K8s step implementations
│   ├── prometheus_client.go    # Prometheus client creation
│   └── prometheus_steps.go     # Prometheus step implementations
│
├── clusterlogforwarder/        # CLF layer
│   ├── context.go              # ClusterLogForwarderContext definition
│   └── clusterlogforwarder_steps.go  # CLF step implementations
│
└── metrics/                    # Metrics layer
    ├── context.go              # MetricsContext definition
    └── discarded_logs_steps.go # Metrics step implementations
```

## See Also

- [ARCHITECTURE.md](ARCHITECTURE.md) - Overall architecture patterns
- [VALIDATION.md](VALIDATION.md) - Validation strategies
- [RUNNING.md](RUNNING.md) - Running tests with different contexts
