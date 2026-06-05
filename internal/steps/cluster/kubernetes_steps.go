package cluster

import (
	"fmt"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// aRunningOpenShiftCluster verifies that the cluster is accessible
func (cc *ClusterContext) aRunningOpenShiftCluster() error {
	// Verify cluster is accessible by checking nodes
	nodes, err := cc.K8sClient.CoreV1().Nodes().List(cc.Ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("failed to list nodes: %w", err)
	}
	if len(nodes.Items) == 0 {
		return fmt.Errorf("no nodes found in cluster")
	}
	return nil
}

// theClusterLoggingOperatorIsDeployed verifies that the cluster-logging-operator is deployed and ready
func (cc *ClusterContext) theClusterLoggingOperatorIsDeployed() error {
	// Check if cluster-logging-operator deployment exists and is ready
	deployment, err := cc.K8sClient.AppsV1().Deployments("openshift-logging").Get(
		cc.Ctx,
		"cluster-logging-operator",
		metav1.GetOptions{},
	)
	if err != nil {
		return fmt.Errorf("cluster-logging-operator deployment not found: %w", err)
	}

	// Verify the deployment has ready replicas
	if deployment.Status.ReadyReplicas == 0 {
		return fmt.Errorf("cluster-logging-operator deployment has no ready replicas (available: %d, ready: %d)",
			deployment.Status.AvailableReplicas, deployment.Status.ReadyReplicas)
	}

	// Verify at least one pod is running and ready
	pods, err := cc.K8sClient.CoreV1().Pods("openshift-logging").List(
		cc.Ctx,
		metav1.ListOptions{
			LabelSelector: "name=cluster-logging-operator",
		},
	)
	if err != nil {
		return fmt.Errorf("failed to list cluster-logging-operator pods: %w", err)
	}

	if len(pods.Items) == 0 {
		return fmt.Errorf("no cluster-logging-operator pods found")
	}

	// Check if at least one pod is ready
	readyPods := 0
	for _, pod := range pods.Items {
		for _, condition := range pod.Status.Conditions {
			if condition.Type == corev1.PodReady && condition.Status == corev1.ConditionTrue {
				readyPods++
				break
			}
		}
	}

	if readyPods == 0 {
		return fmt.Errorf("no cluster-logging-operator pods are ready")
	}

	return nil
}
