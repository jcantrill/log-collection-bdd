# ServiceAccount Setup for BDD Tests

This document explains the ServiceAccount and RBAC setup used by the BDD test framework.

## Overview

The test framework creates a dedicated ServiceAccount that binds to **existing ClusterRoles** defined by cluster-logging-operator:
- `collect-application-logs` - Permission to collect application logs
- `collect-infrastructure-logs` - Permission to collect infrastructure logs
- `collect-audit-logs` - Permission to collect audit logs
- `logging-collector-logs-writer` - Permission to write logs to outputs

**Key Design**: The framework does NOT create custom ClusterRoles. Instead, it reuses the standard ClusterRoles that cluster-logging-operator already defines and manages.

## Automatic Setup

The ServiceAccount is automatically created when you create a ClusterLogForwarder:

```gherkin
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
And I create the ClusterLogForwarder    # ← Automatically creates ServiceAccount
```

**What happens**:
1. Creates ServiceAccount `log-collection-bdd` in `openshift-logging`
2. Creates ClusterRole `log-collection-bdd` with necessary permissions
3. Binds ClusterRole to ServiceAccount via ClusterRoleBinding

## Manual Setup

You can also create the ServiceAccount explicitly:

```gherkin
Given I create the ServiceAccount
```

And cleanup when done:

```gherkin
When I cleanup the ServiceAccount
```

## Resources Created

### ServiceAccount

**Name**: `log-collection-bdd`  
**Namespace**: `openshift-logging`

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: log-collection-bdd
  namespace: openshift-logging
  labels:
    app: log-collection-bdd
    managed: bdd-tests
```

### ClusterRoleBindings

The framework creates ClusterRoleBindings to **existing** ClusterRoles (not custom ones):

#### 1. collect-application-logs binding

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: collect-application-logs-openshift-logging-log-collection-bdd
  labels:
    app: log-collection-bdd
    managed: bdd-tests
subjects:
  - kind: ServiceAccount
    name: log-collection-bdd
    namespace: openshift-logging
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: collect-application-logs  # ← Existing ClusterRole from operator
```

#### 2. collect-infrastructure-logs binding

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: collect-infrastructure-logs-openshift-logging-log-collection-bdd
subjects:
  - kind: ServiceAccount
    name: log-collection-bdd
    namespace: openshift-logging
roleRef:
  kind: ClusterRole
  name: collect-infrastructure-logs  # ← Existing ClusterRole from operator
```

#### 3. collect-audit-logs binding

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: collect-audit-logs-openshift-logging-log-collection-bdd
subjects:
  - kind: ServiceAccount
    name: log-collection-bdd
    namespace: openshift-logging
roleRef:
  kind: ClusterRole
  name: collect-audit-logs  # ← Existing ClusterRole from operator
```

#### 4. logging-collector-logs-writer binding

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: logging-collector-logs-writer-openshift-logging-log-collection-bdd
subjects:
  - kind: ServiceAccount
    name: log-collection-bdd
    namespace: openshift-logging
roleRef:
  kind: ClusterRole
  name: logging-collector-logs-writer  # ← Existing ClusterRole from operator
```

### ClusterRoles (Managed by cluster-logging-operator)

These ClusterRoles are **NOT** created by the BDD framework. They are part of cluster-logging-operator's installation:

#### collect-application-logs

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: collect-application-logs
rules:
- apiGroups:
  - logging.openshift.io
  - observability.openshift.io
  resources:
  - logs
  verbs:
  - collect
  resourceNames:
  - application
```

#### collect-infrastructure-logs

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: collect-infrastructure-logs
rules:
- apiGroups:
  - logging.openshift.io
  - observability.openshift.io
  resources:
  - logs
  verbs:
  - collect
  resourceNames:
  - infrastructure
```

#### collect-audit-logs

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: collect-audit-logs
rules:
- apiGroups:
  - logging.openshift.io
  - observability.openshift.io
  resources:
  - logs
  verbs:
  - collect
  resourceNames:
  - audit
```

#### logging-collector-logs-writer

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: logging-collector-logs-writer
rules:
- apiGroups:
  - loki.grafana.com
  resourceNames:
  - logs
  resources:
  - application
  - audit
  - infrastructure
  verbs:
  - create
```

## Permissions Breakdown

### What the ServiceAccount CAN do

✅ **Read Operations**:
- Get/list/watch cluster resources (nodes, pods, services, namespaces)
- Get/list/watch deployments, daemonsets, statefulsets
- Read pod logs
- Discover Prometheus routes
- Query ClusterLogForwarder status

✅ **ClusterLogForwarder Management**:
- Create ClusterLogForwarder CRs
- Update/patch ClusterLogForwarder CRs
- Delete ClusterLogForwarder CRs
- Read ClusterLogForwarder status

✅ **Test Resource Management**:
- Create/delete test pods
- Create/delete test services
- Create/delete test configmaps
- Create/delete test secrets

✅ **Monitoring**:
- Create/update/delete ServiceMonitors
- Create/update/delete PrometheusRules
- Read Prometheus metrics (via routes)

### What the ServiceAccount CANNOT do

❌ **Cluster Administration**:
- Cannot modify cluster-wide settings
- Cannot manage operator deployments
- Cannot modify other namespaces (except resource creation)
- Cannot change RBAC policies

❌ **Security**:
- Cannot access secrets outside its scope
- Cannot impersonate other users/service accounts
- Cannot grant additional permissions

❌ **Node Operations**:
- Cannot drain/cordon nodes
- Cannot modify node labels
- Cannot delete nodes

## Security Considerations

### Principle of Least Privilege

The ServiceAccount has **minimal permissions** required for testing:

1. **Read-only** for most cluster resources
2. **Write access** only for:
   - ClusterLogForwarder CRs (test subject)
   - Test resources (pods, services, configmaps, secrets)
   - Monitoring resources (for alert testing)

3. **No admin privileges**:
   - No cluster-admin
   - No namespace admin (except resource creation)
   - No operator management

### Resource Isolation

All created resources are labeled:

```yaml
labels:
  app: log-collection-bdd
  managed: bdd-tests
```

This allows easy identification and cleanup.

### Namespace Scope

Primary operations are scoped to `openshift-logging` namespace, though some operations (like reading cluster resources) require cluster-wide permissions.

## Usage in Tests

### Using the Builder Pattern

The framework uses a builder pattern inspired by cluster-logging-operator/test/framework/e2e/auth.go:

```go
// Create ServiceAccount with specific ClusterRole bindings
sa, err := cc.BuildAuthorizationFor("openshift-logging", "my-test-sa").
    AllowClusterRole(ClusterRoleCollectApplicationLogs).
    AllowClusterRole(ClusterRoleAllLogsWriter).
    Create()
```

### Default Setup (Recommended)

Use the helper that creates a ServiceAccount with all necessary roles:

```go
// Creates ServiceAccount with all collector ClusterRoles bound
sa, err := cc.ensureServiceAccount()
if err != nil {
    return fmt.Errorf("failed to ensure ServiceAccount: %w", err)
}
```

**This is equivalent to**:

```go
sa, err := cc.BuildAuthorizationFor(defaultNamespace, serviceAccountName).
    AllowClusterRole(ClusterRoleCollectApplicationLogs).
    AllowClusterRole(ClusterRoleCollectInfrastructureLogs).
    AllowClusterRole(ClusterRoleCollectAuditLogs).
    AllowClusterRole(ClusterRoleAllLogsWriter).
    Create()
```

### Custom Permissions

Create a ServiceAccount with only specific permissions:

```go
// Only allow collecting application logs
sa, err := cc.BuildAuthorizationFor("openshift-logging", "app-only-sa").
    AllowClusterRole(ClusterRoleCollectApplicationLogs).
    Create()

// Allow collecting application and infrastructure logs
sa, err := cc.BuildAuthorizationFor("openshift-logging", "app-infra-sa").
    AllowClusterRole(ClusterRoleCollectApplicationLogs).
    AllowClusterRole(ClusterRoleCollectInfrastructureLogs).
    Create()
```

### Cleanup

```go
// Cleanup ServiceAccount and all ClusterRoleBindings
if err := cc.cleanupServiceAccount(); err != nil {
    return fmt.Errorf("failed to cleanup ServiceAccount: %w", err)
}
```

### Get ServiceAccount Name

```go
saName := cc.getServiceAccountName()  // Returns "log-collection-bdd"
```

## Troubleshooting

### Permission Denied Errors

If you see permission denied errors:

```
Error: clusterlogforwarders.observability.openshift.io is forbidden: 
User "system:serviceaccount:openshift-logging:log-collection-bdd" 
cannot create resource "clusterlogforwarders"
```

**Cause**: ServiceAccount not created or ClusterRoleBinding not applied

**Solution**:
1. Verify ServiceAccount exists:
   ```bash
   oc get sa -n openshift-logging log-collection-bdd
   ```

2. Verify ClusterRoleBinding exists:
   ```bash
   oc get clusterrolebinding log-collection-bdd
   ```

3. Check if binding is correct:
   ```bash
   oc describe clusterrolebinding log-collection-bdd
   ```

4. Recreate if needed:
   ```bash
   # Delete existing
   oc delete clusterrolebinding log-collection-bdd
   oc delete clusterrole log-collection-bdd
   oc delete sa -n openshift-logging log-collection-bdd
   
   # Will be recreated on next test run
   go test -v
   ```

### AlreadyExists Errors

If you see "already exists" errors, this is **normal** and handled automatically.

The framework uses idempotent operations:
```go
_, err := cc.K8sClient.CoreV1().ServiceAccounts(ns).Create(ctx, sa, opts)
if err != nil && !errors.IsAlreadyExists(err) {
    return err  // Only return if it's NOT an "already exists" error
}
```

### Cleanup Issues

If resources aren't cleaned up after tests:

**Manual cleanup**:
```bash
# Delete all BDD test resources
oc delete clusterrolebinding log-collection-bdd
oc delete clusterrole log-collection-bdd
oc delete sa -n openshift-logging log-collection-bdd

# Delete test ClusterLogForwarders
oc delete clusterlogforwarder -n openshift-logging instance
```

**Automatic cleanup** (add to test hooks):
```go
func (cc *ClusterLogForwarderContext) AfterScenario() {
    cc.cleanupServiceAccount()
}
```

## Running Tests in CI/CD

### In-Cluster (Recommended)

When running tests in a pod, the ServiceAccount is used automatically:

```yaml
apiVersion: batch/v1
kind: Job
metadata:
  name: log-collection-bdd-tests
  namespace: openshift-logging
spec:
  template:
    spec:
      serviceAccountName: log-collection-bdd    # ← Use the ServiceAccount
      containers:
      - name: test-runner
        image: log-collection-bdd:latest
        command: ["/tests/bdd-tests"]
```

The pod will:
1. Use ServiceAccount token for authentication
2. Have all permissions from ClusterRole
3. Run tests with proper access

### Local Development

When running locally, use your kubeconfig:

```bash
# Your user should have cluster-admin or equivalent
oc whoami
# Output: system:admin (or your user)

# Run tests - will create ServiceAccount for isolation
go test -v
```

The ServiceAccount is still created for:
- **Consistency** - Same behavior in CI/CD and local
- **Isolation** - Tests don't run as cluster-admin
- **Validation** - Ensures tests work with minimal permissions

## Best Practices

### 1. Let the Framework Handle It

Don't manually create ServiceAccount unless needed:

```gherkin
# Good - automatic
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
And I create the ClusterLogForwarder

# Unnecessary - manual
Given I create the ServiceAccount
And a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
And I create the ClusterLogForwarder
```

### 2. Use Background Steps

Create ServiceAccount once per feature:

```gherkin
Feature: ClusterLogForwarder Tests
  Background:
    Given a running OpenShift cluster
    And the cluster-logging-operator is deployed
    And I create the ServiceAccount    # ← Once per feature
  
  Scenario: Test 1
    # ... uses existing ServiceAccount
  
  Scenario: Test 2
    # ... uses existing ServiceAccount
```

### 3. Cleanup in Hooks

Clean up automatically:

```go
func (cc *ClusterLogForwarderContext) AfterFeature() {
    cc.cleanupServiceAccount()
}
```

### 4. Verify Permissions Locally

Before committing tests, verify they work with the ServiceAccount:

```bash
# Run as ServiceAccount to test permissions
oc project openshift-logging
oc create sa test-sa
oc create clusterrolebinding test-binding \
  --clusterrole=log-collection-bdd \
  --serviceaccount=openshift-logging:test-sa

# Test with restricted permissions
go test -v

# Cleanup
oc delete clusterrolebinding test-binding
oc delete sa test-sa
```

## See Also

- [RUNNING.md](RUNNING.md) - Running tests locally and in pods
- [ARCHITECTURE.md](ARCHITECTURE.md) - Architecture overview
- [IMPLEMENTATION_LOG.md](IMPLEMENTATION_LOG.md) - Implementation progress
