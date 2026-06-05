package receivers

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	obs "github.com/openshift/cluster-logging-operator/api/observability/v1"
	"github.com/openshift/log-collection-bdd/internal/steps/cluster"
	apps "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/wait"
)

const (
	HttpReceiverPort = 8090

	// Vector configuration for HTTPS receiver with TLS
	vectorHttpConf = `[sources.my_source]
type = "http_server"
address = "0.0.0.0:8090"
decoding.codec = "json"
framing.method = "newline_delimited"

[sources.my_source.tls]
enabled = true
crt_file = "/etc/vector/tls/tls.crt"
key_file = "/etc/vector/tls/tls.key"

[transforms.route_logs]
type = "route"
inputs = ["my_source"]
route.audit = '.log_type == "audit"'
route.container = 'exists(.kubernetes)'
route.journal = '!exists(.kubernetes)'

[sinks.container]
inputs = ["route_logs.container"]
type = "file"
path = "/tmp/container/{{kubernetes.namespace_name}}_{{kubernetes.pod_name}}_{{kubernetes.container_name}}.json"

[sinks.container.encoding]
codec = "json"

[sinks.out_journal]
inputs = ["route_logs.journal"]
type = "file"
path = "/tmp/journal/journal.json"

[sinks.out_journal.encoding]
codec = "json"

[sinks.out_audit]
inputs = ["route_logs.audit"]
type = "file"
path = "/tmp/audit/audit.json"

[sinks.out_audit.encoding]
codec = "json"
`

	vectorConfigFile = "vector.toml"
)

// HttpReceiver represents an HTTPS receiver for collecting logs
type HttpReceiver struct {
	Name       string // Unique name for this receiver
	Deployment *apps.Deployment
	Service    *corev1.Service
	ConfigMap  *corev1.ConfigMap
	Secret     *corev1.Secret // TLS certificate
	cc         *cluster.ClusterContext
}

// DeployHttpReceiver deploys an HTTPS receiver in the specified namespace with a unique name
func DeployHttpReceiver(cc *cluster.ClusterContext, namespace, uniqueName string) (*HttpReceiver, error) {
	receiver := &HttpReceiver{
		Name: uniqueName,
		cc:   cc,
	}

	// Create TLS secret with generated certificate
	secret, err := receiver.createTLSSecret(namespace)
	if err != nil {
		return nil, fmt.Errorf("failed to create TLS secret: %w", err)
	}
	receiver.Secret = secret

	// Create ConfigMap with vector configuration
	configMap, err := receiver.createConfigMap(namespace)
	if err != nil {
		return nil, fmt.Errorf("failed to create ConfigMap: %w", err)
	}
	receiver.ConfigMap = configMap

	// Create Deployment
	deployment, err := receiver.createDeployment(namespace)
	if err != nil {
		return nil, fmt.Errorf("failed to create Deployment: %w", err)
	}
	receiver.Deployment = deployment

	// Create Service
	service, err := receiver.createService(namespace)
	if err != nil {
		return nil, fmt.Errorf("failed to create Service: %w", err)
	}
	receiver.Service = service

	// Wait for deployment to be ready
	if err := receiver.waitForReady(namespace, 2*time.Minute); err != nil {
		return nil, fmt.Errorf("deployment not ready: %w", err)
	}

	return receiver, nil
}

// createTLSSecret creates a Secret with generated self-signed TLS certificate
func (r *HttpReceiver) createTLSSecret(namespace string) (*corev1.Secret, error) {
	// Generate self-signed certificate for this receiver
	certPEM, keyPEM, err := generateSelfSignedCertificate(r.Name, namespace)
	if err != nil {
		return nil, fmt.Errorf("failed to generate self-signed certificate: %w", err)
	}

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      r.Name + "-tls",
			Namespace: namespace,
			Labels: map[string]string{
				"app":       "log-collection-bdd",
				"managed":   "bdd-tests",
				"component": "http-receiver",
			},
		},
		Type: corev1.SecretTypeTLS,
		Data: map[string][]byte{
			"tls.crt": certPEM,
			"tls.key": keyPEM,
		},
	}

	created, err := r.cc.K8sClient.CoreV1().Secrets(namespace).Create(r.cc.Ctx, secret, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}

	fmt.Printf("  Created TLS secret with generated certificate for %s.%s.svc.cluster.local\n", r.Name, namespace)
	return created, nil
}

// createConfigMap creates a ConfigMap with vector configuration
func (r *HttpReceiver) createConfigMap(namespace string) (*corev1.ConfigMap, error) {
	configMap := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      r.Name,
			Namespace: namespace,
			Labels: map[string]string{
				"app":       "log-collection-bdd",
				"managed":   "bdd-tests",
				"component": "http-receiver",
			},
		},
		Data: map[string]string{
			vectorConfigFile: vectorHttpConf,
		},
	}

	created, err := r.cc.K8sClient.CoreV1().ConfigMaps(namespace).Create(r.cc.Ctx, configMap, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}

	return created, nil
}

// createDeployment creates a Deployment for the HTTP receiver
func (r *HttpReceiver) createDeployment(namespace string) (*apps.Deployment, error) {
	replicas := int32(1)

	deployment := &apps.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      r.Name,
			Namespace: namespace,
			Labels: map[string]string{
				"app":       "log-collection-bdd",
				"managed":   "bdd-tests",
				"component": "http-receiver",
			},
		},
		Spec: apps.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					"app":       r.Name,
					"component": "http-receiver",
				},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"app":                r.Name,
						"component":          "http-receiver",
						"vector.dev/exclude": "true", // Don't collect logs from the receiver itself
					},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:  r.Name,
							Image: "quay.io/openshift-logging/vector:latest",
							Ports: []corev1.ContainerPort{
								{
									Name:          "https",
									ContainerPort: HttpReceiverPort,
									Protocol:      corev1.ProtocolTCP,
								},
							},
							Command: []string{"/usr/bin/vector"},
							Args: []string{
								"--config", "/etc/vector/" + vectorConfigFile,
							},
							ImagePullPolicy: corev1.PullIfNotPresent,
							SecurityContext: &corev1.SecurityContext{
								AllowPrivilegeEscalation: boolPtr(false),
								Capabilities: &corev1.Capabilities{
									Drop: []corev1.Capability{"ALL"},
								},
								RunAsNonRoot: boolPtr(true),
								SeccompProfile: &corev1.SeccompProfile{
									Type: corev1.SeccompProfileTypeRuntimeDefault,
								},
							},
							VolumeMounts: []corev1.VolumeMount{
								{
									Name:      "config",
									ReadOnly:  true,
									MountPath: "/etc/vector",
								},
								{
									Name:      "tls",
									ReadOnly:  true,
									MountPath: "/etc/vector/tls",
								},
							},
							ReadinessProbe: &corev1.Probe{
								ProbeHandler: corev1.ProbeHandler{
									TCPSocket: &corev1.TCPSocketAction{
										Port: intstr.FromInt(HttpReceiverPort),
									},
								},
								InitialDelaySeconds: 5,
								PeriodSeconds:       10,
							},
							LivenessProbe: &corev1.Probe{
								ProbeHandler: corev1.ProbeHandler{
									TCPSocket: &corev1.TCPSocketAction{
										Port: intstr.FromInt(HttpReceiverPort),
									},
								},
								InitialDelaySeconds: 15,
								PeriodSeconds:       20,
							},
						},
					},
					Volumes: []corev1.Volume{
						{
							Name: "config",
							VolumeSource: corev1.VolumeSource{
								ConfigMap: &corev1.ConfigMapVolumeSource{
									LocalObjectReference: corev1.LocalObjectReference{
										Name: r.Name,
									},
								},
							},
						},
						{
							Name: "tls",
							VolumeSource: corev1.VolumeSource{
								Secret: &corev1.SecretVolumeSource{
									SecretName: r.Name + "-tls",
								},
							},
						},
					},
				},
			},
		},
	}

	created, err := r.cc.K8sClient.AppsV1().Deployments(namespace).Create(r.cc.Ctx, deployment, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}

	return created, nil
}

// createService creates a Service for the HTTP receiver
func (r *HttpReceiver) createService(namespace string) (*corev1.Service, error) {
	service := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      r.Name,
			Namespace: namespace,
			Labels: map[string]string{
				"app":       "log-collection-bdd",
				"managed":   "bdd-tests",
				"component": "http-receiver",
			},
		},
		Spec: corev1.ServiceSpec{
			Selector: map[string]string{
				"app":       r.Name,
				"component": "http-receiver",
			},
			Ports: []corev1.ServicePort{
				{
					Name:       "https",
					Protocol:   corev1.ProtocolTCP,
					Port:       HttpReceiverPort,
					TargetPort: intstr.FromInt(HttpReceiverPort),
				},
			},
			Type: corev1.ServiceTypeClusterIP,
		},
	}

	created, err := r.cc.K8sClient.CoreV1().Services(namespace).Create(r.cc.Ctx, service, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}

	return created, nil
}

// waitForReady waits for the deployment to be ready
func (r *HttpReceiver) waitForReady(namespace string, timeout time.Duration) error {
	return wait.PollUntilContextTimeout(r.cc.Ctx, 5*time.Second, timeout, true, func(ctx context.Context) (bool, error) {
		deployment, err := r.cc.K8sClient.AppsV1().Deployments(namespace).Get(ctx, r.Name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}

		// Check if deployment has desired replicas ready
		if deployment.Status.ReadyReplicas == *deployment.Spec.Replicas {
			return true, nil
		}

		// Check for pod failures to provide early feedback
		pods, err := r.cc.K8sClient.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{
			LabelSelector: "app=" + r.Name + ",component=http-receiver",
		})
		if err != nil {
			// Don't fail on pod list error, just continue polling
			return false, nil
		}

		// Check pod statuses for crash/error conditions
		for _, pod := range pods.Items {
			for _, containerStatus := range pod.Status.ContainerStatuses {
				// Check for CrashLoopBackOff or container errors
				if containerStatus.State.Waiting != nil {
					reason := containerStatus.State.Waiting.Reason
					if reason == "CrashLoopBackOff" || reason == "ImagePullBackOff" || reason == "ErrImagePull" {
						// Get pod logs for debugging
						logs := r.getPodLogs(ctx, namespace, pod.Name, containerStatus.Name)
						return false, fmt.Errorf("pod %s container %s in %s state: %s\nRecent logs:\n%s",
							pod.Name, containerStatus.Name, reason, containerStatus.State.Waiting.Message, logs)
					}
				}

				// Check for terminated containers with error
				if containerStatus.State.Terminated != nil && containerStatus.State.Terminated.ExitCode != 0 {
					logs := r.getPodLogs(ctx, namespace, pod.Name, containerStatus.Name)
					return false, fmt.Errorf("pod %s container %s terminated with exit code %d: %s\nRecent logs:\n%s",
						pod.Name, containerStatus.Name, containerStatus.State.Terminated.ExitCode,
						containerStatus.State.Terminated.Reason, logs)
				}

				// Check restart count for potential issues
				if containerStatus.RestartCount > 3 {
					logs := r.getPodLogs(ctx, namespace, pod.Name, containerStatus.Name)
					return false, fmt.Errorf("pod %s container %s has restarted %d times, likely failing\nRecent logs:\n%s",
						pod.Name, containerStatus.Name, containerStatus.RestartCount, logs)
				}
			}
		}

		return false, nil
	})
}

// getPodLogs retrieves the last 50 lines of logs from a pod container
func (r *HttpReceiver) getPodLogs(ctx context.Context, namespace, podName, containerName string) string {
	tailLines := int64(50)
	logOptions := &corev1.PodLogOptions{
		Container: containerName,
		TailLines: &tailLines,
	}

	req := r.cc.K8sClient.CoreV1().Pods(namespace).GetLogs(podName, logOptions)
	logs, err := req.Stream(ctx)
	if err != nil {
		return fmt.Sprintf("(failed to get logs: %v)", err)
	}
	defer logs.Close()

	var buf strings.Builder
	if _, err := io.Copy(&buf, logs); err != nil {
		return fmt.Sprintf("(failed to read logs: %v)", err)
	}

	return buf.String()
}

// ClusterLocalEndpoint returns the cluster-local URL for the HTTPS receiver
func (r *HttpReceiver) ClusterLocalEndpoint() string {
	return fmt.Sprintf("https://%s.%s.svc.cluster.local:%d", r.Name, r.Service.Namespace, HttpReceiverPort)
}

// URL returns the service URL
func (r *HttpReceiver) URL() string {
	return r.ClusterLocalEndpoint()
}

// Namespace returns the namespace where the receiver is deployed
func (r *HttpReceiver) Namespace() string {
	if r.Deployment != nil {
		return r.Deployment.Namespace
	}
	if r.Service != nil {
		return r.Service.Namespace
	}
	return ""
}

// Delete removes the HTTP receiver resources
func (r *HttpReceiver) Delete() error {
	if r.Deployment == nil && r.Service == nil && r.ConfigMap == nil && r.Secret == nil {
		return nil
	}

	fmt.Printf("Cleaning up HTTPS receiver resources\n")
	var deleteErrors []error

	// Delete Service
	if r.Service != nil {
		fmt.Printf("  Deleting Service %s/%s\n", r.Service.Namespace, r.Service.Name)
		err := r.cc.K8sClient.CoreV1().Services(r.Service.Namespace).Delete(r.cc.Ctx, r.Service.Name, metav1.DeleteOptions{})
		if err != nil && !errors.IsNotFound(err) {
			deleteErrors = append(deleteErrors, fmt.Errorf("failed to delete Service: %w", err))
		}
	}

	// Delete Deployment
	if r.Deployment != nil {
		fmt.Printf("  Deleting Deployment %s/%s\n", r.Deployment.Namespace, r.Deployment.Name)
		var zeroGrace int64 = 0
		err := r.cc.K8sClient.AppsV1().Deployments(r.Deployment.Namespace).Delete(r.cc.Ctx, r.Deployment.Name, metav1.DeleteOptions{
			GracePeriodSeconds: &zeroGrace,
		})
		if err != nil && !errors.IsNotFound(err) {
			deleteErrors = append(deleteErrors, fmt.Errorf("failed to delete Deployment: %w", err))
		}
	}

	// Delete ConfigMap
	if r.ConfigMap != nil {
		fmt.Printf("  Deleting ConfigMap %s/%s\n", r.ConfigMap.Namespace, r.ConfigMap.Name)
		err := r.cc.K8sClient.CoreV1().ConfigMaps(r.ConfigMap.Namespace).Delete(r.cc.Ctx, r.ConfigMap.Name, metav1.DeleteOptions{})
		if err != nil && !errors.IsNotFound(err) {
			deleteErrors = append(deleteErrors, fmt.Errorf("failed to delete ConfigMap: %w", err))
		}
	}

	// Delete TLS Secret
	if r.Secret != nil {
		fmt.Printf("  Deleting Secret %s/%s\n", r.Secret.Namespace, r.Secret.Name)
		err := r.cc.K8sClient.CoreV1().Secrets(r.Secret.Namespace).Delete(r.cc.Ctx, r.Secret.Name, metav1.DeleteOptions{})
		if err != nil && !errors.IsNotFound(err) {
			deleteErrors = append(deleteErrors, fmt.Errorf("failed to delete Secret: %w", err))
		}
	}

	if len(deleteErrors) > 0 {
		return fmt.Errorf("delete encountered %d error(s): %v", len(deleteErrors), deleteErrors)
	}

	fmt.Println("  HTTPS receiver cleanup complete")
	return nil
}

// GetPodName returns the name of the receiver pod
func (r *HttpReceiver) GetPodName() (string, error) {
	pods, err := r.cc.K8sClient.CoreV1().Pods(r.Deployment.Namespace).List(r.cc.Ctx, metav1.ListOptions{
		LabelSelector: "app=" + r.Name + ",component=http-receiver",
	})
	if err != nil {
		return "", err
	}

	if len(pods.Items) == 0 {
		return "", fmt.Errorf("no pods found for receiver")
	}

	return pods.Items[0].Name, nil
}

// RunCommand executes a command in the receiver pod
func (r *HttpReceiver) RunCommand(cmd string, timeout time.Duration) (string, error) {
	podName, err := r.GetPodName()
	if err != nil {
		return "", err
	}

	// TODO: Implement actual pod exec
	// For now, this is a placeholder that returns an error
	// When implemented, use client-go's pod exec functionality
	_, _, _ = podName, cmd, timeout // Avoid unused variable errors

	return "", fmt.Errorf("RunCommand not yet implemented - needs pod exec")
}

// HasLogs checks if the receiver has received any logs
func (r *HttpReceiver) HasLogs(timeout time.Duration) (bool, error) {
	result, err := r.RunCommand("ls /tmp/container", timeout)
	if err != nil {
		return false, err
	}

	return result != "", nil
}

// boolPtr returns a pointer to a bool value
func boolPtr(b bool) *bool {
	return &b
}

// ConfigureOutput adds an HTTP output to the ClusterLogForwarder pointing to this receiver
func (r *HttpReceiver) ConfigureOutput(clf *obs.ClusterLogForwarder) error {
	if clf == nil {
		return fmt.Errorf("ClusterLogForwarder cannot be nil")
	}

	// Add HTTPS output to CLF spec with receiver URL and TLS configuration
	httpOutput := obs.OutputSpec{
		Name: string(obs.OutputTypeHTTP),
		Type: obs.OutputTypeHTTP,
		HTTP: &obs.HTTP{
			URLSpec: obs.URLSpec{
				URL: r.URL(), // HTTPS URL
			},
			Method: "POST",
		},
		TLS: &obs.OutputTLSSpec{
			InsecureSkipVerify: true, // Skip verification for self-signed certificate
		},
	}
	clf.Spec.Outputs = append(clf.Spec.Outputs, httpOutput)

	// Create or update pipeline to reference this output
	if len(clf.Spec.Pipelines) > 0 {
		// Pipeline exists - add output to first pipeline
		clf.Spec.Pipelines[0].OutputRefs = append(clf.Spec.Pipelines[0].OutputRefs, httpOutput.Name)
	} else {
		// No pipelines exist - create a default pipeline
		// Collect input refs from all defined inputs
		var inputRefs []string
		for _, input := range clf.Spec.Inputs {
			inputRefs = append(inputRefs, input.Name)
		}

		// Create pipeline connecting all inputs to this output
		pipeline := obs.PipelineSpec{
			Name:       "forward-to-" + httpOutput.Name,
			InputRefs:  inputRefs,
			OutputRefs: []string{httpOutput.Name},
		}
		clf.Spec.Pipelines = append(clf.Spec.Pipelines, pipeline)
	}

	return nil
}
