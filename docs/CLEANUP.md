# Cleanup Strategy

This document explains how the BDD test framework cleans up resources after each scenario.

## Overview

The framework uses an **automatic cleanup strategy** that removes all test resources after each scenario completes, ensuring:
- Clean state for the next scenario
- No resource leaks
- Consistent test environment
- Proper resource lifecycle management

## Automatic Cleanup

### Per-Scenario Cleanup

After **every scenario**, the framework automatically cleans up:

1. **ClusterLogForwarder** - The CLF created during the scenario
2. **ServiceAccount** - The test ServiceAccount
3. **ClusterRoleBindings** - All ClusterRoleBindings for the ServiceAccount
4. **Test Applications** - Test pods/deployments (when implemented)

### How It Works

The cleanup is registered as a Godog `After` hook:

```go
func (cc *ClusterLogForwarderContext) RegisterSteps(sc *godog.ScenarioContext) {
    // ... step registrations

    // Register cleanup hook - runs after each scenario
    sc.After(func(ctx context.Context, sc *godog.Scenario, err error) (context.Context, error) {
        cleanupErr := cc.CleanupScenario()
        if cleanupErr != nil {
            fmt.Printf("Warning: Scenario cleanup failed: %v\n", cleanupErr)
        }
        return ctx, err
    })
}
```

**Key points**:
- Runs after **every** scenario (pass or fail)
- Logs cleanup errors but doesn't fail the scenario
- Scenario result reflects test outcome, not cleanup issues

## Cleanup Functions

### CleanupScenario()

Cleans up resources created in the current scenario.

**What it does**:
```go
func (cc *ClusterLogForwarderContext) CleanupScenario() error {
    // 1. Delete ClusterLogForwarder
    cc.deleteClusterLogForwarder()
    
    // 2. Delete ServiceAccount and ClusterRoleBindings
    cc.cleanupServiceAccount()
    
    // 3. Delete test applications (TODO)
    
    return nil
}
```

**Resources cleaned**:
- ClusterLogForwarder: `instance` in `openshift-logging`
- ServiceAccount: `log-collection-bdd` in `openshift-logging`
- ClusterRoleBindings: All 4 bindings created for the ServiceAccount

**Safe to run multiple times**: Uses `errors.IsNotFound()` checks

### CleanupAll()

Comprehensive cleanup of **all** BDD test resources (not just current scenario).

**What it does**:
```go
func (cc *ClusterLogForwarderContext) CleanupAll() error {
    // Delete all CLFs with label managed=bdd-tests
    cc.deleteAllTestClusterLogForwarders()
    
    // Delete all ServiceAccounts with label managed=bdd-tests
    cc.deleteAllTestServiceAccounts()
    
    // Delete all ClusterRoleBindings with label managed=bdd-tests
    cc.deleteAllTestClusterRoleBindings()
    
    return nil
}
```

**Use cases**:
- Manual cleanup after test suite
- Cleanup stale resources from failed test runs
- Feature-level cleanup

**How to invoke manually**:
```bash
# From within a test or debug session
cc.CleanupAll()
```

## Cleanup Behavior

### What Gets Deleted

| Resource | Name/Pattern | Namespace | Label Selector |
|----------|-------------|-----------|----------------|
| ClusterLogForwarder | `instance` | `openshift-logging` | `managed=bdd-tests` |
| ServiceAccount | `log-collection-bdd` | `openshift-logging` | `managed=bdd-tests` |
| ClusterRoleBinding | `collect-application-logs-openshift-logging-log-collection-bdd` | cluster-wide | `managed=bdd-tests` |
| ClusterRoleBinding | `collect-infrastructure-logs-openshift-logging-log-collection-bdd` | cluster-wide | `managed=bdd-tests` |
| ClusterRoleBinding | `collect-audit-logs-openshift-logging-log-collection-bdd` | cluster-wide | `managed=bdd-tests` |
| ClusterRoleBinding | `logging-collector-logs-writer-openshift-logging-log-collection-bdd` | cluster-wide | `managed=bdd-tests` |

### What Does NOT Get Deleted

The framework does **not** delete:

❌ **ClusterRoles** - These are managed by cluster-logging-operator, not tests:
- `collect-application-logs`
- `collect-infrastructure-logs`
- `collect-audit-logs`
- `logging-collector-logs-writer`

❌ **cluster-logging-operator** - The operator is assumed to be pre-installed

❌ **Prometheus** - Cluster monitoring is assumed to exist

❌ **Namespaces** - `openshift-logging` namespace is pre-existing

## Cleanup Order

Resources are deleted in dependency order:

```
1. ClusterLogForwarder
   ↓ (waits for operator to remove collector pods)
2. ServiceAccount
   ↓ (safe to delete after pods are gone)
3. ClusterRoleBindings
   ↓ (safe to delete after SA is gone)
```

**Why this order?**
- CLF first → operator cleans up collector pods
- ServiceAccount second → pods are already gone
- ClusterRoleBindings last → SA is already gone

## Error Handling

### Non-Fatal Cleanup Errors

Cleanup errors are **logged but don't fail the scenario**:

```go
cleanupErr := cc.CleanupScenario()
if cleanupErr != nil {
    fmt.Printf("Warning: Scenario cleanup failed: %v\n", cleanupErr)
}
return ctx, err  // ← Returns original scenario error, not cleanup error
```

**Rationale**:
- Test result should reflect **test outcome**, not cleanup issues
- Cleanup failures are informational
- Next scenario creates fresh resources anyway

### Expected Errors (Ignored)

These errors are expected and ignored:

**NotFound errors**: Resource already deleted
```go
err := cc.K8sClient.CoreV1().ServiceAccounts(ns).Delete(ctx, name, opts)
if err != nil && !errors.IsNotFound(err) {
    return err  // Only return if NOT a "not found" error
}
```

**AlreadyExists errors**: Handled during creation, not cleanup

## Cleanup Timeline

```
┌─────────────────────────────────────────────────────────────┐
│ Scenario Starts                                             │
└─────────────────────────────────────────────────────────────┘
                         ↓
┌─────────────────────────────────────────────────────────────┐
│ Given/When/Then Steps Execute                               │
│ - Resources created                                         │
│ - Tests run                                                 │
│ - Assertions checked                                        │
└─────────────────────────────────────────────────────────────┘
                         ↓
┌─────────────────────────────────────────────────────────────┐
│ Scenario Completes (Pass or Fail)                          │
└─────────────────────────────────────────────────────────────┘
                         ↓
┌─────────────────────────────────────────────────────────────┐
│ After Hook Triggers                                         │
│                                                              │
│ T0: CleanupScenario() called                               │
│                                                              │
│ T1: Delete ClusterLogForwarder                             │
│     ✓ CLF deleted                                          │
│     ✓ Operator removes collector pods                     │
│                                                              │
│ T2: Delete ServiceAccount                                  │
│     ✓ SA deleted                                           │
│                                                              │
│ T3: Delete ClusterRoleBindings                             │
│     ✓ 4 CRBs deleted                                       │
│                                                              │
│ T4: Cleanup complete                                       │
└─────────────────────────────────────────────────────────────┘
                         ↓
┌─────────────────────────────────────────────────────────────┐
│ Next Scenario Starts (Clean State)                         │
└─────────────────────────────────────────────────────────────┘
```

## Example Scenario with Cleanup

```gherkin
@smoke
Scenario: Metric is exposed when logs are discarded
  # Setup
  Given a running OpenShift cluster
  And the cluster-logging-operator is deployed
  And Prometheus monitoring is available
  
  # Create resources
  Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
  And I create the ClusterLogForwarder
  # ← Resources created: CLF, SA, 4 CRBs
  
  And a test application that generates oversized log lines
  # ← Test pod created
  
  # Execute test
  When the application logs a line exceeding 1024 bytes
  
  # Assertions
  Then the log_logged_bytes_total metric should increase
  And the log_discarded_bytes_total metric should increase
  
  # ← Scenario completes (pass/fail)
  # ← After hook runs automatically
  # ← CleanupScenario() called
  # ← All resources deleted
```

**After cleanup, cluster state**:
- ✓ ClusterLogForwarder deleted
- ✓ ServiceAccount deleted
- ✓ ClusterRoleBindings deleted
- ✓ Test pods deleted
- ✓ ClusterRoles still exist (managed by operator)
- ✓ Operator still running
- ✓ Prometheus still available

## Manual Cleanup

### Cleanup After Failed Test Run

If tests are interrupted and resources aren't cleaned up:

**Option 1: Run comprehensive cleanup** (recommended)
```bash
# Delete all BDD test resources
oc delete clusterlogforwarder -n openshift-logging -l managed=bdd-tests
oc delete clusterrolebinding -l managed=bdd-tests
oc delete serviceaccount -n openshift-logging -l managed=bdd-tests
```

**Option 2: Delete specific resources**
```bash
# ClusterLogForwarder
oc delete clusterlogforwarder instance -n openshift-logging

# ServiceAccount
oc delete sa log-collection-bdd -n openshift-logging

# ClusterRoleBindings
oc delete clusterrolebinding collect-application-logs-openshift-logging-log-collection-bdd
oc delete clusterrolebinding collect-infrastructure-logs-openshift-logging-log-collection-bdd
oc delete clusterrolebinding collect-audit-logs-openshift-logging-log-collection-bdd
oc delete clusterrolebinding logging-collector-logs-writer-openshift-logging-log-collection-bdd
```

### Verify Cleanup

```bash
# Check for any remaining BDD resources
oc get clusterlogforwarder -n openshift-logging -l managed=bdd-tests
oc get sa -n openshift-logging -l managed=bdd-tests
oc get clusterrolebinding -l managed=bdd-tests

# Expected output for all: "No resources found"
```

## Cleanup in Different Environments

### Local Development

**Behavior**: Automatic cleanup after each scenario

**Manual cleanup**:
```bash
# Run tests with cleanup
go test -v

# If interrupted, manually clean up
oc delete clusterlogforwarder -n openshift-logging -l managed=bdd-tests
```

### CI/CD Pipeline

**Behavior**: 
- Automatic cleanup after each scenario
- Additional cleanup at job start/end

**Job configuration**:
```yaml
apiVersion: batch/v1
kind: Job
spec:
  template:
    spec:
      initContainers:
      - name: cleanup-before
        image: bdd-tests:latest
        command: ["oc", "delete", "clusterlogforwarder", "-n", "openshift-logging", "-l", "managed=bdd-tests"]
      
      containers:
      - name: run-tests
        image: bdd-tests:latest
        command: ["/tests/bdd-tests"]
      
      # Job cleanup handled by Kubernetes
```

### Ephemeral Test Clusters

**Behavior**: 
- Cleanup less critical (cluster will be destroyed)
- Still runs for consistency

**Optimization**: Can skip cleanup on cluster teardown

## Troubleshooting

### Cleanup Takes Too Long

**Symptom**: After hook runs for minutes

**Cause**: Waiting for operator to remove collector pods

**Check**:
```bash
# Check if collector pods are terminating
oc get pods -n openshift-logging -l component=collector

# Check CLF deletion
oc get clusterlogforwarder instance -n openshift-logging
```

**Solution**: Usually resolves itself; operator finalizes CLF deletion

### Cleanup Fails with Permission Error

**Symptom**: 
```
Warning: Scenario cleanup failed: failed to delete ClusterLogForwarder: forbidden
```

**Cause**: Test ServiceAccount lacks delete permissions

**Solution**: Ensure test runs with proper credentials:
```bash
# Local: Verify you're cluster-admin
oc whoami
oc auth can-i delete clusterlogforwarder

# CI/CD: Verify Job ServiceAccount has permissions
oc get clusterrolebinding | grep log-collection-bdd
```

### Resources Remain After Cleanup

**Symptom**: `oc get clusterlogforwarder` shows resources after test

**Check**:
```bash
# Check resource labels
oc get clusterlogforwarder instance -n openshift-logging -o yaml | grep labels -A5

# Expected:
#   labels:
#     app: log-collection-bdd
#     managed: bdd-tests
```

**Solution**: 
1. Verify labels are set during creation
2. Run manual cleanup
3. Check for finalizers blocking deletion

### Cleanup Errors in Test Output

**Symptom**: `Warning: Scenario cleanup failed` in output

**Impact**: None - scenario result is independent of cleanup

**Action**: 
- Informational only
- Investigate if errors persist
- Check cluster state manually

## Best Practices

### 1. Don't Rely on Cleanup in Tests

```gherkin
# ✓ Good - each scenario is independent
Scenario: Test 1
  Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
  And I create the ClusterLogForwarder
  # ... test

Scenario: Test 2
  Given a ClusterLogForwarder with input tuning MaxMessageSize set to 2048
  And I create the ClusterLogForwarder
  # ... test

# ✗ Bad - relying on cleanup from Test 1
Scenario: Test 2
  Given the ClusterLogForwarder from Test 1
  # ... test
```

### 2. Use Unique Names for Multi-CLF Scenarios

If a scenario needs multiple CLFs (future):
```go
// Use unique names, not hardcoded "instance"
clf1 := createCLF("clf-app-logs")
clf2 := createCLF("clf-infra-logs")
```

### 3. Label All Test Resources

```go
// Always set labels on created resources
labels := map[string]string{
    "app":     "log-collection-bdd",
    "managed": "bdd-tests",
}
```

Enables bulk cleanup: `oc delete clusterlogforwarder -l managed=bdd-tests`

### 4. Don't Suppress Cleanup Warnings

Let cleanup warnings show in output:
```go
// ✓ Good - shows warnings
if cleanupErr != nil {
    fmt.Printf("Warning: Scenario cleanup failed: %v\n", cleanupErr)
}

// ✗ Bad - silently ignores
if cleanupErr != nil {
    // Ignore
}
```

## See Also

- [CLF_CREATION_WORKFLOW.md](CLF_CREATION_WORKFLOW.md) - Resource creation workflow
- [SERVICEACCOUNT_SETUP.md](SERVICEACCOUNT_SETUP.md) - ServiceAccount details
- [RUNNING.md](RUNNING.md) - Running tests
