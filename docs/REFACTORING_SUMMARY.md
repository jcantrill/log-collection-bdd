# Refactoring Summary

## Overview

The BDD test framework has been refactored to follow a clean, scalable architecture with clear separation of concerns.

## File Structure

```
internal/steps/
├── cluster/
│   └── context.go                  (91 lines)  - Shared cluster resources
└── metrics/
    ├── context.go                  (112 lines) - Metrics context and registration
    └── discarded_logs_steps.go     (311 lines) - Step implementations

Total: 514 lines across 3 files
```

## Architecture Layers

### Layer 1: ClusterContext (`internal/steps/cluster/context.go`)

**Purpose**: Provides foundational cluster resources shared across all features

**Exports**:
- `K8sClient` - Kubernetes API client
- `PromClient` - Prometheus API client
- `Config` - Kubernetes REST configuration
- `Ctx` - Context for all operations

**Functions**:
- `NewClusterContext()` - Initialize cluster connections
- `RegisterCommonSteps()` - Register background steps

**Common Steps**:
1. `a running OpenShift cluster`
2. `the cluster-logging-operator is deployed`
3. `Prometheus monitoring is available`

### Layer 2: MetricsContext (`internal/steps/metrics/`)

**Purpose**: Handle metrics and alerting test scenarios

**File Organization**:

#### context.go (112 lines)
- `MetricsContext` type definition
- `NewMetricsContext()` constructor
- `RegisterSteps()` method - Registers all metrics-related steps
- `RegisterDiscardedLogsSteps()` - Convenience function for main_test.go

**Key Design**: 
- Context definition and registration in one file
- Step implementations in separate files
- Clean entry point for understanding the feature

#### discarded_logs_steps.go (311 lines)
- 60+ step implementation functions
- Organized by Given/When/Then sections
- All steps operate on `MetricsContext`
- Focus purely on step logic, not registration

**State Management**:
```go
type MetricsContext struct {
    *cluster.ClusterContext  // Inherited resources
    namespace      string    // Feature-specific state
    clfName        string
    maxMessageSize int       // ClusterLogForwarder input tuning MaxMessageSize
    testAppPods    map[string]*corev1.Pod
    metricValues   map[string]float64
    alertsFired    []string
}
```

## Key Design Patterns

### 1. Composition over Inheritance

```go
type MetricsContext struct {
    *cluster.ClusterContext  // Embed, don't inherit
    // Feature-specific fields
}
```

**Benefits**:
- Access cluster resources: `mc.K8sClient`, `mc.PromClient`
- No code duplication
- Type-safe composition

### 2. Separation of Context and Steps

**Before** (original):
```
discarded_logs_steps.go
├── Context definition
├── Constructor
├── Registration function
└── Step implementations (all in one file)
```

**After** (refactored):
```
context.go                      discarded_logs_steps.go
├── Context definition          ├── Given steps
├── Constructor                 ├── When steps
├── RegisterSteps() method      └── Then steps
└── Convenience function
```

**Benefits**:
- Clear responsibility boundaries
- Easy to add new step files
- Context definition is the single source of truth

### 3. Method-based Registration

```go
// In context.go
func (mc *MetricsContext) RegisterSteps(sc *godog.ScenarioContext) {
    mc.ClusterContext.RegisterCommonSteps(sc)
    sc.Step(`^step pattern$`, mc.stepImplementation)
    // ... all step registrations
}

// Convenience wrapper for main_test.go
func RegisterDiscardedLogsSteps(sc *godog.ScenarioContext) {
    mc, _ := NewMetricsContext()
    mc.RegisterSteps(sc)
}
```

**Benefits**:
- Context has single method to register all its steps
- Easy to test registration separately
- Convenience function keeps main_test.go simple

## Scalability

### Adding New Step Files to Metrics

As the metrics feature grows:

```
internal/steps/metrics/
├── context.go                    # No changes needed
├── discarded_logs_steps.go      # Existing
├── throughput_steps.go          # New: Add throughput testing steps
└── latency_steps.go             # New: Add latency testing steps
```

**Steps**:
1. Add new `*_steps.go` file
2. Implement functions on `*MetricsContext`
3. Register in `context.go` `RegisterSteps()` method
4. No changes to main_test.go needed

### Adding New Feature Contexts

```
internal/steps/
├── cluster/
│   └── context.go
├── metrics/
│   ├── context.go
│   └── *.go
└── forwarding/                   # New feature
    ├── context.go               # ForwardingContext, RegisterSteps()
    └── output_steps.go          # Step implementations
```

**Steps**:
1. Create `internal/steps/<feature>/` directory
2. Create `context.go` with context type and registration
3. Create step implementation files
4. Add to `main_test.go`:
   ```go
   forwarding.RegisterForwardingSteps(sc)
   ```

## Migration Path

### Before Refactoring

```go
// Everything in discarded_logs_steps.go
type DiscardedLogsContext struct {
    k8sClient  *kubernetes.Clientset
    promClient promv1.API
    // ... plus feature-specific fields
}

func NewDiscardedLogsContext() (*DiscardedLogsContext, error) {
    // Initialize k8s client
    // Initialize prom client
    // ...
}

func RegisterDiscardedLogsSteps(sc *godog.ScenarioContext) {
    tc := NewDiscardedLogsContext()
    sc.Step(..., tc.method)
    // ... 60+ step registrations
}

// Background step implementations (duplicated across features)
func (tc *DiscardedLogsContext) aRunningOpenShiftCluster() error { ... }

// Feature-specific step implementations
func (tc *DiscardedLogsContext) aClusterLogForwarder...() error { ... }
```

**Issues**:
- Background steps would be duplicated in each feature
- Context initialization duplicated
- Single large file
- No clear separation

### After Refactoring

```go
// cluster/context.go
type ClusterContext struct {
    K8sClient  *kubernetes.Clientset
    PromClient promv1.API
    // ...
}

func (cc *ClusterContext) RegisterCommonSteps(sc *godog.ScenarioContext) {
    sc.Step(`^a running OpenShift cluster$`, cc.aRunningOpenShiftCluster)
    // ...
}

// metrics/context.go
type MetricsContext struct {
    *cluster.ClusterContext  // Compose, don't duplicate
    // Feature-specific fields only
}

func (mc *MetricsContext) RegisterSteps(sc *godog.ScenarioContext) {
    mc.ClusterContext.RegisterCommonSteps(sc)  // Reuse!
    sc.Step(..., mc.method)
}

func RegisterDiscardedLogsSteps(sc *godog.ScenarioContext) {
    mc := NewMetricsContext()
    mc.RegisterSteps(sc)
}

// metrics/discarded_logs_steps.go
// Only feature-specific step implementations
func (mc *MetricsContext) aClusterLogForwarder...() error { ... }
```

**Benefits**:
- No duplication of cluster setup
- Clear file responsibilities
- Easy to extend
- Scalable to many features

## Best Practices Established

1. **One context.go per feature package**
   - Contains context type, constructor, and registration
   - Single source of truth

2. **Separate step implementations**
   - `*_steps.go` files contain only step functions
   - Can split across multiple files by scenario

3. **Embed ClusterContext**
   - Access shared resources without duplication
   - Call `RegisterCommonSteps()` to get background steps

4. **Provide convenience function**
   - `Register*Steps()` function for main_test.go
   - Hides initialization details

5. **Clear naming**
   - `context.go` always contains the context
   - `*_steps.go` contains step implementations
   - Function names match step patterns

## Documentation Updates

All documentation has been updated to reflect the new structure:

- **README.md** - Updated project structure and examples
- **QUICKSTART.md** - Updated implementation examples
- **ARCHITECTURE.md** - Comprehensive architecture guide with new file organization pattern
- **REFACTORING_SUMMARY.md** (this file) - Complete refactoring overview

## Validation

The refactored code maintains 100% feature compatibility:

- ✅ Same 60+ step definitions
- ✅ Same MetricsContext state management
- ✅ Same cluster resource access
- ✅ Same registration in main_test.go
- ✅ Improved separation of concerns
- ✅ Better scalability for future features

## Next Steps

1. **Implement pending steps** - Many steps return `godog.ErrPending`
2. **Add new features** - Use the established pattern for forwarding, collection, etc.
3. **Add helper utilities** - Common test utilities in `internal/helpers/`
4. **Add integration tests** - Test the contexts and step registration
