# Test Validation Strategy

## Overview

This document describes the validation strategy used in the BDD test framework to ensure reliable and accurate test execution.

## Background Step Validations

Background steps run before each scenario to verify the test environment is in a valid state.

### 1. Cluster Accessibility

**Step**: `Given a running OpenShift cluster`

**Implementation**: `ClusterContext.aRunningOpenShiftCluster()`

**Validation Logic**:
```go
// Verify cluster is accessible by checking nodes
nodes, err := cc.K8sClient.CoreV1().Nodes().List(cc.Ctx, metav1.ListOptions{})
if err != nil {
    return fmt.Errorf("failed to list nodes: %w", err)
}
if len(nodes.Items) == 0 {
    return fmt.Errorf("no nodes found in cluster")
}
```

**Checks**:
- ✅ Kubernetes API is accessible
- ✅ At least one node exists in the cluster
- ✅ Authentication/authorization is working

**Failure Scenarios**:
- Network connectivity issues
- Invalid kubeconfig
- Cluster is down
- No nodes in cluster

---

### 2. Cluster Logging Operator Deployment

**Step**: `And the cluster-logging-operator is deployed`

**Implementation**: `ClusterContext.theClusterLoggingOperatorIsDeployed()`

**Validation Logic**:
```go
// 1. Check deployment exists
deployment, err := cc.K8sClient.AppsV1().Deployments("openshift-logging").Get(
    cc.Ctx,
    "cluster-logging-operator",
    metav1.GetOptions{},
)

// 2. Verify deployment has ready replicas
if deployment.Status.ReadyReplicas == 0 {
    return fmt.Errorf("cluster-logging-operator deployment has no ready replicas")
}

// 3. Verify at least one pod is running and ready
pods, err := cc.K8sClient.CoreV1().Pods("openshift-logging").List(
    cc.Ctx,
    metav1.ListOptions{
        LabelSelector: "name=cluster-logging-operator",
    },
)

// 4. Check pod readiness
for _, pod := range pods.Items {
    for _, condition := range pod.Status.Conditions {
        if condition.Type == "Ready" && condition.Status == "True" {
            // At least one pod is ready
            return nil
        }
    }
}
```

**Checks**:
- ✅ Deployment exists in `openshift-logging` namespace
- ✅ Deployment has at least one ready replica
- ✅ At least one pod with label `name=cluster-logging-operator` exists
- ✅ At least one pod is in Ready condition

**Why Pod Readiness Matters**:

The deployment being "successful" means:
1. **Deployment exists** - The Deployment resource is created
2. **Replicas are ready** - `deployment.Status.ReadyReplicas > 0`
3. **Pods are ready** - At least one pod has Ready condition = True

A pod is considered **Ready** when:
- All containers are running
- All readiness probes pass
- The pod can accept traffic
- Dependent resources (ConfigMaps, Secrets) are available

**Failure Scenarios**:
- Operator not installed
- Operator pod is CrashLoopBackOff
- Image pull errors
- Insufficient resources
- Readiness probe failures
- Configuration errors

**Why This Matters for Tests**:

If the operator pod isn't ready:
- ClusterLogForwarder CRs won't be reconciled
- Collector pods won't be created
- Metrics won't be available
- Tests will fail with confusing errors

By checking pod readiness upfront, we **fail fast** with a clear error message.

---

### 3. Prometheus Monitoring

**Step**: `And Prometheus monitoring is available`

**Implementation**: `ClusterContext.prometheusMonitoringIsAvailable()`

**Validation Logic**:
```go
// Verify Prometheus is responding to queries
_, err := cc.PromClient.Query(cc.Ctx, "up", nil)
if err != nil {
    return fmt.Errorf("prometheus not available: %w", err)
}
```

**Checks**:
- ✅ Prometheus service is accessible
- ✅ Prometheus API responds to queries
- ✅ Can execute basic PromQL queries

**Failure Scenarios**:
- Prometheus not installed
- Prometheus service unavailable
- Network policy blocking access
- Authentication/authorization issues

---

## Validation Best Practices

### 1. Fail Fast, Fail Clear

**Bad**:
```go
// Just check if deployment exists
_, err := client.Get("cluster-logging-operator")
if err != nil {
    return err
}
```

**Good**:
```go
// Check deployment exists AND is ready
deployment, err := client.Get("cluster-logging-operator")
if err != nil {
    return fmt.Errorf("deployment not found: %w", err)
}
if deployment.Status.ReadyReplicas == 0 {
    return fmt.Errorf("deployment has no ready replicas (available: %d)", 
        deployment.Status.AvailableReplicas)
}
```

**Why**: Specific error messages help debug test failures faster.

---

### 2. Validate Readiness, Not Just Existence

**Bad**:
```go
// Only checks if pod exists
pods, _ := client.List(...)
if len(pods.Items) > 0 {
    return nil  // ❌ Pod might be in CrashLoopBackOff
}
```

**Good**:
```go
// Checks if pod is actually ready
for _, pod := range pods.Items {
    for _, condition := range pod.Status.Conditions {
        if condition.Type == "Ready" && condition.Status == "True" {
            return nil  // ✅ Pod is ready to serve
        }
    }
}
```

**Why**: A pod can exist but not be functional. Ready condition guarantees functionality.

---

### 3. Check Multiple Levels

For critical components, validate at multiple levels:

1. **Resource exists** (Deployment, Service)
2. **Resource is configured** (Replicas, selectors)
3. **Status is healthy** (ReadyReplicas, Conditions)
4. **Pods are ready** (Pod conditions)
5. **Functional check** (Can query, can create resources)

Example:
```go
// Level 1: Deployment exists
deployment, err := client.Get(...)

// Level 2: Deployment has replicas
if deployment.Status.ReadyReplicas == 0 { ... }

// Level 3: Pods are ready
pods, err := client.List(...)
for _, pod := range pods.Items {
    if isPodReady(pod) { ... }
}

// Level 4: Functional check
_, err := serviceClient.DoSomething()
```

---

## Validation Timing

### Background Steps (Before Each Scenario)

These run **before each scenario** to ensure environment validity:
- Cluster is accessible
- Operator is deployed and ready
- Monitoring is available

**Why**: Each scenario should start from a known-good state.

### Given Steps (Scenario Setup)

These prepare the specific test case:
- Create ClusterLogForwarder
- Deploy test applications
- Configure alert rules

**Why**: Isolate test setup from environment validation.

### When Steps (Actions)

These execute the behavior being tested:
- Generate logs
- Trigger alerts
- Restart components

**Validation**: Minimal - trust that Given steps set up correctly.

### Then Steps (Assertions)

These verify expected outcomes:
- Metrics increased
- Alerts fired
- Labels are correct

**Validation**: Comprehensive - this is where we validate the feature works.

---

## Error Message Guidelines

### Good Error Messages

**Specific**:
```go
return fmt.Errorf("cluster-logging-operator deployment has no ready replicas (available: %d, ready: %d)",
    deployment.Status.AvailableReplicas, deployment.Status.ReadyReplicas)
```

**Actionable**:
```go
return fmt.Errorf("no cluster-logging-operator pods are ready - check pod logs with: oc logs -n openshift-logging -l name=cluster-logging-operator")
```

**Contextual**:
```go
return fmt.Errorf("failed to list cluster-logging-operator pods: %w", err)
```

### Bad Error Messages

**Vague**:
```go
return fmt.Errorf("operator not ready")  // ❌ What's not ready? Deployment? Pod?
```

**No context**:
```go
return err  // ❌ Where did this error come from?
```

**Too technical**:
```go
return fmt.Errorf("ReadyReplicas == 0")  // ❌ What does this mean for the test?
```

---

## Testing the Validators

You can test the background step validators independently:

```bash
# Test cluster accessibility
oc get nodes

# Test operator deployment
oc get deployment cluster-logging-operator -n openshift-logging
oc get pods -n openshift-logging -l name=cluster-logging-operator

# Check pod readiness
oc get pods -n openshift-logging -l name=cluster-logging-operator \
  -o jsonpath='{.items[*].status.conditions[?(@.type=="Ready")].status}'

# Test Prometheus
oc exec -n openshift-monitoring prometheus-k8s-0 -- \
  curl -s localhost:9090/api/v1/query?query=up
```

---

## Debugging Validation Failures

### Operator Not Ready

**Symptom**:
```
cluster-logging-operator deployment has no ready replicas (available: 0, ready: 0)
```

**Debug Steps**:
```bash
# Check deployment status
oc get deployment cluster-logging-operator -n openshift-logging -o yaml

# Check pod status
oc get pods -n openshift-logging -l name=cluster-logging-operator

# Check pod events
oc describe pod -n openshift-logging -l name=cluster-logging-operator

# Check pod logs
oc logs -n openshift-logging -l name=cluster-logging-operator
```

**Common Causes**:
- Image pull errors
- Insufficient resources (CPU/memory)
- Configuration errors in environment variables
- RBAC issues
- Webhook failures

### Prometheus Not Available

**Symptom**:
```
prometheus not available: connection refused
```

**Debug Steps**:
```bash
# Check Prometheus is running
oc get pods -n openshift-monitoring -l app.kubernetes.io/name=prometheus

# Check service
oc get svc -n openshift-monitoring prometheus-k8s

# Test connectivity
oc exec -n openshift-logging <test-pod> -- \
  curl -s https://prometheus-k8s.openshift-monitoring.svc:9091/api/v1/query?query=up
```

**Common Causes**:
- Prometheus pods not running
- Network policies blocking access
- Service account doesn't have monitoring permissions
- Certificate/TLS issues

---

## Future Enhancements

### Wait/Retry Logic

Currently, validation is **immediate** - it checks once and fails if not ready.

**Future Enhancement**: Add retry logic with timeout:

```go
func (cc *ClusterContext) waitForOperatorReady(timeout time.Duration) error {
    deadline := time.Now().Add(timeout)
    
    for time.Now().Before(deadline) {
        if err := cc.theClusterLoggingOperatorIsDeployed(); err == nil {
            return nil
        }
        time.Sleep(5 * time.Second)
    }
    
    return fmt.Errorf("operator not ready after %v", timeout)
}
```

### Health Checks

Add dedicated health check steps:

```gherkin
Given the cluster-logging-operator is healthy
And the collector pods are ready
And metrics are being scraped
```

### Detailed Status Reporting

Provide detailed status even when validation passes:

```
✓ Cluster accessible (3 nodes)
✓ Operator deployed (1/1 ready)
  - Pod: cluster-logging-operator-abc123 (Ready)
✓ Prometheus available (Query OK)
```

---

## Summary

Proper validation ensures:
- ✅ Tests fail fast with clear errors
- ✅ Test failures point to root cause
- ✅ Background steps verify environment readiness
- ✅ Scenarios test features, not environment setup
- ✅ Debugging is faster with specific error messages

The key principle: **Validate readiness, not just existence**.
