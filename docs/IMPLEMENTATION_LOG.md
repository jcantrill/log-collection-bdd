# Implementation Log

This document tracks the implementation progress of the BDD test framework steps.

## Overview

The framework scaffolded 60+ step definitions. This log tracks which steps have been implemented and which are still pending.

## Implementation Status

### ClusterLogForwarder Steps

**Package**: `internal/steps/clusterlogforwarder`

| Step | Status | Notes |
|------|--------|-------|
| `aClusterLogForwarderWithMaxMessageSize()` | ✅ Implemented | Creates CLF with Application input and MaxMessageSize tuning |
| `inputTuningMaxMessageSizeIsSetTo()` | ⏳ Pending | Update existing CLF |
| `aClusterLogForwarderWithDefaultConfiguration()` | ⏳ Pending | Create default CLF |
| `aClusterLogForwarderCollectingLogs()` | ⏳ Pending | Configure log type collection |
| `aClusterLogForwarderIsCollectingLogs()` | ⏳ Pending | Verify collection status |

### Cluster Steps

**Package**: `internal/steps/cluster`

| Step | Status | Notes |
|------|--------|-------|
| `aRunningOpenShiftCluster()` | ✅ Implemented | Validates cluster connectivity |
| `theClusterLoggingOperatorIsDeployed()` | ✅ Implemented | Checks deployment and pod readiness |
| `prometheusMonitoringIsAvailable()` | ✅ Implemented | Validates Prometheus access with auth |

### Metrics Steps

**Package**: `internal/steps/metrics`

All metrics steps are currently scaffolded with `godog.ErrPending`. Implementation needed:

**Test Application Steps** (~10 steps):
- `aTestApplicationThatGeneratesOversizedLogLines()`
- `aTestApplicationInNamespaceThatGeneratesOversizedLogLines()`
- `aTestApplicationThatGeneratesLogLines()`
- `aTestApplicationGeneratingNormalSizedLogs()`
- `aTestApplicationInNamespace()`
- etc.

**Alert Steps** (~5 steps):
- `anAlertRuleMonitoringDiscardedBytes()`
- `anAlertRuleWithThreshold()`
- etc.

**When Steps** (~15 steps):
- `theApplicationLogsLineExceedingBytes()`
- `theApplicationContinuouslyLogsLinesExceedingBytes()`
- `iQueryPrometheusFor()` - ⚠️ Basic implementation exists
- etc.

**Then Steps** (~30 steps):
- `theLoggedBytesMetricShouldIncrease()`
- `theDiscardedBytesMetricShouldIncrease()`
- `theDiscardedBytesMetricShouldNotIncrease()`
- etc.

## Implementation Details

### aClusterLogForwarderWithMaxMessageSize

**Implemented**: 2026-06-02  
**Updated**: 2026-06-02 (Refactored to use ClusterLogForwarderBuilder)

**Approach**:
- Uses `github.com/openshift/cluster-logging-operator/test/runtime/observability` builder pattern
- Leverages existing test helpers for consistent CLF creation
- Creates ClusterLogForwarder CR with:
  - Application input type with MaxMessageSize tuning
  - HTTP output (simple placeholder for testing)
  - Pipeline automatically created by builder
- Uses Kubernetes RESTClient to POST to `/apis/observability.openshift.io/v1/namespaces/openshift-logging/clusterlogforwarders`

**Code**:
```go
func (cc *ClusterLogForwarderContext) aClusterLogForwarderWithMaxMessageSize(maxBytes int) error {
    cc.maxMessageSize = maxBytes

    // Create base ClusterLogForwarder
    clf := &obs.ClusterLogForwarder{
        ObjectMeta: metav1.ObjectMeta{
            Name:      cc.clfName,
            Namespace: defaultNamespace,
        },
    }

    // Build ClusterLogForwarder using the observability test helpers
    obstestruntime.NewClusterLogForwarderBuilder(clf).
        FromInput(obs.InputTypeApplication, func(spec *obs.InputSpec) {
            spec.Application.Tuning = &obs.ContainerInputTuningSpec{
                MaxMessageSize: resource.NewQuantity(int64(maxBytes), resource.BinarySI),
            }
        }).
        ToHttpOutput(func(output *obs.OutputSpec) {
            output.HTTP.URL = "http://localhost:8080"
            output.HTTP.Method = "POST"
        })

    return cc.createClusterLogForwarder(clf)
}
```

**Dependencies Added**:
- `github.com/openshift/cluster-logging-operator/api/observability v0.0.0-20260602172540-73bede612100`
- `github.com/openshift/cluster-logging-operator/test/runtime/observability` - Builder pattern helpers
- `github.com/openshift/api v0.0.0-20250131155403-30a036067514`
- `k8s.io/apiserver v0.35.1`
- `sigs.k8s.io/controller-runtime v0.23.3`

**Key Benefits of Using Builder Pattern**:
- ✅ **Consistency** - Same pattern used in cluster-logging-operator tests
- ✅ **Maintainability** - Builder handles pipeline creation automatically
- ✅ **Readability** - Fluent API makes intent clear
- ✅ **Reusability** - Can easily add more inputs/outputs/filters
- ✅ **Correctness** - Tested helpers reduce chance of invalid specs

**Testing**:
- ✅ Code compiles successfully
- ⏳ End-to-end test with actual cluster pending
- ⏳ Verification that CLF is created correctly pending

**Next Steps**:
1. Test with actual OpenShift cluster
2. Verify CLF CR is created with correct spec
3. Verify operator reconciles the CLF and creates collector pods
4. Implement cleanup logic (delete CLF after test)

## Next Implementation Priority

Based on the LOG-6384 feature test requirements, the next steps to implement should be:

1. **Test Application Steps** (High Priority)
   - Need to generate logs to test the metric
   - `aTestApplicationThatGeneratesOversizedLogLines()`
   - `theApplicationLogsLineExceedingBytes()`

2. **Metrics Query Steps** (High Priority)
   - `theDiscardedBytesMetricShouldIncrease()`
   - `theLoggedBytesMetricShouldIncrease()`
   - Query Prometheus for `log_discarded_bytes_total` and `log_logged_bytes_total`

3. **CLF Verification Steps** (Medium Priority)
   - `aClusterLogForwarderIsCollectingLogs()`
   - Wait for collector pods to be ready
   - Verify logs are being collected

4. **Cleanup Steps** (Medium Priority)
   - Delete test applications
   - Delete ClusterLogForwarder
   - Ensure clean test environment

## Design Decisions

### ClusterLogForwarder Output Type

**Decision**: Use Cloudwatch output type as default

**Rationale**:
- Tests focus on input tuning and metrics, not output functionality
- Cloudwatch requires minimal configuration
- Can be overridden if specific output testing is needed

**Alternative Considered**: HTTP output
- Simpler but less realistic
- May implement as option in future

### Namespace

**Decision**: Create CLF in `openshift-logging` namespace

**Rationale**:
- Standard namespace for cluster-logging-operator
- Matches operator deployment location
- Tests assume operator is deployed there

### CLF Naming

**Decision**: Use "instance" as default name

**Rationale**:
- Common convention in cluster-logging-operator
- Single CLF per namespace is typical
- Can be customized if needed

## Known Issues

### Issue 1: No cleanup implemented

**Status**: ⚠️ Not yet addressed

**Impact**: Tests leave CLF resources in cluster

**Solution**: Implement cleanup in:
- Scenario `After` hook
- Or dedicated cleanup step
- Or BeforeScenario to delete existing

### Issue 2: No wait for reconciliation

**Status**: ⚠️ Not yet addressed

**Impact**: Tests may query metrics before collector is ready

**Solution**: Implement polling for:
- CLF status conditions
- Collector pod readiness
- First log line collected

## Testing Notes

### Local Testing Setup

```bash
# 1. Start with cluster access
oc whoami

# 2. Verify operator is deployed
oc get deployment -n openshift-logging cluster-logging-operator

# 3. Set up Prometheus access
oc port-forward -n openshift-monitoring svc/prometheus-k8s 9091:9091 &
export PROMETHEUS_URL=http://localhost:9091

# 4. Run tests
go test -v --godog.tags=@smoke
```

### Debugging CLF Creation

```bash
# Check if CLF was created
oc get clusterlogforwarder -n openshift-logging instance -o yaml

# Check collector pods
oc get pods -n openshift-logging -l component=collector

# Check operator logs
oc logs -n openshift-logging deployment/cluster-logging-operator -f
```

## References

- [cluster-logging-operator API](https://github.com/openshift/cluster-logging-operator/tree/master/api/observability/v1)
- [ClusterLogForwarder test helpers](../cluster-logging-operator/master/test/runtime/observability/cluster_log_forwarder.go)
- [LOG-6384 JIRA](https://redhat.atlassian.net/browse/LOG-6384)
