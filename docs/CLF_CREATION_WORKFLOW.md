# ClusterLogForwarder Creation Workflow

This document explains the complete workflow for creating a ClusterLogForwarder in BDD tests.

## Overview

Creating a ClusterLogForwarder involves three distinct steps:

1. **Build** - Construct the CLF spec in memory
2. **Create ServiceAccount** - Create ServiceAccount with RBAC
3. **Create CLF** - Apply the CLF to the cluster

## Complete Workflow

```gherkin
Scenario: Create a ClusterLogForwarder with input tuning
  Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
  And I create the ClusterLogForwarder
  # ... rest of test
```

### Step-by-Step Execution

**Step 1: Build CLF Spec (Given step)**

```go
func (cc *ClusterLogForwarderContext) aClusterLogForwarderWithMaxMessageSize(maxBytes int) error {
    // Create base CLF object
    cc.clf = &obs.ClusterLogForwarder{
        ObjectMeta: metav1.ObjectMeta{
            Name:      "instance",
            Namespace: "openshift-logging",
        },
    }

    // Build spec using builder pattern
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

    return nil  // ← CLF only in memory, not created
}
```

**Result**: CLF spec stored in `cc.clf`, not yet in cluster.

**Step 2: Create CLF (Explicit step)**

```go
func (cc *ClusterLogForwarderContext) iCreateTheClusterLogForwarder() error {
    if cc.clf == nil {
        return fmt.Errorf("no CLusterLogForwarder spec has been built")
    }

    // 2.1: Create ServiceAccount with ClusterRole bindings
    sa, err := cc.ensureServiceAccount()
    if err != nil {
        return fmt.Errorf("failed to create ServiceAccount: %w", err)
    }

    // 2.2: Associate ServiceAccount with CLF
    cc.clf.Spec.ServiceAccount = obs.ServiceAccount{
        Name: sa.Name,  // "log-collection-bdd"
    }

    // 2.3: Create the ClusterLogForwarder
    return cc.createClusterLogForwarder(cc.clf)
}
```

**Sub-step 2.1: Create ServiceAccount with RBAC**

```go
func (cc *ClusterLogForwarderContext) ensureServiceAccount() (*corev1.ServiceAccount, error) {
    return cc.BuildAuthorizationFor("openshift-logging", "log-collection-bdd").
        AllowClusterRole("collect-application-logs").
        AllowClusterRole("collect-infrastructure-logs").
        AllowClusterRole("collect-audit-logs").
        AllowClusterRole("logging-collector-logs-writer").
        Create()
}
```

**What gets created**:

1. **ServiceAccount**: `log-collection-bdd` in `openshift-logging`
   ```yaml
   apiVersion: v1
   kind: ServiceAccount
   metadata:
     name: log-collection-bdd
     namespace: openshift-logging
   ```

2. **ClusterRoleBindings** (4 total):
   ```yaml
   # Binding 1
   apiVersion: rbac.authorization.k8s.io/v1
   kind: ClusterRoleBinding
   metadata:
     name: collect-application-logs-openshift-logging-log-collection-bdd
   subjects:
   - kind: ServiceAccount
     name: log-collection-bdd
     namespace: openshift-logging
   roleRef:
     kind: ClusterRole
     name: collect-application-logs
   
   # Binding 2
   kind: ClusterRoleBinding
   metadata:
     name: collect-infrastructure-logs-openshift-logging-log-collection-bdd
   # ... similar structure
   
   # Binding 3
   kind: ClusterRoleBinding
   metadata:
     name: collect-audit-logs-openshift-logging-log-collection-bdd
   # ... similar structure
   
   # Binding 4
   kind: ClusterRoleBinding
   metadata:
     name: logging-collector-logs-writer-openshift-logging-log-collection-bdd
   # ... similar structure
   ```

**Sub-step 2.2: Associate ServiceAccount**

```go
// Before
cc.clf.Spec.ServiceAccount = obs.ServiceAccount{}  // Empty

// After
cc.clf.Spec.ServiceAccount = obs.ServiceAccount{
    Name: "log-collection-bdd",
}
```

**Sub-step 2.3: Create ClusterLogForwarder**

```go
func (cc *ClusterLogForwarderContext) createClusterLogForwarder(clf *obs.ClusterLogForwarder) error {
    // Set TypeMeta
    clf.TypeMeta = metav1.TypeMeta{
        APIVersion: "observability.openshift.io/v1",
        Kind:       "ClusterLogForwarder",
    }

    // Marshal to JSON
    jsonBytes, err := runtime.Encode(scheme.Codecs.LegacyCodec(obs.GroupVersion), clf)

    // POST to Kubernetes API
    result := cc.K8sClient.CoreV1().RESTClient().Post().
        AbsPath("/apis/observability.openshift.io/v1/namespaces/openshift-logging/clusterlogforwarders").
        Body(jsonBytes).
        Do(cc.Ctx)

    return result.Error()
}
```

**What gets created**:

```yaml
apiVersion: observability.openshift.io/v1
kind: ClusterLogForwarder
metadata:
  name: instance
  namespace: openshift-logging
spec:
  serviceAccount:
    name: log-collection-bdd  # ← Associated ServiceAccount
  inputs:
  - name: application
    type: application
    application:
      tuning:
        maxMessageSize: 1Ki
  outputs:
  - name: http
    type: http
    http:
      url: http://localhost:8080
      method: POST
  pipelines:
  - name: forward-pipeline
    inputRefs:
    - application
    outputRefs:
    - http
```

## Complete Resource Diagram

After `I create the ClusterLogForwarder`, these resources exist in the cluster:

```
┌─────────────────────────────────────────────────────────────┐
│ ServiceAccount: log-collection-bdd                          │
│ Namespace: openshift-logging                                │
└────────────────┬────────────────────────────────────────────┘
                 │
                 │ used by
                 ↓
┌─────────────────────────────────────────────────────────────┐
│ ClusterLogForwarder: instance                               │
│ Namespace: openshift-logging                                │
│ spec.serviceAccount.name: log-collection-bdd                │
└────────────────┬────────────────────────────────────────────┘
                 │
                 │ reconciled by operator
                 ↓
┌─────────────────────────────────────────────────────────────┐
│ DaemonSet: collector                                        │
│ Namespace: openshift-logging                                │
│ spec.template.spec.serviceAccountName: log-collection-bdd   │
└─────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────┐
│ ClusterRoleBindings (4):                                    │
│ - collect-application-logs-openshift-logging-...            │
│ - collect-infrastructure-logs-openshift-logging-...         │
│ - collect-audit-logs-openshift-logging-...                  │
│ - logging-collector-logs-writer-openshift-logging-...       │
│                                                              │
│ All bind ServiceAccount to existing ClusterRoles            │
└─────────────────────────────────────────────────────────────┘
```

## Timeline

```
┌─────────────────────────────────────────────────────────────┐
│ T0: Given a ClusterLogForwarder with input tuning...       │
│     - CLF spec built in memory (cc.clf)                    │
│     - No cluster resources created                         │
└─────────────────────────────────────────────────────────────┘
                         ↓
┌─────────────────────────────────────────────────────────────┐
│ T1: And I create the ClusterLogForwarder                   │
│                                                              │
│     T1.1: Create ServiceAccount                            │
│           ✓ ServiceAccount created                         │
│                                                              │
│     T1.2: Create ClusterRoleBindings                       │
│           ✓ 4 ClusterRoleBindings created                  │
│                                                              │
│     T1.3: Associate ServiceAccount with CLF                │
│           ✓ cc.clf.Spec.ServiceAccount.Name set            │
│                                                              │
│     T1.4: Create ClusterLogForwarder CR                    │
│           ✓ CLF resource created in cluster                │
└─────────────────────────────────────────────────────────────┘
                         ↓
┌─────────────────────────────────────────────────────────────┐
│ T2: Operator reconciles CLF                                │
│     - Reads CLF spec                                        │
│     - Creates DaemonSet with serviceAccountName set         │
│     - Collector pods start using ServiceAccount             │
│     - Collector pods have permissions from ClusterRoles     │
└─────────────────────────────────────────────────────────────┘
                         ↓
┌─────────────────────────────────────────────────────────────┐
│ T3: Collector is ready                                      │
│     - Pods are Running                                      │
│     - Logs are being collected                              │
│     - Ready for test assertions                             │
└─────────────────────────────────────────────────────────────┘
```

## Example: Complete Scenario

```gherkin
@smoke
Scenario: Metric is exposed when logs are discarded
  # Background steps
  Given a running OpenShift cluster
  And the cluster-logging-operator is deployed
  And Prometheus monitoring is available
  
  # T0: Build CLF spec
  Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
  
  # T1: Create ServiceAccount + ClusterRoleBindings + CLF
  And I create the ClusterLogForwarder
  
  # T2: Wait for operator to reconcile (implicit)
  # T3: Deploy test application
  And a test application that generates oversized log lines
  
  # Test execution
  When the application logs a line exceeding 1024 bytes
  
  # Assertions
  Then the log_logged_bytes_total metric should increase
  And the log_discarded_bytes_total metric should increase
```

## Why This Order Matters

### ✅ Correct Order: ServiceAccount → CLF

```
1. Create ServiceAccount with RBAC
2. Associate SA with CLF
3. Create CLF
4. Operator creates collector pods with SA
5. Pods have permissions ✓
```

### ❌ Wrong Order: CLF → ServiceAccount

```
1. Create CLF (without SA)
2. Operator tries to create collector pods
3. No ServiceAccount specified → fails
4. Create ServiceAccount after
5. CLF doesn't know about SA → still failing
```

### ❌ Wrong Order: CLF with non-existent SA

```
1. Set CLF.Spec.ServiceAccount.Name = "log-collection-bdd"
2. Create CLF
3. Operator tries to create collector pods
4. ServiceAccount doesn't exist → pods fail to start
5. Create ServiceAccount after
6. Need to trigger reconcile for operator to use new SA
```

## Best Practices

### 1. Always Create ServiceAccount First

The framework does this automatically in `iCreateTheClusterLogForwarder()`:

```go
// ✓ Correct - automated by framework
sa, err := cc.ensureServiceAccount()
cc.clf.Spec.ServiceAccount = obs.ServiceAccount{Name: sa.Name}
cc.createClusterLogForwarder(cc.clf)
```

### 2. Use Standard ServiceAccount Name

Don't hardcode or randomize:

```go
// ✓ Good - use framework constant
sa, err := cc.ensureServiceAccount()  // Creates "log-collection-bdd"

// ✗ Bad - hardcoded different name
cc.clf.Spec.ServiceAccount = obs.ServiceAccount{Name: "my-custom-sa"}
```

### 3. Don't Create ServiceAccount Manually in Tests

Let the framework handle it:

```gherkin
# ✓ Good - framework handles SA
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
And I create the ClusterLogForwarder

# ✗ Bad - manual SA management
Given I create a ServiceAccount "custom-sa"
And I bind ClusterRole "collect-application-logs" to "custom-sa"
And a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
And I set the CLF ServiceAccount to "custom-sa"
And I create the ClusterLogForwarder
```

### 4. Verify ServiceAccount in CLF

If debugging, verify the association:

```go
// After creating CLF
if cc.clf.Spec.ServiceAccount.Name != cc.getServiceAccountName() {
    return fmt.Errorf("CLF ServiceAccount mismatch: expected %s, got %s",
        cc.getServiceAccountName(), cc.clf.Spec.ServiceAccount.Name)
}
```

## Troubleshooting

### CLF Created but No Collector Pods

**Symptom**: CLF exists, but no collector pods are created

**Check**:
```bash
# 1. Verify CLF has ServiceAccount set
oc get clusterlogforwarder instance -n openshift-logging -o yaml | grep serviceAccount -A1

# Expected output:
#   serviceAccount:
#     name: log-collection-bdd

# 2. Verify ServiceAccount exists
oc get sa log-collection-bdd -n openshift-logging

# 3. Check CLF conditions
oc get clusterlogforwarder instance -n openshift-logging -o yaml | grep -A 10 conditions
```

**Solution**: Ensure ServiceAccount is created before CLF.

### Collector Pods Fail with Permission Errors

**Symptom**: Pods start but crash with "forbidden" errors

**Check**:
```bash
# 1. Verify ClusterRoleBindings exist
oc get clusterrolebinding | grep log-collection-bdd

# Expected: 4 bindings
# collect-application-logs-openshift-logging-log-collection-bdd
# collect-infrastructure-logs-openshift-logging-log-collection-bdd
# collect-audit-logs-openshift-logging-log-collection-bdd
# logging-collector-logs-writer-openshift-logging-log-collection-bdd

# 2. Check pod's ServiceAccount
oc get pod -n openshift-logging -l component=collector -o yaml | grep serviceAccountName

# Expected: log-collection-bdd
```

**Solution**: Ensure `ensureServiceAccount()` creates all ClusterRoleBindings.

### ServiceAccount Created but Not Associated

**Symptom**: ServiceAccount exists, but CLF doesn't reference it

**Check**:
```bash
oc get clusterlogforwarder instance -n openshift-logging -o jsonpath='{.spec.serviceAccount.name}'
```

**Expected**: `log-collection-bdd`

**Solution**: Verify association happens before CLF creation:
```go
cc.clf.Spec.ServiceAccount = obs.ServiceAccount{Name: sa.Name}
```

## See Also

- [SERVICEACCOUNT_SETUP.md](SERVICEACCOUNT_SETUP.md) - ServiceAccount and RBAC details
- [STEP_SEPARATION_PATTERN.md](STEP_SEPARATION_PATTERN.md) - Build vs Create pattern
- [BUILDER_PATTERN_EXAMPLES.md](BUILDER_PATTERN_EXAMPLES.md) - CLF builder usage
