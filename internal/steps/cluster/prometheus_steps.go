package cluster

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/openshift/log-collection-bdd/internal/lib/clients"
)

// prometheusMonitoringIsAvailable verifies that Prometheus is accessible and responding to queries
func (cc *ClusterContext) prometheusMonitoringIsAvailable() error {
	// Check if Prometheus URL is configured
	promURL := clients.getPrometheusURL()
	if promURL == "" {
		// Running locally without PROMETHEUS_URL set - provide helpful error
		return fmt.Errorf("prometheus URL not configured: set PROMETHEUS_URL environment variable or use port-forward:\n" +
			"  oc port-forward -n openshift-monitoring svc/prometheus-k8s 9091:9091 &\n" +
			"  export PROMETHEUS_URL=http://localhost:9091")
	}

	// Verify Prometheus is responding to queries
	_, _, err := cc.PromClient.Query(cc.Ctx, "up", time.Now())
	if err != nil {
		// Provide context-aware error message
		if strings.Contains(err.Error(), "no such host") {
			if os.Getenv("KUBERNETES_SERVICE_HOST") == "" {
				// Running locally but trying to use in-cluster URL
				return fmt.Errorf("prometheus not available (running locally): %w\n"+
					"Hint: Set PROMETHEUS_URL or use port-forward:\n"+
					"  oc port-forward -n openshift-monitoring svc/prometheus-k8s 9091:9091 &\n"+
					"  export PROMETHEUS_URL=http://localhost:9091", err)
			}
			// In-cluster but service not found
			return fmt.Errorf("prometheus service not found in cluster: %w\n"+
				"Hint: Verify OpenShift monitoring is installed:\n"+
				"  oc get svc -n openshift-monitoring prometheus-k8s", err)
		}
		return fmt.Errorf("prometheus not available: %w", err)
	}
	return nil
}
