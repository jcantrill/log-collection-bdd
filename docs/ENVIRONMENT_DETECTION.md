# Environment Detection

This document explains how the BDD test framework automatically detects whether it's running in a pod or locally, and how it configures clients accordingly.

## Overview

The test framework uses **automatic environment detection** to configure itself appropriately for:
- Kubernetes client configuration
- Prometheus endpoint URLs

This allows the same test code to run seamlessly in both development (local with kubeconfig) and production (pod with ServiceAccount) environments.

## Detection Mechanism

### Primary Signal: `KUBERNETES_SERVICE_HOST`

The framework detects in-cluster execution by checking the `KUBERNETES_SERVICE_HOST` environment variable:

```go
if os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
    // Running inside a Kubernetes pod
} else {
    // Running locally
}
```

**Why this works**:
- Kubernetes automatically injects this variable into every pod
- It's never set in local development environments
- It's a reliable, standard signal across all Kubernetes distributions

## Kubernetes Client Configuration

**File**: `internal/steps/cluster/kubernetes_client.go`

**Function**: `newKubernetesClient()`

### In-Cluster Mode

**Detection**: `KUBERNETES_SERVICE_HOST` is set

**Configuration Source**:
- Uses `rest.InClusterConfig()`
- Reads ServiceAccount token from `/var/run/secrets/kubernetes.io/serviceaccount/token`
- Uses cluster CA from `/var/run/secrets/kubernetes.io/serviceaccount/ca.crt`
- Connects to `https://kubernetes.default.svc`

**Behavior**:
```go
config, err := rest.InClusterConfig()
if err == nil {
    // Success - we're in a pod
    return kubernetes.NewForConfig(config)
}
```

### Out-of-Cluster Mode (Local)

**Detection**: `rest.InClusterConfig()` fails

**Configuration Source** (in priority order):
1. `$KUBECONFIG` environment variable
2. `~/.kube/config` (default location)

**Behavior**:
```go
kubeconfigPath := os.Getenv("KUBECONFIG")
if kubeconfigPath == "" {
    kubeconfigPath = "~/.kube/config"
}
config, err := clientcmd.BuildConfigFromFlags("", kubeconfigPath)
```

## Prometheus Client Configuration

**File**: `internal/steps/cluster/prometheus_client.go`

**Function**: `getPrometheusURL()`

### Priority Order

1. **Explicit Configuration** (highest priority):
   ```bash
   export PROMETHEUS_URL="http://localhost:9091"
   ```
   Use case: Custom Prometheus, local port-forward, non-standard setup

2. **In-Cluster Detection**:
   ```go
   if os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
       return "https://prometheus-k8s.openshift-monitoring.svc:9091"
   }
   ```
   Use case: Running in a pod, use cluster service DNS

3. **Local Without Config**:
   ```go
   return "" // Empty - will trigger helpful error
   ```
   Use case: Running locally without setting PROMETHEUS_URL

### Configuration Matrix

| Environment | PROMETHEUS_URL Set | Result URL | Notes |
|-------------|-------------------|------------|-------|
| Pod | No | `https://prometheus-k8s.openshift-monitoring.svc:9091` | Auto-detected |
| Pod | Yes | User-provided value | Override default |
| Local | No | `""` (empty) | Error with helpful hint |
| Local | Yes | User-provided value | Required for local |

## Step Validation: Prometheus Availability

**File**: `internal/steps/cluster/prometheus_steps.go`

**Function**: `prometheusMonitoringIsAvailable()`

### Smart Error Messages

The step provides **context-aware error messages** based on the environment:

#### Scenario 1: Local, No PROMETHEUS_URL Set

```
Error: prometheus URL not configured: set PROMETHEUS_URL environment variable or use port-forward:
  oc port-forward -n openshift-monitoring svc/prometheus-k8s 9091:9091 &
  export PROMETHEUS_URL=http://localhost:9091
```

**Trigger**: `getPrometheusURL()` returns empty string

#### Scenario 2: Local, DNS Resolution Fails

```
Error: prometheus not available (running locally): dial tcp: lookup prometheus-k8s.openshift-monitoring.svc: no such host
Hint: Set PROMETHEUS_URL or use port-forward:
  oc port-forward -n openshift-monitoring svc/prometheus-k8s 9091:9091 &
  export PROMETHEUS_URL=http://localhost:9091
```

**Trigger**: 
- Error contains "no such host"
- `KUBERNETES_SERVICE_HOST` is not set

#### Scenario 3: In-Cluster, Service Not Found

```
Error: prometheus service not found in cluster: dial tcp: lookup prometheus-k8s.openshift-monitoring.svc: no such host
Hint: Verify OpenShift monitoring is installed:
  oc get svc -n openshift-monitoring prometheus-k8s
```

**Trigger**:
- Error contains "no such host"
- `KUBERNETES_SERVICE_HOST` is set

#### Scenario 4: Other Connection Errors

```
Error: prometheus not available: <original error>
```

**Trigger**: Any other error type

## User Experience

### Local Development Flow

```bash
# Step 1: Developer runs tests
$ go test -v

# Step 2: Tests detect local environment
# Kubernetes client: Uses ~/.kube/config ✓
# Prometheus: No URL configured ✗

# Step 3: Helpful error message
Error: prometheus URL not configured: set PROMETHEUS_URL environment variable or use port-forward:
  oc port-forward -n openshift-monitoring svc/prometheus-k8s 9091:9091 &
  export PROMETHEUS_URL=http://localhost:9091

# Step 4: Developer follows the hint
$ oc port-forward -n openshift-monitoring svc/prometheus-k8s 9091:9091 &
$ export PROMETHEUS_URL=http://localhost:9091

# Step 5: Tests run successfully
$ go test -v
✓ All tests pass
```

### Pod Execution Flow

```bash
# Step 1: Pod starts with ServiceAccount
$ /tests/bdd-tests

# Step 2: Tests detect in-cluster environment
# Kubernetes client: Uses ServiceAccount ✓
# Prometheus: Uses cluster service DNS ✓

# Step 3: Tests run successfully (no manual config needed)
✓ All tests pass
```

## Configuration Precedence

### Kubernetes Client

```
1. In-cluster config (ServiceAccount)
   ↓ (if fails)
2. $KUBECONFIG environment variable
   ↓ (if not set)
3. ~/.kube/config
   ↓ (if fails)
4. Error with clear message
```

### Prometheus URL

```
1. PROMETHEUS_URL environment variable (explicit)
   ↓ (if not set)
2. In-cluster detection → cluster service URL
   ↓ (if not in-cluster)
3. Empty → error with helpful hint
```

## Environment Variables Summary

| Variable | Purpose | Default | Required |
|----------|---------|---------|----------|
| `KUBERNETES_SERVICE_HOST` | Auto-injected by Kubernetes to detect in-cluster | (none) | No (auto-set by K8s) |
| `KUBECONFIG` | Path to kubeconfig file | `~/.kube/config` | No (local only) |
| `PROMETHEUS_URL` | Prometheus endpoint URL | Auto-detected | Yes (local), No (pod) |

## Testing the Detection

### Verify Kubernetes Client Detection

```bash
# Test in-cluster detection (will fail locally, which is correct)
$ go run -c <<EOF
package main
import (
    "fmt"
    "os"
)
func main() {
    if os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
        fmt.Println("In-cluster mode")
    } else {
        fmt.Println("Local mode")
    }
}
EOF

# Expected output locally: "Local mode"
# Expected output in pod: "In-cluster mode"
```

### Verify Prometheus URL Detection

```bash
# Test 1: No PROMETHEUS_URL set (local)
$ unset PROMETHEUS_URL
$ go test -run TestPrometheus -v 2>&1 | grep "prometheus URL not configured"

# Test 2: PROMETHEUS_URL set
$ export PROMETHEUS_URL="http://localhost:9091"
$ go test -run TestPrometheus -v
# Should attempt to connect to localhost:9091

# Test 3: Simulate in-cluster
$ export KUBERNETES_SERVICE_HOST="10.0.0.1"
$ unset PROMETHEUS_URL
$ go test -run TestPrometheus -v 2>&1 | grep "prometheus-k8s.openshift-monitoring.svc"
```

## Best Practices

### For Developers

1. **Always set PROMETHEUS_URL locally**:
   ```bash
   export PROMETHEUS_URL="http://localhost:9091"
   ```

2. **Use port-forwarding for Prometheus**:
   ```bash
   oc port-forward -n openshift-monitoring svc/prometheus-k8s 9091:9091 &
   ```

3. **Or skip Prometheus tests locally**:
   ```bash
   GODOG_TAGS="~@alert && ~@query" go test -v
   ```

### For CI/CD

1. **In-cluster execution**: No configuration needed - everything auto-detects

2. **Out-of-cluster CI runners**: Set PROMETHEUS_URL explicitly
   ```yaml
   env:
     - name: PROMETHEUS_URL
       value: "http://prometheus-service:9090"
   ```

### For Custom Setups

1. **Non-standard Prometheus**: Always set PROMETHEUS_URL
   ```bash
   export PROMETHEUS_URL="https://custom-prometheus.example.com:9090"
   ```

2. **Multiple clusters**: Use kubeconfig contexts
   ```bash
   export KUBECONFIG=/path/to/kubeconfig
   kubectl config use-context my-cluster
   ```

## Troubleshooting

### "No such host" error locally

**Cause**: Tests are trying to use in-cluster service DNS while running locally

**Fix**: Set PROMETHEUS_URL
```bash
export PROMETHEUS_URL="http://localhost:9091"
```

### "Prometheus not available" in pod

**Cause**: OpenShift monitoring not installed or service name different

**Fix**: Verify monitoring
```bash
oc get svc -n openshift-monitoring
oc get clusteroperator monitoring
```

### Tests use wrong kubeconfig

**Cause**: Multiple kubeconfig files

**Fix**: Set KUBECONFIG explicitly
```bash
export KUBECONFIG=/path/to/correct/kubeconfig
```

## Implementation Details

### Code Locations

- **Kubernetes client detection**: `internal/steps/cluster/kubernetes_client.go` → `newKubernetesClient()`
- **Prometheus URL detection**: `internal/steps/cluster/prometheus_client.go` → `getPrometheusURL()`
- **Prometheus validation**: `internal/steps/cluster/prometheus_steps.go` → `prometheusMonitoringIsAvailable()`

### Key Functions

```go
// Detects environment and creates K8s client
func newKubernetesClient() (*kubernetes.Clientset, *rest.Config, error)

// Returns appropriate Prometheus URL based on environment
func getPrometheusURL() string

// Creates Prometheus client with detected URL
func newPrometheusClient() (promv1.API, error)

// Validates Prometheus with helpful errors
func (cc *ClusterContext) prometheusMonitoringIsAvailable() error
```

## See Also

- [RUNNING.md](RUNNING.md) - Complete guide for running tests locally and in pods
- [VALIDATION.md](VALIDATION.md) - Validation strategy and error handling
- [ARCHITECTURE.md](ARCHITECTURE.md) - Overall architecture and design patterns
