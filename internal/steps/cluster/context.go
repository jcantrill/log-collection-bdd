package cluster

import (
	"context"
	"fmt"

	"github.com/cucumber/godog"
	obs "github.com/openshift/cluster-logging-operator/api/observability/v1"
	"github.com/openshift/log-collection-bdd/internal/lib/clients"
	promv1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// Receiver is an interface for log receivers that can configure ClusterLogForwarder outputs
type Receiver interface {
	// ConfigureOutput adds an output to the ClusterLogForwarder pointing to this receiver
	ConfigureOutput(clf *obs.ClusterLogForwarder) error

	// URL returns the endpoint URL for this receiver
	URL() string

	// Delete removes the receiver resources
	Delete() error

	// Namespace returns the namespace where the receiver is deployed
	Namespace() string
}

// ClusterContext holds general cluster-level resources and state for BDD tests
type ClusterContext struct {
	K8sClient  *kubernetes.Clientset
	PromClient promv1.API
	Config     *rest.Config
	Ctx        context.Context
	Receiver   Receiver // Log receiver for tests (e.g., HTTP, Kafka, Syslog)
}

// NewClusterContext creates a new cluster context with initialized clients
// Supports both in-cluster (pod) and out-of-cluster (local with kubeconfig) execution
func NewClusterContext() (*ClusterContext, error) {
	// Create Kubernetes client - automatically detects in-cluster vs local
	k8sClient, config, err := clients.NewKubernetesClient()
	if err != nil {
		return nil, fmt.Errorf("failed to create kubernetes client: %w", err)
	}

	// Create Prometheus client (uses config for authentication)
	promClient, err := clients.NewPrometheusClient(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create prometheus client: %w", err)
	}

	return &ClusterContext{
		K8sClient:  k8sClient,
		PromClient: promClient,
		Config:     config,
		Ctx:        context.Background(),
	}, nil
}

// RegisterCommonSteps registers common step definitions that apply across all features
func (cc *ClusterContext) RegisterCommonSteps(sc *godog.ScenarioContext) {
	sc.Step(`^a running OpenShift cluster$`, cc.aRunningOpenShiftCluster)
	sc.Step(`^the cluster-logging-operator is deployed$`, cc.theClusterLoggingOperatorIsDeployed)
	sc.Step(`^Prometheus monitoring is available$`, cc.prometheusMonitoringIsAvailable)
}
