# Quick Start Guide

## Setup

1. **Initialize dependencies**:
   ```bash
   make deps
   ```

2. **Verify cluster access**:
   ```bash
   oc whoami
   oc get deployment cluster-logging-operator -n openshift-logging
   ```

## Run Tests

### Basic test run
```bash
make test
```

### Run specific tags
```bash
make test-tags TAGS=@alert
make test-tags TAGS=@default-config
```

## Current Feature: LOG-6384

**Feature**: Add discarded log from source metric

**Location**: `features/clusterlogforwarder/discarded_logs_metric.feature`

**Step Implementations**: 
- Common cluster steps: `internal/steps/cluster/`
- ClusterLogForwarder management: `internal/steps/clusterlogforwarder/`
- Workload deployment: `internal/steps/workload/container/`
- HTTP receiver: `internal/steps/receivers/`
- Alert validation: `internal/steps/metrics/`

### Test Scenarios Included

1. ✅ **@alert** - Alert is generated when logs are discarded from a specific namespace
   - Configures MaxMessageSize to 1024 bytes
   - Deploys application logging lines exceeding 10240 bytes
   - Verifies CollectorSourceDiscardedLogs alert fires within 10 minutes
   - Validates alert includes required component labels

2. ✅ **@default-config** - Alerts are silent with default configuration and sane logs
   - Uses default CLF configuration
   - Deploys application logging lines within default limits
   - Verifies CollectorSourceDiscardedLogs alert does NOT fire within 10 minutes

### Available Tags

- `@LOG-6384` - Feature-level tag (all scenarios)
- `@release-6.6` - Release-level tag
- `@alert` - Alert generation scenarios
- `@default-config` - Default configuration behavior

## Implementation Status

All step definitions for the current scenarios are fully implemented.

### Key Implementation Features

**ClusterLogForwarder Auto-Configuration**:
- Automatically creates application or infrastructure inputs based on workload namespace
- Applies input tuning (MaxMessageSize) to the appropriate input type
- Generates unique names for parallel test execution (bdd-{random})

**Alert Validation**:
- Polls Prometheus Alerts API for alert state
- Matches alerts to specific CLF by app_kubernetes_io_instance label
- Supports both positive (should fire) and negative (should not fire) assertions

**Resource Cleanup**:
- All resources labeled with `managed=bdd-tests`
- Automatic cleanup via Make target or test hooks
- Namespace-scoped isolation for parallel execution

Example step implementation:
```go
func (cc *ClusterLogForwarderContext) aClusterLogForwarderWithMaxMessageSize(maxBytes int) error {
    // Start with default configuration
    if err := cc.aClusterLogForwarderWithDefaultConfiguration(); err != nil {
        return err
    }
    
    // Store tuning for auto-application to inputs
    cc.inputTuning = &obs.ContainerInputTuningSpec{
        MaxMessageSize: resource.NewQuantity(int64(maxBytes), resource.BinarySI),
    }
    
    return nil
}
```

## Next Steps

1. Add more test scenarios as needed
2. Extend alert validation for additional alerts
3. Add integration with CI/CD pipeline
4. Consider adding metric value validation scenarios

## Development Workflow

```bash
# 1. Make changes to step definitions
vim internal/steps/clusterlogforwarder/clusterlogforwarder_steps.go

# 2. Format code
make fmt

# 3. Run tests
make test

# 4. Run specific test tags
make test-tags TAGS=@alert

# 5. Clean up test resources
make clean-resources
```

## Tips

- Use specific tags for quick feedback during development
- Run `make clean-resources` to clean up leftover test resources
- All test resources are labeled with `managed=bdd-tests`
- Check logs when tests fail for detailed error messages
- Tests use unique names (bdd-{random}) for parallel execution
