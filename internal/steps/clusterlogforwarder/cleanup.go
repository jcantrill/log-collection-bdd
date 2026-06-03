package clusterlogforwarder

import (
	"fmt"
	"os"
	"strings"

	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// shouldSkipCleanup checks if cleanup should be skipped based on environment variables
// Set SKIP_CLEANUP=true or SKIP_CLEANUP=1 to skip cleanup
func shouldSkipCleanup() bool {
	skip := os.Getenv("SKIP_CLEANUP")
	if skip == "" {
		return false
	}

	skip = strings.ToLower(strings.TrimSpace(skip))
	return skip == "true" || skip == "1" || skip == "yes"
}

// CleanupScenario cleans up all resources created during a scenario
func (cc *ClusterLogForwarderContext) CleanupScenario() error {
	if shouldSkipCleanup() {
		fmt.Println("Skipping cleanup (SKIP_CLEANUP is set)")
		return nil
	}

	var cleanupErrors []error

	// 1. Delete ClusterLogForwarder
	if err := cc.deleteClusterLogForwarder(); err != nil {
		cleanupErrors = append(cleanupErrors, fmt.Errorf("failed to delete ClusterLogForwarder: %w", err))
	}

	// 2. Delete ServiceAccount and ClusterRoleBindings
	if err := cc.cleanupServiceAccount(); err != nil {
		cleanupErrors = append(cleanupErrors, fmt.Errorf("failed to cleanup ServiceAccount: %w", err))
	}

	// 3. Delete receiver
	if err := cc.cleanupReceiver(); err != nil {
		cleanupErrors = append(cleanupErrors, fmt.Errorf("failed to cleanup receiver: %w", err))
	}

	// 4. Clean up workloads (log generators, test applications)
	if err := cc.workloadContext.CleanupWorkloads(); err != nil {
		cleanupErrors = append(cleanupErrors, fmt.Errorf("failed to cleanup workloads: %w", err))
	}

	// Return combined errors if any occurred
	if len(cleanupErrors) > 0 {
		return fmt.Errorf("cleanup encountered %d error(s): %v", len(cleanupErrors), cleanupErrors)
	}

	return nil
}

// cleanupReceiver deletes the receiver and its namespace if it was created
func (cc *ClusterLogForwarderContext) cleanupReceiver() error {
	if cc.Receiver == nil {
		// No receiver was created in this scenario
		return nil
	}

	// Get the namespace before deleting the receiver
	receiverNamespace := cc.Receiver.Namespace()

	// Delete the receiver resources
	err := cc.Receiver.Delete()
	if err != nil {
		return fmt.Errorf("failed to delete receiver: %w", err)
	}

	// Delete the namespace if it has the BDD test label
	if receiverNamespace != "" {
		ns, err := cc.K8sClient.CoreV1().Namespaces().Get(cc.Ctx, receiverNamespace, metav1.GetOptions{})
		if err == nil && ns.Labels["managed"] == "bdd-tests" {
			fmt.Printf("  Deleting receiver namespace %s\n", receiverNamespace)
			err := cc.K8sClient.CoreV1().Namespaces().Delete(cc.Ctx, receiverNamespace, metav1.DeleteOptions{})
			if err != nil && !errors.IsNotFound(err) {
				return fmt.Errorf("failed to delete receiver namespace %s: %w", receiverNamespace, err)
			}
		}
	}

	// Clear the reference
	cc.Receiver = nil

	return nil
}

// deleteClusterLogForwarder deletes the ClusterLogForwarder if it was created
func (cc *ClusterLogForwarderContext) deleteClusterLogForwarder() error {
	if cc.clf == nil {
		// No CLF was created in this scenario
		return nil
	}

	// Use RESTClient to delete the resource
	restClient := cc.K8sClient.CoreV1().RESTClient()

	result := restClient.Delete().
		AbsPath("/apis/observability.openshift.io/v1/namespaces/" + defaultNamespace + "/clusterlogforwarders/" + cc.clfName).
		Do(cc.Ctx)

	err := result.Error()
	if err != nil && !errors.IsNotFound(err) {
		return fmt.Errorf("failed to delete ClusterLogForwarder %s/%s: %w", defaultNamespace, cc.clfName, err)
	}

	// Clear the reference
	cc.clf = nil

	return nil
}

// CleanupAll performs a comprehensive cleanup of all BDD test resources
// This can be used for feature-level cleanup or manual cleanup
func (cc *ClusterLogForwarderContext) CleanupAll() error {
	var cleanupErrors []error

	// Delete all ClusterLogForwarders with BDD labels
	if err := cc.deleteAllTestClusterLogForwarders(); err != nil {
		cleanupErrors = append(cleanupErrors, err)
	}

	// Delete all ServiceAccounts with BDD labels
	if err := cc.deleteAllTestServiceAccounts(); err != nil {
		cleanupErrors = append(cleanupErrors, err)
	}

	// Delete all ClusterRoleBindings with BDD labels
	if err := cc.deleteAllTestClusterRoleBindings(); err != nil {
		cleanupErrors = append(cleanupErrors, err)
	}

	if len(cleanupErrors) > 0 {
		return fmt.Errorf("comprehensive cleanup encountered %d error(s): %v", len(cleanupErrors), cleanupErrors)
	}

	return nil
}

// deleteAllTestClusterLogForwarders deletes all CLFs with BDD test labels
func (cc *ClusterLogForwarderContext) deleteAllTestClusterLogForwarders() error {
	// Use RESTClient to list CLFs with label selector
	restClient := cc.K8sClient.CoreV1().RESTClient()

	result := restClient.Delete().
		AbsPath("/apis/observability.openshift.io/v1/namespaces/"+defaultNamespace+"/clusterlogforwarders").
		Param("labelSelector", "managed=bdd-tests").
		Do(cc.Ctx)

	err := result.Error()
	if err != nil && !errors.IsNotFound(err) {
		return fmt.Errorf("failed to delete test ClusterLogForwarders: %w", err)
	}

	return nil
}

// deleteAllTestServiceAccounts deletes all ServiceAccounts with BDD test labels
func (cc *ClusterLogForwarderContext) deleteAllTestServiceAccounts() error {
	err := cc.K8sClient.CoreV1().ServiceAccounts(defaultNamespace).DeleteCollection(
		cc.Ctx,
		metav1.DeleteOptions{},
		metav1.ListOptions{
			LabelSelector: "managed=bdd-tests",
		},
	)

	if err != nil && !errors.IsNotFound(err) {
		return fmt.Errorf("failed to delete test ServiceAccounts: %w", err)
	}

	return nil
}

// deleteAllTestClusterRoleBindings deletes all ClusterRoleBindings with BDD test labels
func (cc *ClusterLogForwarderContext) deleteAllTestClusterRoleBindings() error {
	err := cc.K8sClient.RbacV1().ClusterRoleBindings().DeleteCollection(
		cc.Ctx,
		metav1.DeleteOptions{},
		metav1.ListOptions{
			LabelSelector: "managed=bdd-tests",
		},
	)

	if err != nil && !errors.IsNotFound(err) {
		return fmt.Errorf("failed to delete test ClusterRoleBindings: %w", err)
	}

	return nil
}
