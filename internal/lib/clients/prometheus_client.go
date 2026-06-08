package clients

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"os"

	promapi "github.com/prometheus/client_golang/api"
	promv1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// NewPrometheusClient creates a new Prometheus API client
// It uses the PROMETHEUS_URL environment variable if set,
// otherwise attempts to detect the appropriate Prometheus endpoint
// The config parameter is used for authentication (bearer token)
func NewPrometheusClient(config *rest.Config) (promv1.API, error) {
	promAddress := GetPrometheusURL()

	// Create HTTP client with authentication from kubeconfig
	httpClient, err := createAuthenticatedHTTPClient(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create authenticated HTTP client: %w", err)
	}

	promClient, err := promapi.NewClient(promapi.Config{
		Address:      promAddress,
		RoundTripper: httpClient.Transport,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create prometheus client: %w", err)
	}

	return promv1.NewAPI(promClient), nil
}

// createAuthenticatedHTTPClient creates an HTTP client with bearer token authentication
func createAuthenticatedHTTPClient(config *rest.Config) (*http.Client, error) {
	// Create base transport with TLS config
	baseTransport := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, // Skip TLS verification for self-signed certs
		},
	}

	// Wrap with bearer token authentication if available
	var transport http.RoundTripper = baseTransport
	if config.BearerToken != "" {
		transport = &bearerTokenRoundTripper{
			token:     config.BearerToken,
			transport: baseTransport,
		}
	}

	return &http.Client{
		Transport: transport,
	}, nil
}

// bearerTokenRoundTripper adds bearer token to requests
type bearerTokenRoundTripper struct {
	token     string
	transport http.RoundTripper
}

func (rt *bearerTokenRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	// Clone the request to avoid modifying the original
	clonedReq := req.Clone(req.Context())
	clonedReq.Header.Set("Authorization", fmt.Sprintf("Bearer %s", rt.token))
	return rt.transport.RoundTrip(clonedReq)
}

// GetPrometheusURL determines the Prometheus URL based on environment
func GetPrometheusURL() string {
	// First priority: explicit PROMETHEUS_URL environment variable
	if url := os.Getenv("PROMETHEUS_URL"); url != "" {
		return url
	}

	// Second priority: check if we're in-cluster by looking for Kubernetes service host
	if os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
		// We're running in a pod, use in-cluster service DNS
		return "https://prometheus-k8s.openshift-monitoring.svc:9091"
	}

	// Third priority: running locally, try to discover the Prometheus route
	if url := discoverPrometheusRoute(); url != "" {
		return url
	}

	// Fourth priority: return empty (Prometheus check will provide helpful error)
	return ""
}

// discoverPrometheusRoute attempts to find the Prometheus route when running locally
func discoverPrometheusRoute() string {
	// Create a Kubernetes client to query routes
	client, config, err := NewKubernetesClient()
	if err != nil {
		return ""
	}

	// Try to get the Prometheus route from openshift-monitoring namespace
	return getPrometheusRouteURL(client, config)
}

// getPrometheusRouteURL queries the OpenShift route for Prometheus
func getPrometheusRouteURL(client *kubernetes.Clientset, config interface{}) string {
	// Try to query for a route named "prometheus-k8s" in openshift-monitoring
	// Use REST client to query routes (OpenShift-specific resource)
	ctx := context.Background()

	// Try to get the route using RESTClient
	// Routes are at route.openshift.io/v1
	restClient := client.CoreV1().RESTClient()

	// Construct the URL for querying routes
	// GET /apis/route.openshift.io/v1/namespaces/openshift-monitoring/routes/prometheus-k8s
	result := restClient.Get().
		AbsPath("/apis/route.openshift.io/v1/namespaces/openshift-monitoring/routes/prometheus-k8s").
		Do(ctx)

	if result.Error() != nil {
		// Route doesn't exist or can't be queried (might not be OpenShift)
		return ""
	}

	// Get raw bytes
	rawBytes, err := result.Raw()
	if err != nil {
		return ""
	}

	// Parse the route object to get the host
	var route map[string]interface{}
	if err := json.Unmarshal(rawBytes, &route); err != nil {
		return ""
	}

	// Extract spec.host from the route
	if spec, ok := route["spec"].(map[string]interface{}); ok {
		if host, ok := spec["host"].(string); ok && host != "" {
			// Determine if TLS is configured
			if _, hasTLS := spec["tls"]; hasTLS {
				return fmt.Sprintf("https://%s", host)
			}
			return fmt.Sprintf("http://%s", host)
		}
	}

	return ""
}
