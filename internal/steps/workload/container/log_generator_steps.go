package container

import (
	"context"
	"fmt"
	"math/rand"
	"time"

	"github.com/openshift/log-collection-bdd/internal/steps/cluster"
	apps "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
)

const (
	LogGeneratorNamePrefix = "log-generator"
	LogGeneratorImage      = "quay.io/openshift-logging/cluster-logging-load-client:latest"
	LogGeneratorPort       = 8081
)

// generateUniqueLogGeneratorName generates a unique name for the log generator to avoid conflicts
func generateUniqueLogGeneratorName() string {
	randomSuffix := rand.Intn(100000)
	return fmt.Sprintf("%s-%d", LogGeneratorNamePrefix, randomSuffix)
}

// LogGenerator represents a log generator deployment
type LogGenerator struct {
	Deployment *apps.Deployment
	cc         *cluster.ClusterContext
}

// LogGeneratorConfig holds configuration for deploying a log generator
type LogGeneratorConfig struct {
	Name          string // Deployment name
	Namespace     string
	LogsPerSecond int    // Rate of log generation
	PayloadSize   int    // Size of each log message in bytes
	LogType       string // Type of logs: synthetic, application, etc.
	Replicas      int32  // Number of replicas
}

// DefaultLogGeneratorConfig returns a default log generator configuration with a unique name
func DefaultLogGeneratorConfig(namespace string) *LogGeneratorConfig {
	return &LogGeneratorConfig{
		Name:          generateUniqueLogGeneratorName(),
		Namespace:     namespace,
		LogsPerSecond: 1,
		PayloadSize:   512,
		LogType:       "synthetic",
		Replicas:      1,
	}
}

// DeployLogGenerator deploys a log generator with the specified configuration
func DeployLogGenerator(cc *cluster.ClusterContext, config *LogGeneratorConfig) (*LogGenerator, error) {
	generator := &LogGenerator{
		cc: cc,
	}

	// Create Deployment
	deployment, err := generator.createDeployment(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create Deployment: %w", err)
	}
	generator.Deployment = deployment

	// Wait for deployment to be ready
	if err := generator.waitForReady(config.Namespace, 2*time.Minute); err != nil {
		return nil, fmt.Errorf("deployment not ready: %w", err)
	}

	return generator, nil
}

// createDeployment creates a Deployment for the log generator
func (g *LogGenerator) createDeployment(config *LogGeneratorConfig) (*apps.Deployment, error) {
	deployment := &apps.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      config.Name,
			Namespace: config.Namespace,
			Labels: map[string]string{
				"app":       "log-generator",
				"managed":   "bdd-tests",
				"component": "log-generator",
			},
		},
		Spec: apps.DeploymentSpec{
			Replicas: &config.Replicas,
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					"app":       "log-generator",
					"component": "log-generator",
				},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"app":       "log-generator",
						"component": "log-generator",
					},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:  "log-generator",
							Image: LogGeneratorImage,
							Env: []corev1.EnvVar{
								{
									Name:  "LOGS_PER_SECOND",
									Value: fmt.Sprintf("%d", config.LogsPerSecond),
								},
								{
									Name:  "PAYLOAD_SIZE",
									Value: fmt.Sprintf("%d", config.PayloadSize),
								},
							},
							Args: []string{
								"--logs-per-second=$(LOGS_PER_SECOND)",
								"--synthetic-payload-size=$(PAYLOAD_SIZE)",
								fmt.Sprintf("--log-type=%s", config.LogType),
							},
							ImagePullPolicy: corev1.PullAlways,
							Ports: []corev1.ContainerPort{
								{
									Name:          "metrics",
									ContainerPort: LogGeneratorPort,
									Protocol:      corev1.ProtocolTCP,
								},
							},
						},
					},
				},
			},
		},
	}

	created, err := g.cc.K8sClient.AppsV1().Deployments(config.Namespace).Create(g.cc.Ctx, deployment, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}

	return created, nil
}

// waitForReady waits for the deployment to be ready
func (g *LogGenerator) waitForReady(namespace string, timeout time.Duration) error {
	return wait.PollUntilContextTimeout(g.cc.Ctx, 5*time.Second, timeout, true, func(ctx context.Context) (bool, error) {
		deployment, err := g.cc.K8sClient.AppsV1().Deployments(namespace).Get(ctx, g.Deployment.Name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}

		// Check if deployment has desired replicas ready
		if deployment.Status.ReadyReplicas == *deployment.Spec.Replicas {
			return true, nil
		}

		return false, nil
	})
}

// Delete removes the log generator deployment
func (g *LogGenerator) Delete() error {
	if g.Deployment == nil {
		return nil
	}

	fmt.Printf("Cleaning up log generator %s/%s\n", g.Deployment.Namespace, g.Deployment.Name)

	var zeroGrace int64 = 0
	err := g.cc.K8sClient.AppsV1().Deployments(g.Deployment.Namespace).Delete(g.cc.Ctx, g.Deployment.Name, metav1.DeleteOptions{
		GracePeriodSeconds: &zeroGrace,
	})
	if err != nil && !errors.IsNotFound(err) {
		return fmt.Errorf("failed to delete Deployment: %w", err)
	}

	fmt.Printf("  Log generator %s/%s cleanup complete\n", g.Deployment.Namespace, g.Deployment.Name)
	return nil
}

// VerifyRunning checks that the log generator deployment is running with ready replicas
func (g *LogGenerator) VerifyRunning() error {
	if g.Deployment == nil {
		return fmt.Errorf("log generator deployment is nil")
	}

	deployment, err := g.cc.K8sClient.AppsV1().Deployments(g.Deployment.Namespace).Get(
		g.cc.Ctx, g.Deployment.Name, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("failed to get deployment: %w", err)
	}

	if deployment.Status.ReadyReplicas == 0 {
		return fmt.Errorf("deployment has 0 ready replicas (desired: %d, available: %d)",
			*deployment.Spec.Replicas, deployment.Status.AvailableReplicas)
	}

	if deployment.Status.ReadyReplicas < *deployment.Spec.Replicas {
		return fmt.Errorf("deployment not fully ready (ready: %d, desired: %d)",
			deployment.Status.ReadyReplicas, *deployment.Spec.Replicas)
	}

	return nil
}

// GetPodName returns the name of a generator pod
func (g *LogGenerator) GetPodName() (string, error) {
	pods, err := g.cc.K8sClient.CoreV1().Pods(g.Deployment.Namespace).List(g.cc.Ctx, metav1.ListOptions{
		LabelSelector: "app=log-generator,component=log-generator",
	})
	if err != nil {
		return "", err
	}

	if len(pods.Items) == 0 {
		return "", fmt.Errorf("no pods found for log generator")
	}

	return pods.Items[0].Name, nil
}

// UpdateConfig updates the log generator configuration
func (g *LogGenerator) UpdateConfig(config *LogGeneratorConfig) error {
	deployment, err := g.cc.K8sClient.AppsV1().Deployments(g.Deployment.Namespace).Get(g.cc.Ctx, g.Deployment.Name, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("failed to get deployment: %w", err)
	}

	// Update environment variables
	for i := range deployment.Spec.Template.Spec.Containers {
		if deployment.Spec.Template.Spec.Containers[i].Name == "log-generator" {
			for j := range deployment.Spec.Template.Spec.Containers[i].Env {
				switch deployment.Spec.Template.Spec.Containers[i].Env[j].Name {
				case "LOGS_PER_SECOND":
					deployment.Spec.Template.Spec.Containers[i].Env[j].Value = fmt.Sprintf("%d", config.LogsPerSecond)
				case "PAYLOAD_SIZE":
					deployment.Spec.Template.Spec.Containers[i].Env[j].Value = fmt.Sprintf("%d", config.PayloadSize)
				}
			}

			// Update args with log type
			deployment.Spec.Template.Spec.Containers[i].Args = []string{
				"--logs-per-second=$(LOGS_PER_SECOND)",
				"--synthetic-payload-size=$(PAYLOAD_SIZE)",
				fmt.Sprintf("--log-type=%s", config.LogType),
			}
		}
	}

	// Update replicas
	deployment.Spec.Replicas = &config.Replicas

	// Apply the update
	updated, err := g.cc.K8sClient.AppsV1().Deployments(g.Deployment.Namespace).Update(g.cc.Ctx, deployment, metav1.UpdateOptions{})
	if err != nil {
		return fmt.Errorf("failed to update deployment: %w", err)
	}

	g.Deployment = updated

	// Wait for the update to rollout
	return g.waitForReady(g.Deployment.Namespace, 2*time.Minute)
}

// Step definitions for log generator

// DeployApplicationLogGenerator deploys a log generator that produces application logs
func DeployApplicationLogGenerator(cc *cluster.ClusterContext, namespace string, logsPerSecond, payloadSize int) (*LogGenerator, error) {
	config := &LogGeneratorConfig{
		Name:          generateUniqueLogGeneratorName(),
		Namespace:     namespace,
		LogsPerSecond: logsPerSecond,
		PayloadSize:   payloadSize,
		LogType:       "synthetic",
		Replicas:      1,
	}

	return DeployLogGenerator(cc, config)
}

// DeployLogGeneratorWithOversizedLogs deploys a log generator that produces logs exceeding a given size
func DeployLogGeneratorWithOversizedLogs(cc *cluster.ClusterContext, namespace string, maxSize int) (*LogGenerator, error) {
	// Generate logs that exceed maxSize by 50%
	oversizedPayload := maxSize + (maxSize / 2)

	config := &LogGeneratorConfig{
		Name:          generateUniqueLogGeneratorName(),
		Namespace:     namespace,
		LogsPerSecond: 10,
		PayloadSize:   oversizedPayload,
		LogType:       "synthetic",
		Replicas:      1,
	}

	return DeployLogGenerator(cc, config)
}

// DeployNormalSizedLogGenerator deploys a log generator that produces normal-sized logs
func DeployNormalSizedLogGenerator(cc *cluster.ClusterContext, namespace string) (*LogGenerator, error) {
	config := DefaultLogGeneratorConfig(namespace)
	return DeployLogGenerator(cc, config)
}

// DeployNamedLogGenerator deploys a log generator with a specific name in a specific namespace
func DeployNamedLogGenerator(cc *cluster.ClusterContext, name, namespace string) (*LogGenerator, error) {
	config := DefaultLogGeneratorConfig(namespace)
	config.Name = name
	return DeployLogGenerator(cc, config)
}
