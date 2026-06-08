package metrics

import (
	"fmt"
	"time"

	"github.com/prometheus/common/model"
)

// Collector readiness metric step implementations

func (tc *MetricsContext) theLogForwarderReadyMetricWithStatusShouldEqual(status string, expectedValue int) error {
	startTime := time.Now()
	timeout := 5 * time.Minute
	deadline := startTime.Add(timeout)
	pollInterval := 15 * time.Second

	metricName := "log_forwarder_ready"
	clfName := tc.ClusterLogForwarderContext.GetCLFName()
	clfNamespace := "openshift-logging"

	fmt.Printf("🔍 Metric check started at: %s\n", startTime.Format(time.RFC3339))
	fmt.Printf("Checking metric '%s' with status='%s' for CLF %s/%s\n", metricName, status, clfNamespace, clfName)

	for time.Now().Before(deadline) {
		// Query the metric
		query := fmt.Sprintf(`%s{resource_name="%s",resource_namespace="%s",status="%s"}`,
			metricName, clfName, clfNamespace, status)

		result, _, err := tc.PromClient.Query(tc.Ctx, query, time.Now())
		if err != nil {
			fmt.Printf("  Failed to query metric: %v\n", err)
			time.Sleep(pollInterval)
			continue
		}

		// Parse the result
		vector, ok := result.(model.Vector)
		if !ok {
			fmt.Printf("  Unexpected result type: %T\n", result)
			time.Sleep(pollInterval)
			continue
		}

		if len(vector) == 0 {
			fmt.Printf("  Metric not found yet, retrying in %v...\n", pollInterval)
			time.Sleep(pollInterval)
			continue
		}

		// Get the metric value
		value := int(vector[0].Value)

		if value == expectedValue {
			fmt.Printf("✓ Metric '%s' with status='%s' equals %d\n", metricName, status, expectedValue)
			fmt.Printf("  Labels: %v\n", vector[0].Metric)

			// Store the metric for subsequent verification steps
			tc.storeMetric(metricName, status, vector[0])
			return nil
		}

		fmt.Printf("  Metric value is %d (expected %d), retrying in %v...\n", value, expectedValue, pollInterval)
		time.Sleep(pollInterval)
	}

	return fmt.Errorf("metric '%s' with status='%s' did not equal %d within timeout", metricName, status, expectedValue)
}

func (tc *MetricsContext) theLogForwarderReadyMetricShouldHaveLabelResourceNameMatchingCLF() error {
	metricName := "log_forwarder_ready"
	expectedName := tc.ClusterLogForwarderContext.GetCLFName()

	fmt.Printf("Verifying metric '%s' has label resource_name='%s'\n", metricName, expectedName)

	// Get the stored metrics for all status values
	for status, sample := range tc.getStoredMetrics(metricName) {
		actualName := string(sample.Metric["resource_name"])

		if actualName != expectedName {
			return fmt.Errorf("metric '%s' status='%s' has resource_name='%s' (expected '%s')",
				metricName, status, actualName, expectedName)
		}

		fmt.Printf("✓ Metric status='%s' has correct resource_name='%s'\n", status, actualName)
	}

	return nil
}

func (tc *MetricsContext) theLogForwarderReadyMetricShouldHaveLabelResourceNamespaceMatchingCLF() error {
	metricName := "log_forwarder_ready"
	expectedNamespace := "openshift-logging"

	fmt.Printf("Verifying metric '%s' has label resource_namespace='%s'\n", metricName, expectedNamespace)

	// Get the stored metrics for all status values
	for status, sample := range tc.getStoredMetrics(metricName) {
		actualNamespace := string(sample.Metric["resource_namespace"])

		if actualNamespace != expectedNamespace {
			return fmt.Errorf("metric '%s' status='%s' has resource_namespace='%s' (expected '%s')",
				metricName, status, actualNamespace, expectedNamespace)
		}

		fmt.Printf("✓ Metric status='%s' has correct resource_namespace='%s'\n", status, actualNamespace)
	}

	return nil
}

// Helper functions

// storeMetric stores a metric sample for later verification
func (tc *MetricsContext) storeMetric(metricName, status string, sample *model.Sample) {
	key := fmt.Sprintf("%s_%s", metricName, status)
	if tc.metricsSamples == nil {
		tc.metricsSamples = make(map[string]*model.Sample)
	}
	tc.metricsSamples[key] = sample
}

// getStoredMetrics returns all stored samples for a given metric name
func (tc *MetricsContext) getStoredMetrics(metricName string) map[string]*model.Sample {
	result := make(map[string]*model.Sample)
	prefix := metricName + "_"

	for key, sample := range tc.metricsSamples {
		if len(key) > len(prefix) && key[:len(prefix)] == prefix {
			status := key[len(prefix):]
			result[status] = sample
		}
	}

	return result
}
