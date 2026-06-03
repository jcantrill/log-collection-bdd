# HTTP Receiver for BDD Tests

This document explains the HTTP receiver helper functions used for testing log forwarding.

## Overview

The HTTP receiver is a Vector-based log receiver that accepts logs via HTTP and stores them to files. It's used in BDD tests to verify that ClusterLogForwarder correctly forwards logs to HTTP outputs.

## Architecture

```
┌─────────────────────────────────────────────────────────────┐
│ ClusterLogForwarder (Vector Collector)                     │
│ - Collects logs from pods                                  │
│ - Forwards to HTTP output                                  │
└────────────────┬────────────────────────────────────────────┘
                 │
                 │ HTTP POST (JSON lines)
                 ↓
┌─────────────────────────────────────────────────────────────┐
│ HTTP Receiver (Vector HTTP Server)                         │
│ - Listens on port 8090                                     │
│ - Receives JSON logs via HTTP                              │
│ - Routes logs by type (application/infrastructure/audit)   │
│ - Writes to /tmp/container/, /tmp/journal/, /tmp/audit/    │
└─────────────────────────────────────────────────────────────┘
```

## Components

### Deployment

**Name**: `http-receiver`  
**Replicas**: 1  
**Image**: `quay.io/openshift-logging/vector:latest`  
**Port**: 8090 (HTTP)

### Service

**Name**: `http-receiver`  
**Type**: ClusterIP  
**Port**: 8090 → 8090

**Cluster-local endpoint**: `http://http-receiver.<namespace>.svc.cluster.local:8090`

### ConfigMap

**Name**: `http-receiver`

Contains:
- `vector.toml` - Vector configuration
- `run-vector.sh` - Startup script

## Vector Configuration

The receiver uses Vector's `http_server` source:

```toml
[sources.my_source]
type = "http_server"
address = "0.0.0.0:8090"
decoding.codec = "json"
framing.method = "newline_delimited"

[transforms.route_logs]
type = "route"
inputs = ["my_source"]
route.audit = '.log_type == "audit"'
route.container = 'exists(.kubernetes)'
route.journal = '!exists(.kubernetes)'

[sinks.container]
inputs = ["route_logs.container"]
type = "file"
path = "/tmp/container/{{kubernetes.namespace_name}}_{{kubernetes.pod_name}}_{{kubernetes.container_name}}.json"
[sinks.container.encoding]
codec = "json"

[sinks.out_journal]
inputs = ["route_logs.journal"]
type = "file"
path = "/tmp/journal/journal.json"
[sinks.out_journal.encoding]
codec = "json"

[sinks.out_audit]
inputs = ["route_logs.audit"]
type = "file"
path = "/tmp/audit/audit.json"
[sinks.out_audit.encoding]
codec = "json"
```

### Log Routing

**Container logs** (has `.kubernetes` field):
- Path: `/tmp/container/{namespace}_{pod}_{container}.json`
- Example: `/tmp/container/myapp_pod-123_nginx.json`

**Journal logs** (no `.kubernetes` field):
- Path: `/tmp/journal/journal.json`

**Audit logs** (`.log_type == "audit"`):
- Path: `/tmp/audit/audit.json`

## Usage

### Deploy HTTP Receiver

```go
import (
    "github.com/openshift/log-collection-bdd/internal/steps/receivers"
    "github.com/openshift/log-collection-bdd/internal/steps/cluster"
)

// Create cluster context
cc, err := cluster.NewClusterContext()

// Deploy HTTP receiver
receiver, err := receivers.DeployHttpReceiver(cc, "test-namespace")
if err != nil {
    return fmt.Errorf("failed to deploy receiver: %w", err)
}

// Get the URL for ClusterLogForwarder output
outputURL := receiver.URL()
// Returns: http://http-receiver.test-namespace.svc.cluster.local:8090
```

### Configure ClusterLogForwarder Output

```go
// Build ClusterLogForwarder with HTTP output pointing to receiver
obstestruntime.NewClusterLogForwarderBuilder(clf).
    FromInput(obs.InputTypeApplication).
    ToHttpOutput(func(output *obs.OutputSpec) {
        output.HTTP.URL = receiver.URL()  // ← Use receiver URL
        output.HTTP.Method = "POST"
    })
```

### Check if Logs Received

```go
// Wait for logs to arrive
hasLogs, err := receiver.HasLogs(30 * time.Second)
if err != nil {
    return fmt.Errorf("failed to check for logs: %w", err)
}

if !hasLogs {
    return fmt.Errorf("no logs received")
}
```

### Get Cluster-Local Endpoint

```go
endpoint := receiver.ClusterLocalEndpoint()
// Returns: http://http-receiver.test-namespace.svc.cluster.local:8090
```

### Delete Receiver

```go
// Clean up receiver resources
if err := receiver.Delete(); err != nil {
    return fmt.Errorf("failed to delete receiver: %w", err)
}
```

## HttpReceiver Type

### Fields

```go
type HttpReceiver struct {
    Deployment *apps.Deployment       // Kubernetes Deployment
    Service    *corev1.Service        // Kubernetes Service
    ConfigMap  *corev1.ConfigMap      // Configuration
    cc         *cluster.ClusterContext // Cluster context
}
```

### Methods

#### DeployHttpReceiver

```go
func DeployHttpReceiver(cc *cluster.ClusterContext, namespace string) (*HttpReceiver, error)
```

**Purpose**: Deploy an HTTP receiver in the specified namespace

**Parameters**:
- `cc` - Cluster context for K8s client
- `namespace` - Target namespace

**Returns**: `*HttpReceiver` with Deployment, Service, ConfigMap

**What it does**:
1. Creates ConfigMap with Vector configuration
2. Creates Deployment (1 replica)
3. Creates Service (ClusterIP)
4. Waits for deployment to be ready (2 minute timeout)

**Example**:
```go
receiver, err := receivers.DeployHttpReceiver(cc, "openshift-logging")
```

#### ClusterLocalEndpoint

```go
func (r *HttpReceiver) ClusterLocalEndpoint() string
```

**Purpose**: Get cluster-local URL

**Returns**: `http://{service}.{namespace}.svc.cluster.local:8090`

**Example**:
```go
url := receiver.ClusterLocalEndpoint()
// "http://http-receiver.openshift-logging.svc.cluster.local:8090"
```

#### URL

```go
func (r *HttpReceiver) URL() string
```

**Purpose**: Alias for ClusterLocalEndpoint()

#### Delete

```go
func (r *HttpReceiver) Delete() error
```

**Purpose**: Remove all receiver resources

**What it deletes**:
- Service
- Deployment (with zero grace period)
- ConfigMap

**Returns**: Combined error if any deletion fails

**Example**:
```go
if err := receiver.Delete(); err != nil {
    log.Printf("Warning: cleanup failed: %v", err)
}
```

#### HasLogs

```go
func (r *HttpReceiver) HasLogs(timeout time.Duration) (bool, error)
```

**Purpose**: Check if receiver has received any logs

**Parameters**:
- `timeout` - How long to wait for logs

**Returns**: `true` if logs exist in `/tmp/container`

**Example**:
```go
hasLogs, err := receiver.HasLogs(30 * time.Second)
```

#### GetPodName

```go
func (r *HttpReceiver) GetPodName() (string, error)
```

**Purpose**: Get the name of the receiver pod

**Returns**: Pod name (e.g., `http-receiver-5d7f8c9b-abcde`)

#### RunCommand

```go
func (r *HttpReceiver) RunCommand(cmd string, timeout time.Duration) (string, error)
```

**Purpose**: Execute a command in the receiver pod

**Status**: 🚧 TODO - Needs pod exec implementation

**Parameters**:
- `cmd` - Command to run
- `timeout` - Command timeout

**Example** (future):
```go
output, err := receiver.RunCommand("ls /tmp/container", 10*time.Second)
```

## Example BDD Scenario

```gherkin
Scenario: Logs are forwarded to HTTP receiver
  # Setup cluster
  Given a running OpenShift cluster
  And the cluster-logging-operator is deployed
  
  # Deploy HTTP receiver
  Given an HTTP receiver is deployed in namespace "test-logs"
  
  # Create CLF pointing to receiver
  Given a ClusterLogForwarder with HTTP output to the receiver
  And I create the ClusterLogForwarder
  
  # Generate logs
  And a test application that generates logs
  When the application logs 10 messages
  
  # Verify logs received
  Then the HTTP receiver should have received logs within 30 seconds
  And the logs should be in the container log directory
```

## Implementation Example

```go
package steps

import (
    "time"
    "github.com/cucumber/godog"
    "github.com/openshift/log-collection-bdd/internal/steps/receivers"
)

type TestContext struct {
    receiver *receivers.HttpReceiver
    // ... other fields
}

func (tc *TestContext) anHttpReceiverIsDeployed(namespace string) error {
    var err error
    tc.receiver, err = receivers.DeployHttpReceiver(tc.cc, namespace)
    return err
}

func (tc *TestContext) aClusterLogForwarderWithHttpOutputToReceiver() error {
    clf := &obs.ClusterLogForwarder{/*...*/}
    
    obstestruntime.NewClusterLogForwarderBuilder(clf).
        FromInput(obs.InputTypeApplication).
        ToHttpOutput(func(output *obs.OutputSpec) {
            output.HTTP.URL = tc.receiver.URL()
            output.HTTP.Method = "POST"
        })
    
    return nil
}

func (tc *TestContext) theHttpReceiverShouldHaveReceivedLogs(seconds int) error {
    hasLogs, err := tc.receiver.HasLogs(time.Duration(seconds) * time.Second)
    if err != nil {
        return err
    }
    
    if !hasLogs {
        return fmt.Errorf("no logs received after %d seconds", seconds)
    }
    
    return nil
}

func (tc *TestContext) cleanupReceiver() error {
    if tc.receiver != nil {
        return tc.receiver.Delete()
    }
    return nil
}
```

## Resource Labels

All resources are labeled for identification:

```yaml
labels:
  app: log-collection-bdd
  managed: bdd-tests
  component: http-receiver
```

**Vector exclusion label**:
```yaml
vector.dev/exclude: "true"  # Don't collect logs from the receiver itself
```

## Security

### Pod Security

```yaml
securityContext:
  allowPrivilegeEscalation: false
  capabilities:
    drop: ["ALL"]
  runAsNonRoot: true
  seccompProfile:
    type: RuntimeDefault
```

### Probes

**Readiness**:
```yaml
tcpSocket:
  port: 8090
initialDelaySeconds: 5
periodSeconds: 10
```

**Liveness**:
```yaml
tcpSocket:
  port: 8090
initialDelaySeconds: 15
periodSeconds: 20
```

## Troubleshooting

### Receiver Not Starting

**Check deployment**:
```bash
oc get deployment http-receiver -n <namespace>
oc get pods -l app=http-receiver -n <namespace>
```

**Check logs**:
```bash
oc logs -l app=http-receiver -n <namespace>
```

### No Logs Received

**Verify CLF output URL**:
```bash
oc get clusterlogforwarder instance -n openshift-logging -o yaml | grep -A5 http
```

**Check receiver service**:
```bash
oc get svc http-receiver -n <namespace>
```

**Test connectivity from collector pod**:
```bash
oc exec -n openshift-logging <collector-pod> -- curl -v http://http-receiver.<namespace>.svc.cluster.local:8090
```

### Cleanup Issues

**Manual cleanup**:
```bash
oc delete deployment http-receiver -n <namespace>
oc delete service http-receiver -n <namespace>
oc delete configmap http-receiver -n <namespace>
```

**Delete all receivers**:
```bash
oc delete deployment,service,configmap -l component=http-receiver -n <namespace>
```

## Future Enhancements

### TODO: Pod Exec Implementation

The `RunCommand` method needs actual pod exec implementation:

```go
// Use client-go's pod exec
import (
    "k8s.io/client-go/tools/remotecommand"
    "k8s.io/kubectl/pkg/scheme"
)

func (r *HttpReceiver) RunCommand(cmd string, timeout time.Duration) (string, error) {
    req := r.cc.K8sClient.CoreV1().RESTClient().
        Post().
        Resource("pods").
        Name(podName).
        Namespace(r.Deployment.Namespace).
        SubResource("exec").
        VersionedParams(&corev1.PodExecOptions{
            Command: []string{"sh", "-c", cmd},
            Stdout:  true,
            Stderr:  true,
        }, scheme.ParameterCodec)
    
    exec, err := remotecommand.NewSPDYExecutor(r.cc.Config, "POST", req.URL())
    // ... implementation
}
```

### TODO: Log Parsing

Add methods to parse and return logs:

```go
func (r *HttpReceiver) ApplicationLogs(timeout time.Duration) ([]Log, error)
func (r *HttpReceiver) InfrastructureLogs(timeout time.Duration) ([]Log, error)
func (r *HttpReceiver) AuditLogs(timeout time.Duration) ([]Log, error)
```

### TODO: Log Query

Add methods to query specific logs:

```go
func (r *HttpReceiver) QueryLogs(filter string, timeout time.Duration) ([]Log, error)
func (r *HttpReceiver) CountLogs(logType string, timeout time.Duration) (int, error)
```

## See Also

- [cluster-logging-operator/test/framework/e2e/http_vector.go](../cluster-logging-operator/master/test/framework/e2e/http_vector.go) - Original implementation
- [Vector HTTP Server Source](https://vector.dev/docs/reference/configuration/sources/http_server/) - Vector documentation
- [IMPLEMENTATION_LOG.md](IMPLEMENTATION_LOG.md) - Implementation progress
