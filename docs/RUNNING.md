# Running BDD Tests

This document explains how to run the BDD tests both locally (development) and in a pod (CI/CD).

## Prerequisites

- Go 1.23 or later
- Access to an OpenShift cluster
- cluster-logging-operator deployed in the cluster

## Running Locally

The tests automatically detect whether they're running inside a cluster or locally and configure themselves appropriately.

### 1. Configure Cluster Access

Ensure you have a valid kubeconfig:

```bash
# Verify cluster access
oc whoami
oc cluster-info
```

The tests will use your kubeconfig automatically from:
1. `$KUBECONFIG` environment variable
2. `~/.kube/config` (default location)

### 2. Run All Tests

```bash
# Build and run
go test -v

# Or using the Makefile
make test
```

### 3. Run Specific Scenarios

```bash
# Run only smoke tests
GODOG_TAGS="@smoke" go test -v

# Run a specific feature file
go test -v --godog.paths=features/clusterlogforwarder/discarded_logs_metric.feature

# Run with pretty output
go test -v --godog.format=pretty
```

### 4. Set Prometheus URL (Required for Local)

**The tests automatically detect your environment**:

- **In a Pod**: Uses `https://prometheus-k8s.openshift-monitoring.svc:9091` (no config needed)
- **Local**: Requires `PROMETHEUS_URL` environment variable

**For local development, set up Prometheus access**:

```bash
# Option 1: Port forward to Prometheus (recommended)
oc port-forward -n openshift-monitoring svc/prometheus-k8s 9091:9091 &
export PROMETHEUS_URL="http://localhost:9091"
go test -v

# Option 2: Skip Prometheus tests (run without @alert scenarios)
GODOG_TAGS="~@alert && ~@query" go test -v
```

**If you see "prometheus not available"**:
The test will provide helpful hints:
```
prometheus URL not configured: set PROMETHEUS_URL environment variable or use port-forward:
  oc port-forward -n openshift-monitoring svc/prometheus-k8s 9091:9091 &
  export PROMETHEUS_URL=http://localhost:9091
```

### 5. Using Different Kubeconfig

```bash
# Use a specific kubeconfig file
KUBECONFIG=/path/to/my/kubeconfig go test -v

# Or set it globally
export KUBECONFIG=/path/to/my/kubeconfig
go test -v
```

---

## Running in a Pod

The tests are designed to run inside a Kubernetes pod for CI/CD pipelines.

### 1. Build Container Image

```dockerfile
# Dockerfile
FROM golang:1.23 AS builder
WORKDIR /workspace
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go test -c -o bdd-tests

FROM registry.access.redhat.com/ubi9/ubi-minimal:latest
WORKDIR /tests
COPY --from=builder /workspace/bdd-tests .
COPY --from=builder /workspace/features ./features
ENTRYPOINT ["/tests/bdd-tests"]
```

Build the image:
```bash
podman build -t log-collection-bdd:latest .
```

### 2. Create ServiceAccount with Permissions

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: log-collection-bdd
  namespace: openshift-logging
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: log-collection-bdd
rules:
  # Access to cluster resources
  - apiGroups: [""]
    resources: ["nodes", "pods", "services"]
    verbs: ["get", "list", "watch"]
  
  # Access to deployments
  - apiGroups: ["apps"]
    resources: ["deployments"]
    verbs: ["get", "list", "watch"]
  
  # Access to ClusterLogForwarder
  - apiGroups: ["logging.openshift.io"]
    resources: ["clusterlogforwarders"]
    verbs: ["get", "list", "watch", "create", "update", "delete"]
  
  # Access to Prometheus (if needed)
  - apiGroups: ["monitoring.coreos.com"]
    resources: ["servicemonitors", "prometheusrules"]
    verbs: ["get", "list", "watch", "create", "update", "delete"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: log-collection-bdd
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: log-collection-bdd
subjects:
  - kind: ServiceAccount
    name: log-collection-bdd
    namespace: openshift-logging
```

Apply the permissions:
```bash
oc apply -f serviceaccount.yaml
```

### 3. Run as a Job

```yaml
apiVersion: batch/v1
kind: Job
metadata:
  name: log-collection-bdd-tests
  namespace: openshift-logging
spec:
  template:
    spec:
      serviceAccountName: log-collection-bdd
      restartPolicy: Never
      containers:
      - name: test-runner
        image: log-collection-bdd:latest
        args:
          - "--godog.format=junit"
          - "--godog.tags=@smoke"
        env:
        - name: PROMETHEUS_URL
          value: "https://prometheus-k8s.openshift-monitoring.svc:9091"
        volumeMounts:
        - name: test-results
          mountPath: /results
      volumes:
      - name: test-results
        emptyDir: {}
```

Run the job:
```bash
oc apply -f test-job.yaml

# Watch the job
oc get jobs -n openshift-logging -w

# View logs
oc logs job/log-collection-bdd-tests -n openshift-logging
```

### 4. Run as a Pod (Interactive)

For debugging, run as an interactive pod:

```bash
oc run bdd-tests \
  --image=log-collection-bdd:latest \
  --serviceaccount=log-collection-bdd \
  --namespace=openshift-logging \
  --rm -it \
  -- --godog.format=pretty --godog.tags=@smoke
```

---

## Configuration

### Environment Variables

The tests support several environment variables:

| Variable | Description | Default |
|----------|-------------|---------|
| `KUBECONFIG` | Path to kubeconfig file (local only) | `~/.kube/config` |
| `PROMETHEUS_URL` | Prometheus endpoint URL | `https://prometheus-k8s.openshift-monitoring.svc:9091` |
| `GODOG_TAGS` | Filter scenarios by tags | (none - runs all) |

### Godog Options

| Option | Description | Example |
|--------|-------------|---------|
| `--godog.format` | Output format | `pretty`, `junit`, `cucumber` |
| `--godog.tags` | Filter by tags | `@smoke`, `@alert`, `~@skip` |
| `--godog.paths` | Run specific files | `features/path/to/file.feature` |
| `--godog.stop-on-failure` | Stop on first failure | (boolean flag) |

---

## Execution Modes

### Local Development (Out-of-Cluster)

**How it's detected**: When `KUBERNETES_SERVICE_HOST` environment variable is not set

**Configuration source**:
1. `$KUBECONFIG` environment variable
2. `~/.kube/config` file

**Prometheus**: May need port-forwarding or `PROMETHEUS_URL` override

**Use case**: Development, debugging, quick iteration

### Pod Execution (In-Cluster)

**How it's detected**: When `KUBERNETES_SERVICE_HOST` environment variable is set

**Configuration source**: In-cluster ServiceAccount credentials at `/var/run/secrets/kubernetes.io/serviceaccount/`

**Prometheus**: Uses in-cluster service DNS

**Use case**: CI/CD pipelines, automated testing, production validation

---

## Testing Different Scenarios

### Smoke Tests Only

```bash
# Local
GODOG_TAGS="@smoke" go test -v

# In pod
oc run bdd-tests --image=log-collection-bdd:latest \
  --serviceaccount=log-collection-bdd \
  --rm -it -- --godog.tags=@smoke
```

### Alert Tests

```bash
GODOG_TAGS="@alert" go test -v
```

### Exclude Slow Tests

```bash
GODOG_TAGS="~@slow" go test -v
```

### Combine Tags

```bash
# Run smoke OR alert tests
GODOG_TAGS="@smoke,@alert" go test -v

# Run smoke tests but NOT edge cases
GODOG_TAGS="@smoke && ~@edge-case" go test -v
```

---

## Troubleshooting

### "unable to load in-cluster configuration"

**Problem**: Running locally but tests try to use in-cluster config

**Solution**: This is now handled automatically. If you see this error, ensure you have a valid kubeconfig:
```bash
oc whoami
echo $KUBECONFIG
```

### "failed to build config from kubeconfig"

**Problem**: Kubeconfig file not found or invalid

**Solution**:
```bash
# Check kubeconfig location
ls -la ~/.kube/config

# Or set KUBECONFIG
export KUBECONFIG=/path/to/kubeconfig
```

### "cluster-logging-operator not found"

**Problem**: Operator not deployed in cluster

**Solution**:
```bash
# Verify operator is installed
oc get deployment cluster-logging-operator -n openshift-logging

# Check operator pods are running
oc get pods -n openshift-logging -l name=cluster-logging-operator
```

### "prometheus not available" or "prometheus URL not configured"

**Problem**: Cannot connect to Prometheus

The tests now **auto-detect** your environment and provide helpful error messages:

**Running Locally** (common case):
```
Error: prometheus URL not configured: set PROMETHEUS_URL environment variable or use port-forward:
  oc port-forward -n openshift-monitoring svc/prometheus-k8s 9091:9091 &
  export PROMETHEUS_URL=http://localhost:9091
```

**Solution**:
```bash
# Step 1: Port forward Prometheus
oc port-forward -n openshift-monitoring svc/prometheus-k8s 9091:9091 &

# Step 2: Set Prometheus URL
export PROMETHEUS_URL="http://localhost:9091"

# Step 3: Run tests
go test -v

# Alternative: Skip Prometheus-dependent tests
GODOG_TAGS="~@alert && ~@query" go test -v
```

**Running In-Cluster** (pod):
```bash
# Verify Prometheus is running
oc get pods -n openshift-monitoring | grep prometheus

# Check service exists
oc get svc -n openshift-monitoring prometheus-k8s

# Check if monitoring is installed
oc get clusteroperator monitoring
```

**Custom Prometheus**:
```bash
# Use a different Prometheus instance
export PROMETHEUS_URL="https://my-prometheus.example.com:9090"
go test -v
```

### Permission Denied Errors

**Problem**: ServiceAccount lacks required permissions

**Solution**:
```bash
# Check ServiceAccount permissions
oc auth can-i list pods --as=system:serviceaccount:openshift-logging:log-collection-bdd

# Apply the ClusterRole and ClusterRoleBinding from section 2 above
```

---

## Best Practices

### Local Development

1. **Use a test cluster** - Don't run tests against production
2. **Port forward Prometheus** - Use `oc port-forward` for reliable access
3. **Run specific tags** - Use `@smoke` for quick validation
4. **Watch logs** - Use `--godog.format=pretty` for readable output

### CI/CD Pipelines

1. **Use Jobs not Pods** - Jobs handle completion and failure correctly
2. **Save test results** - Mount a volume for JUnit XML output
3. **Set resource limits** - Prevent test pods from consuming too many resources
4. **Use dedicated ServiceAccount** - Don't reuse cluster-admin or operator SA
5. **Tag your tests** - Use tags to control which tests run in which pipeline stages

### Security

1. **Minimal permissions** - Grant only the permissions tests need
2. **Namespace isolation** - Run tests in their own namespace when possible
3. **No cluster-admin** - Tests should never need cluster-admin privileges
4. **Clean up resources** - Ensure tests clean up after themselves

---

## Examples

### Quick Local Test

```bash
# Run smoke tests with pretty output
GODOG_TAGS="@smoke" go test -v --godog.format=pretty
```

### CI/CD Pipeline (Tekton)

```yaml
apiVersion: tekton.dev/v1beta1
kind: Task
metadata:
  name: run-bdd-tests
spec:
  params:
    - name: tags
      default: "@smoke"
  steps:
    - name: run-tests
      image: log-collection-bdd:latest
      command:
        - /tests/bdd-tests
      args:
        - --godog.format=junit
        - --godog.tags=$(params.tags)
      env:
        - name: PROMETHEUS_URL
          value: https://prometheus-k8s.openshift-monitoring.svc:9091
```

### Continuous Validation (CronJob)

```yaml
apiVersion: batch/v1
kind: CronJob
metadata:
  name: log-collection-bdd-hourly
  namespace: openshift-logging
spec:
  schedule: "0 * * * *"  # Every hour
  jobTemplate:
    spec:
      template:
        spec:
          serviceAccountName: log-collection-bdd
          restartPolicy: OnFailure
          containers:
          - name: test-runner
            image: log-collection-bdd:latest
            args: ["--godog.tags=@smoke"]
```

---

## See Also

- [README.md](README.md) - General documentation
- [ARCHITECTURE.md](ARCHITECTURE.md) - Architecture overview
- [VALIDATION.md](VALIDATION.md) - Validation strategy
- [QUICKSTART.md](QUICKSTART.md) - Quick start guide
