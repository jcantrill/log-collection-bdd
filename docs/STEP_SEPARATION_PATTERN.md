# Step Separation Pattern: Build vs Create

This document explains the separation between building ClusterLogForwarder specs and creating them in the cluster.

## Overview

The BDD framework uses a **two-phase pattern** for ClusterLogForwarder resources:

1. **Build Phase** - Construct the CLF spec in memory (Given steps)
2. **Create Phase** - Apply the CLF to the cluster (explicit step)

This separation provides better control over test flow and makes scenarios more explicit.

## Pattern

### Phase 1: Build the Spec (Given Steps)

Configuration steps build the CLF spec without creating it in the cluster:

```gherkin
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
```

**What happens**:
- Creates a CLF object in memory (`cc.clf`)
- Uses the builder pattern to configure inputs, outputs, pipelines
- **Does NOT** create the resource in the cluster
- Stores the reference in the context for later use

**Implementation**:
```go
func (cc *ClusterLogForwarderContext) aClusterLogForwarderWithMaxMessageSize(maxBytes int) error {
    cc.maxMessageSize = maxBytes

    // Build the spec in memory
    cc.clf = &obs.ClusterLogForwarder{
        ObjectMeta: metav1.ObjectMeta{
            Name:      cc.clfName,
            Namespace: defaultNamespace,
        },
    }

    obstestruntime.NewClusterLogForwarderBuilder(cc.clf).
        FromInput(obs.InputTypeApplication, func(spec *obs.InputSpec) {
            spec.Application.Tuning = &obs.ContainerInputTuningSpec{
                MaxMessageSize: resource.NewQuantity(int64(maxBytes), resource.BinarySI),
            }
        }).
        ToHttpOutput(func(output *obs.OutputSpec) {
            output.HTTP.URL = "http://localhost:8080"
            output.HTTP.Method = "POST"
        })

    return nil  // ← No cluster interaction
}
```

### Phase 2: Create the Resource (Explicit Step)

An explicit step creates the CLF in the cluster:

```gherkin
And I create the ClusterLogForwarder
```

**What happens**:
1. Creates ServiceAccount with ClusterRole bindings
   - ServiceAccount: `log-collection-bdd` in `openshift-logging`
   - Binds to: `collect-application-logs`, `collect-infrastructure-logs`, `collect-audit-logs`, `logging-collector-logs-writer`
2. Associates ServiceAccount with the CLF spec
   - Sets `spec.serviceAccount.name` to `log-collection-bdd`
3. Creates the ClusterLogForwarder resource in the cluster
   - Serializes CLF to JSON
   - POSTs to Kubernetes API
   - Operator reconciles and creates collector pods using the ServiceAccount

**Implementation**:
```go
func (cc *ClusterLogForwarderContext) iCreateTheClusterLogForwarder() error {
    if cc.clf == nil {
        return fmt.Errorf("no ClusterLogForwarder spec has been built - use a configuration step first")
    }

    return cc.createClusterLogForwarder(cc.clf)
}
```

## Example Scenarios

### Example 1: Basic Flow

```gherkin
Scenario: Metric is exposed when logs are discarded
  Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
  And I create the ClusterLogForwarder                    # ← Explicit create
  And a test application that generates oversized log lines
  When the application logs a line exceeding 1024 bytes
  Then the log_discarded_bytes_total metric should increase
```

**Timeline**:
1. Build CLF spec with MaxMessageSize=1024 (in memory)
2. Create CLF in cluster → operator reconciles → collector pods start
3. Deploy test application
4. Generate logs → collector discards oversized logs
5. Query Prometheus metrics

### Example 2: Multiple Configuration Steps

```gherkin
Scenario: Configure multiple aspects before creating
  Given a ClusterLogForwarder with default configuration
  And input tuning MaxMessageSize is set to 2048           # ← Modifies spec
  And a ClusterLogForwarder collecting application logs     # ← Modifies spec
  And I create the ClusterLogForwarder                      # ← Single create
  When the application logs a line exceeding 2048 bytes
  Then the log_discarded_bytes_total metric should increase
```

**Timeline**:
1. Build default CLF spec
2. Update spec: set MaxMessageSize=2048
3. Update spec: add application input
4. Create CLF in cluster (one resource with all modifications)

### Example 3: Implicit Create (Legacy Pattern)

Some scenarios may still use implicit creation for backward compatibility:

```gherkin
Scenario: Legacy implicit create
  Given a ClusterLogForwarder is collecting logs    # ← Implicitly creates
  When the application logs normally
  Then metrics should be available
```

**Note**: New scenarios should use the explicit pattern.

## Benefits of Separation

### 1. Explicit Control

**Before** (implicit):
```gherkin
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
# Is it created? When? Tests are unclear.
```

**After** (explicit):
```gherkin
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
And I create the ClusterLogForwarder
# Clear: CLF is created at this exact point
```

### 2. Multi-Step Configuration

Build complex specs from multiple steps before creating:

```gherkin
Given a ClusterLogForwarder with default configuration
And input tuning MaxMessageSize is set to 1024
And input tuning RateLimitPerContainer is set to 100
And a custom output "my-output" for HTTP
And I create the ClusterLogForwarder
```

Each step modifies `cc.clf`, final create applies everything.

### 3. Test Ordering Flexibility

Control when the resource is created relative to other setup:

```gherkin
# Create test resources before CLF
Given a test namespace "my-namespace"
And a test secret "my-secret" with credentials
And a ClusterLogForwarder using secret "my-secret"
And I create the ClusterLogForwarder

# vs

# Create CLF before test resources
Given a ClusterLogForwarder with default configuration
And I create the ClusterLogForwarder
And a test application that generates logs
```

### 4. Validation Before Creation

Validate the spec before creating it:

```gherkin
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
Then the ClusterLogForwarder spec should be valid    # ← Validate in memory
And I create the ClusterLogForwarder                 # ← Only create if valid
```

### 5. Error Testing

Test error conditions without cluster interaction:

```gherkin
Scenario: Invalid configuration detected
  Given a ClusterLogForwarder with input tuning MaxMessageSize set to -1
  Then the ClusterLogForwarder spec should be invalid
  # Don't create - test spec validation only
```

### 6. Cleanup Management

Easier to track what needs cleanup:

```go
// AfterScenario hook
func (cc *ClusterLogForwarderContext) cleanup() {
    if cc.clf != nil && cc.clf.CreationTimestamp.IsZero() {
        // Spec built but never created - no cleanup needed
        return
    }
    
    if cc.clf != nil {
        // CLF was created - delete it
        cc.deleteClusterLogForwarder()
    }
}
```

## Implementation Pattern

### Configuration Steps (Build)

These steps modify `cc.clf` without creating it:

```go
// Pattern for configuration steps
func (cc *ClusterLogForwarderContext) configurationStep(params) error {
    // Initialize CLF if not exists
    if cc.clf == nil {
        cc.clf = &obs.ClusterLogForwarder{
            ObjectMeta: metav1.ObjectMeta{
                Name:      cc.clfName,
                Namespace: defaultNamespace,
            },
        }
    }

    // Modify the spec
    obstestruntime.NewClusterLogForwarderBuilder(cc.clf).
        // ... builder calls

    return nil  // No cluster interaction
}
```

### Creation Step

Single responsibility: create what's in `cc.clf`:

```go
func (cc *ClusterLogForwarderContext) iCreateTheClusterLogForwarder() error {
    if cc.clf == nil {
        return fmt.Errorf("no ClusterLogForwarder spec has been built")
    }

    return cc.createClusterLogForwarder(cc.clf)
}
```

### Helper: createClusterLogForwarder

Does the actual API call:

```go
func (cc *ClusterLogForwarderContext) createClusterLogForwarder(clf *obs.ClusterLogForwarder) error {
    clf.TypeMeta = metav1.TypeMeta{
        APIVersion: "observability.openshift.io/v1",
        Kind:       "ClusterLogForwarder",
    }

    jsonBytes, err := runtime.Encode(scheme.Codecs.LegacyCodec(obs.GroupVersion), clf)
    if err != nil {
        return fmt.Errorf("failed to encode CLF: %w", err)
    }

    result := cc.K8sClient.CoreV1().RESTClient().Post().
        AbsPath("/apis/observability.openshift.io/v1/namespaces/" + defaultNamespace + "/clusterlogforwarders").
        Body(jsonBytes).
        Do(cc.Ctx)

    return result.Error()
}
```

## Step Naming Conventions

### Configuration Steps (Build Phase)

Use present tense, descriptive names:

- ✅ `a ClusterLogForwarder with input tuning MaxMessageSize set to {n}`
- ✅ `a ClusterLogForwarder with default configuration`
- ✅ `a ClusterLogForwarder collecting {type} logs`
- ✅ `input tuning MaxMessageSize is set to {n}`

### Creation Step (Create Phase)

Use imperative, action-oriented names:

- ✅ `I create the ClusterLogForwarder`
- ❌ `the ClusterLogForwarder is created` (passive, unclear actor)
- ❌ `create ClusterLogForwarder` (missing subject)

### Verification Steps

Use present/past tense for state checks:

- ✅ `a ClusterLogForwarder is collecting logs`
- ✅ `the ClusterLogForwarder was created successfully`

## Common Patterns

### Pattern 1: Simple Create

```gherkin
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
And I create the ClusterLogForwarder
```

### Pattern 2: Multi-Step Configuration

```gherkin
Given a ClusterLogForwarder with default configuration
And input tuning MaxMessageSize is set to 1024
And a custom filter "my-filter" for JSON parsing
And I create the ClusterLogForwarder
```

### Pattern 3: Conditional Create

```gherkin
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
When I validate the ClusterLogForwarder spec
Then the spec should be valid
When I create the ClusterLogForwarder
Then the ClusterLogForwarder should be created successfully
```

### Pattern 4: Modify and Update

```gherkin
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
And I create the ClusterLogForwarder
When input tuning MaxMessageSize is set to 2048
And I update the ClusterLogForwarder
Then the MaxMessageSize should be 2048
```

## Migration from Implicit to Explicit

### Before (Implicit)

```gherkin
Scenario: Old implicit pattern
  Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
  # CLF created automatically? Unclear when.
  When the application logs a line exceeding 1024 bytes
  Then the log_discarded_bytes_total metric should increase
```

### After (Explicit)

```gherkin
Scenario: New explicit pattern
  Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
  And I create the ClusterLogForwarder
  # CLF created at this exact point - clear and explicit
  When the application logs a line exceeding 1024 bytes
  Then the log_discarded_bytes_total metric should increase
```

### Migration Strategy

1. **Update feature files** - Add explicit create step
2. **Refactor configuration steps** - Remove implicit creation
3. **Update tests** - Verify new flow works
4. **Document** - Update examples and guides

## Best Practices

### 1. Always Build Before Create

```gherkin
# Good
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
And I create the ClusterLogForwarder

# Bad - no spec built
And I create the ClusterLogForwarder
```

### 2. Single Create Per Scenario

```gherkin
# Good - one create
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
And I create the ClusterLogForwarder

# Bad - multiple creates
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
And I create the ClusterLogForwarder
And I create the ClusterLogForwarder  # ← Duplicate create
```

### 3. Create Before Using

```gherkin
# Good - create before use
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
And I create the ClusterLogForwarder
And a test application that generates logs    # ← Uses CLF

# Bad - use before create
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
And a test application that generates logs    # ← CLF doesn't exist yet
And I create the ClusterLogForwarder
```

### 4. Verify Creation Success

```gherkin
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
When I create the ClusterLogForwarder
Then the ClusterLogForwarder should be created successfully
And the collector pods should be ready
```

## Future Enhancements

Potential improvements to this pattern:

### 1. Update Step

```gherkin
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
And I create the ClusterLogForwarder
When input tuning MaxMessageSize is set to 2048
And I update the ClusterLogForwarder    # ← Apply changes to existing CLF
```

### 2. Delete Step

```gherkin
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
And I create the ClusterLogForwarder
When I delete the ClusterLogForwarder
Then the ClusterLogForwarder should be deleted
```

### 3. Validation Step

```gherkin
Given a ClusterLogForwarder with input tuning MaxMessageSize set to -1
When I validate the ClusterLogForwarder spec
Then the validation should fail with "MaxMessageSize must be positive"
```

### 4. Wait for Ready Step

```gherkin
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
And I create the ClusterLogForwarder
When I wait for the ClusterLogForwarder to be ready
Then the collector pods should be running
```

## See Also

- [CONTEXT_HIERARCHY.md](CONTEXT_HIERARCHY.md) - Context composition pattern
- [BUILDER_PATTERN_EXAMPLES.md](BUILDER_PATTERN_EXAMPLES.md) - CLF builder usage
- [IMPLEMENTATION_LOG.md](IMPLEMENTATION_LOG.md) - Implementation progress
