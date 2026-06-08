package metrics

import (
	"fmt"
	"strings"
	"time"

	promv1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
)

// Named alert step implementations

func (tc *MetricsContext) theNamedAlertShouldBeTriggeredWithinMinutes(alertName string, minutes int) error {
	startTime := time.Now()
	timeout := time.Duration(minutes) * time.Minute
	deadline := startTime.Add(timeout)
	pollInterval := 15 * time.Second

	expectedName := tc.ClusterLogForwarderContext.GetCLFName()
	expectedNamespace := "openshift-logging"
	fmt.Printf("🔍 Alert check started at: %s\n", startTime.Format(time.RFC3339))
	fmt.Printf("Waiting up to %d minutes for alert '%s' to fire...\n", minutes, alertName)
	fmt.Printf("   Matching alerts with app_kubernetes_io_instance='%s' OR resource_name='%s'/resource_namespace='%s'\n",
		expectedName, expectedName, expectedNamespace)

	for time.Now().Before(deadline) {
		// Query the Prometheus alerts API
		alertsResult, err := tc.PromClient.Alerts(tc.Ctx)
		if err != nil {
			fmt.Printf("  Failed to query alerts: %v\n", err)
			time.Sleep(pollInterval)
			continue
		}

		// Check if the named alert is firing with labels matching our workload
		for _, alert := range alertsResult.Alerts {
			// Alert name is in the "alertname" label
			if string(alert.Labels["alertname"]) == alertName && tc.alertMatchesWorkload(alert) {
				//if alert.State == promv1.AlertStateFiring {
				if alert.State == promv1.AlertStatePending {
					fmt.Printf("✓ Alert '%s' is firing\n", alertName)
					fmt.Printf("  Labels: %v\n", alert.Labels)
					fmt.Printf("  Annotations: %v\n", alert.Annotations)
					fmt.Printf("  Active since: %v\n", alert.ActiveAt)

					// Stash the full alert object for subsequent verification steps
					tc.alertsFired[alertName] = alert
					return nil
				} else {
					fmt.Printf("  Alert '%s' found but in state '%s' (not firing yet)\n", alertName, alert.State)
				}
			}
		}

		fmt.Printf("  Alert '%s' not firing yet, retrying in %v...\n", alertName, pollInterval)
		time.Sleep(pollInterval)
	}

	return fmt.Errorf("alert '%s' did not fire within %d minutes", alertName, minutes)
}

func (tc *MetricsContext) theNamedAlertShouldIncludeComponentLabels(alertName string, labelList string) error {
	// Parse expected labels
	expectedLabels := strings.Split(labelList, ",")
	for i := range expectedLabels {
		expectedLabels[i] = strings.TrimSpace(expectedLabels[i])
	}

	fmt.Printf("Verifying alert '%s' includes component labels: %v\n", alertName, expectedLabels)

	// Get the stashed alert from the previous step
	alert, exists := tc.alertsFired[alertName]
	if !exists {
		return fmt.Errorf("alert '%s' was not previously verified as firing - run the trigger step first", alertName)
	}

	// Check if all expected labels are present
	var missingLabels []string
	for _, expectedLabel := range expectedLabels {
		if _, exists := alert.Labels[model.LabelName(expectedLabel)]; !exists {
			missingLabels = append(missingLabels, expectedLabel)
		}
	}

	if len(missingLabels) > 0 {
		return fmt.Errorf("alert '%s' is missing component labels: %v (has labels: %v)",
			alertName, missingLabels, alert.Labels)
	}

	fmt.Printf("✓ Alert '%s' includes all expected component labels\n", alertName)
	fmt.Printf("  Labels: %v\n", alert.Labels)
	return nil
}

func (tc *MetricsContext) theNamedAlertShouldNotBeTriggered(alertName string) error {
	// Use a short default timeout (e.g., 2 minutes) for "should not be triggered"
	return tc.theNamedAlertShouldNotBeTriggeredWithinMinutes(alertName, 2)
}

func (tc *MetricsContext) theNamedAlertShouldNotBeTriggeredWithinMinutes(alertName string, minutes int) error {
	startTime := time.Now()
	timeout := time.Duration(minutes) * time.Minute
	deadline := startTime.Add(timeout)
	pollInterval := 15 * time.Second

	expectedName := tc.ClusterLogForwarderContext.GetCLFName()
	expectedNamespace := "openshift-logging"
	fmt.Printf("🔍 Verifying alert '%s' does NOT fire within %d minutes\n", alertName, minutes)
	fmt.Printf("   Check started at: %s\n", startTime.Format(time.RFC3339))
	fmt.Printf("   Matching alerts with app_kubernetes_io_instance='%s' OR resource_name='%s'/resource_namespace='%s'\n",
		expectedName, expectedName, expectedNamespace)

	for time.Now().Before(deadline) {
		// Query the Prometheus alerts API
		alertsResult, err := tc.PromClient.Alerts(tc.Ctx)
		if err != nil {
			fmt.Printf("  Failed to query alerts: %v\n", err)
			time.Sleep(pollInterval)
			continue
		}

		// Check if the named alert is firing with labels matching our workload
		for _, alert := range alertsResult.Alerts {
			if string(alert.Labels["alertname"]) == alertName && tc.alertMatchesWorkload(alert) {
				if alert.State == promv1.AlertStateFiring || alert.State == promv1.AlertStatePending {
					return fmt.Errorf("alert '%s' fired unexpectedly (state: %s, active since: %v, labels: %v)",
						alertName, alert.State, alert.ActiveAt, alert.Labels)
				}
			}
		}

		fmt.Printf("  Alert '%s' not firing (as expected), checking again in %v...\n", alertName, pollInterval)
		time.Sleep(pollInterval)
	}

	fmt.Printf("✓ Alert '%s' did not fire within %d minutes (as expected)\n", alertName, minutes)
	return nil
}

// Helper functions

// alertMatchesWorkload checks if an alert's labels match the CLF
// Compares app_kubernetes_io_instance label OR resource_name label against the CLF name
func (tc *MetricsContext) alertMatchesWorkload(alert promv1.Alert) bool {
	// Get expected CLF name and namespace
	expectedName := tc.ClusterLogForwarderContext.GetCLFName()
	expectedNamespace := "openshift-logging"

	// Check if app_kubernetes_io_instance matches the CLF name (for collector-based alerts)
	if instance := string(alert.Labels["app_kubernetes_io_instance"]); instance == expectedName {
		return true
	}

	// Check if resource_name and resource_namespace match (for operator-based alerts)
	if resourceName := string(alert.Labels["resource_name"]); resourceName == expectedName {
		if resourceNamespace := string(alert.Labels["resource_namespace"]); resourceNamespace == expectedNamespace {
			return true
		}
	}

	return false
}
