# ClusterLogForwarder Builder Pattern Examples

This document shows examples of using the `ClusterLogForwarderBuilder` from `cluster-logging-operator/test/runtime/observability` to create test ClusterLogForwarders.

## Overview

The builder pattern provides a fluent API for constructing ClusterLogForwarder resources. It handles:
- Input specification with visitors for custom configuration
- Output specification with type-specific helpers
- Automatic pipeline creation linking inputs to outputs
- Filter insertion between inputs and outputs

## Basic Pattern

```go
import (
    obs "github.com/openshift/cluster-logging-operator/api/observability/v1"
    obstestruntime "github.com/openshift/cluster-logging-operator/test/runtime/observability"
)

// Create base CLF
clf := &obs.ClusterLogForwarder{
    ObjectMeta: metav1.ObjectMeta{
        Name:      "instance",
        Namespace: "openshift-logging",
    },
}

// Build the spec
obstestruntime.NewClusterLogForwarderBuilder(clf).
    FromInput(obs.InputTypeApplication).  // Add input
    ToHttpOutput()                         // Add output and pipeline
```

This creates:
- An `application` input
- An `http` output  
- A pipeline connecting them

## Examples from Our Implementation

### 1. Application Input with MaxMessageSize Tuning

**Use Case**: Test LOG-6384 discarded logs metric when MaxMessageSize limit is set

```go
obstestruntime.NewClusterLogForwarderBuilder(clf).
    FromInput(obs.InputTypeApplication, func(spec *obs.InputSpec) {
        spec.Application.Tuning = &obs.ContainerInputTuningSpec{
            MaxMessageSize: resource.NewQuantity(int64(1024), resource.BinarySI),
        }
    }).
    ToHttpOutput(func(output *obs.OutputSpec) {
        output.HTTP.URL = "http://localhost:8080"
        output.HTTP.Method = "POST"
    })
```

**Result**:
```yaml
apiVersion: observability.openshift.io/v1
kind: ClusterLogForwarder
metadata:
  name: instance
  namespace: openshift-logging
spec:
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

### 2. Custom Input Name with Namespace Filtering

**Use Case**: Collect logs from specific namespaces

```go
obstestruntime.NewClusterLogForwarderBuilder(clf).
    FromInput(obs.InputTypeApplication, func(spec *obs.InputSpec) {
        spec.Name = "test-namespace-logs"
        spec.Application.Includes = []obs.NamespaceContainerSpec{
            {Namespace: "test-namespace"},
        }
    }).
    ToHttpOutput()
```

### 3. Multiple Inputs to Single Output

**Use Case**: Collect both application and infrastructure logs

```go
builder := obstestruntime.NewClusterLogForwarderBuilder(clf)

// First pipeline: application logs
builder.FromInput(obs.InputTypeApplication).
    ToHttpOutput()

// Second pipeline: infrastructure logs to same output
builder.FromInput(obs.InputTypeInfrastructure).
    ToOutputWithVisitor(func(output *obs.OutputSpec) {
        output.Name = "http"  // Reuses existing output
        output.Type = obs.OutputTypeHTTP
    }, "http")
```

### 4. Input with Filter

**Use Case**: Parse JSON logs before forwarding

```go
obstestruntime.NewClusterLogForwarderBuilder(clf).
    FromInput(obs.InputTypeApplication).
    WithParseJson().  // Add JSON parsing filter
    ToHttpOutput()
```

**Result**: Pipeline includes a filter that parses JSON from log messages.

### 5. Rate Limiting

**Use Case**: Limit log collection rate per container

```go
obstestruntime.NewClusterLogForwarderBuilder(clf).
    FromInput(obs.InputTypeApplication, func(spec *obs.InputSpec) {
        spec.Application.Tuning = &obs.ContainerInputTuningSpec{
            RateLimitPerContainer: &obs.LimitSpec{
                MaxRecordsPerSecond: 100,
            },
        }
    }).
    ToHttpOutput()
```

## Examples from cluster-logging-operator Tests

### Splunk with MaxMessageSize (from forward_to_splunk_test.go)

```go
obstestruntime.NewClusterLogForwarderBuilder(framework.Forwarder).
    FromInput(obs.InputTypeApplication, func(spec *obs.InputSpec) {
        spec.Name = "small-msg-app"
        spec.Application.Tuning = &obs.ContainerInputTuningSpec{
            MaxMessageSize: utils.GetPtr(resource.MustParse("64Ki")),
        }
    }).
    ToSplunkOutput(hecSecretKey, func(output *obs.OutputSpec) {
        output.Splunk.Index = "main"
    })
```

### Loki with Custom Labels (from application_logs_vector_test.go)

```go
builder.FromInput(obs.InputTypeApplication).
    WithLabelsFilter(map[string]string{
        "custom_label": "custom_value",
    }).
    ToLokiOutput(lokiURL, func(output *obs.OutputSpec) {
        output.Loki.LabelKeys = []string{"custom_label"}
    })
```

### Kafka with TLS (from forward_to_kafka_test.go)

```go
builder.FromInput(obs.InputTypeApplication).
    ToKafkaOutput(func(output *obs.OutputSpec) {
        output.Kafka.Topic = "application-logs"
        output.Kafka.Brokers = []string{"kafka-broker-1:9093"}
    })
```

## Visitor Pattern Details

The builder uses the **visitor pattern** to allow custom configuration of inputs, outputs, and filters.

### Input Visitors

```go
type InputSpecVisitor func(spec *obs.InputSpec)

// Example: Configure multiple aspects
FromInput(obs.InputTypeApplication, func(spec *obs.InputSpec) {
    // Set custom name
    spec.Name = "my-app-logs"
    
    // Configure tuning
    spec.Application.Tuning = &obs.ContainerInputTuningSpec{
        MaxMessageSize: resource.NewQuantity(2048, resource.BinarySI),
        RateLimitPerContainer: &obs.LimitSpec{
            MaxRecordsPerSecond: 100,
        },
    }
    
    // Filter by namespace
    spec.Application.Includes = []obs.NamespaceContainerSpec{
        {Namespace: "production"},
    }
    
    // Filter by labels
    spec.Application.Selector = &metav1.LabelSelector{
        MatchLabels: map[string]string{
            "app": "my-app",
        },
    }
})
```

### Output Visitors

```go
type OutputSpecVisitor func(spec *obs.OutputSpec)

// Example: Configure HTTP output
ToHttpOutput(func(output *obs.OutputSpec) {
    output.HTTP.URL = "https://log-receiver.example.com"
    output.HTTP.Method = "POST"
    output.HTTP.Headers = map[string]string{
        "X-Custom-Header": "value",
    }
    output.TLS = &obs.OutputTLSSpec{
        InsecureSkipVerify: true,
    }
})
```

### Filter Visitors

```go
type FilterSpecVisitor func(spec *obs.FilterSpec)

// Example: Configure custom filter
WithFilter("my-filter", func(filter *obs.FilterSpec) {
    filter.Type = obs.FilterTypeDetectMultiline
})
```

## Output Type Helpers

The builder provides type-specific helpers for all output types:

| Method | Output Type | Example |
|--------|-------------|---------|
| `ToHttpOutput()` | HTTP | Simple REST endpoint |
| `ToElasticSearchOutput()` | Elasticsearch | ES cluster |
| `ToLokiOutput()` | Loki | Grafana Loki |
| `ToSplunkOutput()` | Splunk | Splunk HEC |
| `ToKafkaOutput()` | Kafka | Kafka topic |
| `ToCloudwatchOutput()` | Cloudwatch | AWS CloudWatch |
| `ToS3Output()` | S3 | AWS S3 bucket |
| `ToSyslogOutput()` | Syslog | Syslog server |
| `ToOtlpOutput()` | OTLP | OpenTelemetry |
| `ToAzureMonitorOutput()` | Azure Monitor | Azure Monitor |
| `ToGoogleCloudLoggingOutput()` | GCL | Google Cloud Logging |

Each helper sets sensible defaults and allows customization via visitor functions.

## Common Patterns

### Pattern 1: Simple Input → Output

```go
obstestruntime.NewClusterLogForwarderBuilder(clf).
    FromInput(obs.InputTypeApplication).
    ToHttpOutput()
```

### Pattern 2: Input with Tuning → Output

```go
obstestruntime.NewClusterLogForwarderBuilder(clf).
    FromInput(obs.InputTypeApplication, func(spec *obs.InputSpec) {
        spec.Application.Tuning = &obs.ContainerInputTuningSpec{
            MaxMessageSize: resource.NewQuantity(1024, resource.BinarySI),
        }
    }).
    ToHttpOutput()
```

### Pattern 3: Input → Filter → Output

```go
obstestruntime.NewClusterLogForwarderBuilder(clf).
    FromInput(obs.InputTypeApplication).
    WithParseJson().
    ToHttpOutput()
```

### Pattern 4: Multiple Inputs → Single Output (Fan-in)

```go
builder := obstestruntime.NewClusterLogForwarderBuilder(clf)

builder.FromInput(obs.InputTypeApplication).
    AndInput(obs.InputTypeInfrastructure).  // Add second input to same pipeline
    ToHttpOutput()
```

### Pattern 5: Named Pipeline

```go
obstestruntime.NewClusterLogForwarderBuilder(clf).
    FromInput(obs.InputTypeApplication).
    Named("my-custom-pipeline").  // Custom pipeline name
    ToHttpOutput()
```

## Builder Methods Reference

### Creating Pipelines

| Method | Purpose |
|--------|---------|
| `FromInput(type, visitors...)` | Start pipeline with standard input type |
| `FromInputName(name, visitors...)` | Start pipeline with custom input name |
| `AndInput(type)` | Add additional input to pipeline |
| `AndInputName(name)` | Add additional named input to pipeline |

### Adding Filters

| Method | Purpose |
|--------|---------|
| `WithFilter(name, visitors...)` | Add custom filter |
| `WithParseJson()` | Add JSON parsing filter |
| `WithLabelsFilter(labels)` | Add labels filter |
| `WithMultilineErrorDetectionFilter()` | Add multiline detection |

### Naming

| Method | Purpose |
|--------|---------|
| `Named(name)` | Set custom pipeline name |

### Creating Outputs

All `To*Output()` methods accept optional visitor functions for customization.

## Best Practices

### 1. Use Visitors for Configuration

**Good**:
```go
FromInput(obs.InputTypeApplication, func(spec *obs.InputSpec) {
    spec.Application.Tuning = &obs.ContainerInputTuningSpec{
        MaxMessageSize: resource.NewQuantity(1024, resource.BinarySI),
    }
})
```

**Bad** (manual spec construction):
```go
clf.Spec.Inputs = append(clf.Spec.Inputs, obs.InputSpec{
    Name: "application",
    Type: obs.InputTypeApplication,
    Application: &obs.Application{
        Tuning: &obs.ContainerInputTuningSpec{
            MaxMessageSize: resource.NewQuantity(1024, resource.BinarySI),
        },
    },
})
```

### 2. Chain Methods for Readability

**Good**:
```go
builder.
    FromInput(obs.InputTypeApplication).
    WithParseJson().
    ToHttpOutput()
```

**Bad** (broken chain):
```go
builder.FromInput(obs.InputTypeApplication)
pipeline := builder.WithParseJson()
pipeline.ToHttpOutput()
```

### 3. Reuse Builder for Multiple Pipelines

**Good**:
```go
builder := obstestruntime.NewClusterLogForwarderBuilder(clf)

// Pipeline 1
builder.FromInput(obs.InputTypeApplication).ToHttpOutput()

// Pipeline 2
builder.FromInput(obs.InputTypeInfrastructure).ToLokiOutput(lokiURL)
```

### 4. Use Specific Output Helpers

**Good**:
```go
ToHttpOutput(func(output *obs.OutputSpec) {
    output.HTTP.URL = "http://localhost:8080"
})
```

**Bad** (generic visitor):
```go
ToOutputWithVisitor(func(output *obs.OutputSpec) {
    output.Type = obs.OutputTypeHTTP
    output.HTTP = &obs.HTTP{
        URL: "http://localhost:8080",
    }
}, "http")
```

## References

- [ClusterLogForwarderBuilder source](../cluster-logging-operator/master/test/runtime/observability/cluster_log_forwarder.go)
- [Splunk test examples](../cluster-logging-operator/master/test/functional/outputs/splunk/forward_to_splunk_test.go)
- [Flow control test examples](../cluster-logging-operator/master/test/e2e/flowcontrol/flowcontrol_test.go)
- [ObservabilityAPI v1](../cluster-logging-operator/master/api/observability/v1/)
