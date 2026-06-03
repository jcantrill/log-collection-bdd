# ClusterLogForwarder Terminology

## Overview

This document explains the correct terminology used in the BDD tests for configuring log message size limits in OpenShift Cluster Logging.

## Correct Terminology

### ClusterLogForwarder Input Tuning MaxMessageSize

**Feature File Usage**:
```gherkin
Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
```

**Step Implementation**:
```go
func (mc *MetricsContext) aClusterLogForwarderWithMaxMessageSize(maxBytes int) error {
    mc.maxMessageSize = maxBytes
    // Create ClusterLogForwarder with input tuning configuration
}
```

**ClusterLogForwarder CR Structure**:
```yaml
apiVersion: logging.openshift.io/v1
kind: ClusterLogForwarder
metadata:
  name: instance
  namespace: openshift-logging
spec:
  inputs:
    - name: application
      application:
        tuning:
          maxRecordSize: 1024  # Maps to MaxMessageSize
```

## Mapping to Vector Configuration

The ClusterLogForwarder `input.tuning.maxRecordSize` field maps to the Vector collector's message size configuration:

**ClusterLogForwarder** → **Vector**
- `spec.inputs[].application.tuning.maxRecordSize` → Vector's max message size limit
- When a log line exceeds this size, Vector discards it and increments the `log_discarded_bytes_total` metric

## Common Misconceptions

### ❌ Incorrect: `max_line_bytes`
- This was an internal/implementation detail term
- Not the official ClusterLogForwarder API terminology
- Should not be used in user-facing documentation or tests

### ✅ Correct: `input tuning MaxMessageSize`
- Reflects the ClusterLogForwarder API structure
- Uses proper Kubernetes custom resource terminology
- Maps directly to the CR specification

## Field Naming Conventions

### In Feature Files (Gherkin)
Use natural language that matches the ClusterLogForwarder API:
```gherkin
Given a ClusterLogForwarder with input tuning MaxMessageSize set to <bytes>
```

### In Go Code

**Context State**:
```go
type MetricsContext struct {
    maxMessageSize int  // ClusterLogForwarder input tuning MaxMessageSize
}
```

**Function Names**:
```go
// Clear and matches the Gherkin step
func (mc *MetricsContext) aClusterLogForwarderWithMaxMessageSize(maxBytes int) error

// For scenario outline steps
func (mc *MetricsContext) inputTuningMaxMessageSizeIsSetTo(maxBytes int) error
```

## Examples from Test Scenarios

### Smoke Test
```gherkin
@smoke
Scenario: Metric is exposed when logs are discarded due to MaxMessageSize limit
  Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
  And a test application that generates oversized log lines
  When the application logs a line exceeding 1024 bytes
  Then the log_discarded_bytes_total metric should increase
```

### Scenario Outline
```gherkin
@metric-labels
Scenario Outline: Discarded log metrics include appropriate labels
  Given a ClusterLogForwarder collecting <log_type> logs
  And input tuning MaxMessageSize is set to 1024
  When a <log_type> log line exceeding 1024 bytes is generated
  Then the log_discarded_bytes_total metric should be incremented
```

### Edge Case
```gherkin
@edge-case
Scenario: No metric increment when log line is within MaxMessageSize limit
  Given a ClusterLogForwarder with input tuning MaxMessageSize set to 4096
  When the application logs a line of exactly 4096 bytes
  Then the log_discarded_bytes_total metric should NOT increase
```

## API Documentation References

### ClusterLogForwarder API

**Path**: `spec.inputs[].application.tuning.maxRecordSize`

**Type**: `resource.Quantity` (Kubernetes resource quantity)

**Description**: Maximum size of a single log record. Records exceeding this size are discarded by the collector and counted in the `log_discarded_bytes_total` metric.

**Default**: System default (typically 1MB)

**Example Values**:
- `1024` - 1KB
- `1048576` - 1MB
- `10485760` - 10MB

### Related Metrics

**Metric**: `log_discarded_bytes_total`
- **Type**: Counter
- **Labels**: `namespace`, `log_type` (application/infrastructure/audit)
- **Description**: Total bytes of log messages discarded due to exceeding MaxMessageSize
- **Use Case**: Alerting when log messages are being discarded

**Metric**: `log_logged_bytes_total`
- **Type**: Counter  
- **Labels**: `namespace`, `log_type`
- **Description**: Total bytes of log messages successfully processed
- **Use Case**: Monitoring log volume and comparing to discarded logs

## Migration Notes

If you're updating existing tests or documentation:

1. **Find and Replace**:
   - `max_line_bytes` → `input tuning MaxMessageSize`
   - `maxLineBytes` (field name) → `maxMessageSize`

2. **Update Function Names**:
   - `aClusterLogForwarderWithMaxLineBytes` → `aClusterLogForwarderWithMaxMessageSize`

3. **Update Comments**:
   - Reference ClusterLogForwarder API instead of internal implementation details
   - Use proper CR structure: `spec.inputs[].application.tuning.maxRecordSize`

4. **Update Documentation**:
   - Use official API terminology
   - Reference OpenShift Cluster Logging documentation
   - Link to relevant API specs

## Best Practices

1. **Use API Terminology** - Always use the official ClusterLogForwarder API field names
2. **Be Consistent** - Use `MaxMessageSize` consistently across feature files and code
3. **Document Mapping** - Clearly document how CLF fields map to underlying collector configuration
4. **Natural Language** - In Gherkin, use natural language: "input tuning MaxMessageSize set to..."
5. **Code Clarity** - In Go code, use clear field and function names that match the API

## See Also

- [ClusterLogForwarder API Documentation](https://docs.openshift.com/container-platform/latest/logging/cluster-logging-deploying.html)
- [Vector Documentation](https://vector.dev/)
- LOG-6384: Add discarded log from source metric
