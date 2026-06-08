package clusterlogforwarder

import (
	"fmt"
	"time"

	"github.com/cucumber/godog"
	obs "github.com/openshift/cluster-logging-operator/api/observability/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/yaml"
)

const (
	defaultNamespace = "openshift-logging"
)

func init() {
	// Register the observability API types with the scheme
	_ = obs.AddToScheme(scheme.Scheme)
}

// ClusterLogForwarder configuration steps

// aClusterLogForwarderWithDefaultConfiguration builds a ClusterLogForwarder with default configuration
// Note: This only builds the CLF structure - inputs are auto-configured based on workloads in iCreateTheClusterLogForwarder()
func (cc *ClusterLogForwarderContext) aClusterLogForwarderWithDefaultConfiguration() error {
	// Create ClusterLogForwarder without inputs - they'll be auto-configured based on deployed workloads
	cc.clf = &obs.ClusterLogForwarder{
		ObjectMeta: metav1.ObjectMeta{
			Name:      cc.clfName,
			Namespace: defaultNamespace,
			Labels: map[string]string{
				"app":     "log-collection-bdd",
				"managed": "bdd-tests",
			},
		},
		Spec: obs.ClusterLogForwarderSpec{
			Inputs: []obs.InputSpec{}, // Empty - will be populated by autoConfigureInputsFromWorkloads()
		},
	}

	return nil
}

// aClusterLogForwarderWithMaxMessageSize builds a ClusterLogForwarder spec with input tuning MaxMessageSize
// Note: This stores the tuning configuration - it will be applied to the appropriate input type
// (application or infrastructure) during auto-configuration based on deployed workloads
func (cc *ClusterLogForwarderContext) aClusterLogForwarderWithMaxMessageSize(maxBytes int) error {
	// Start with default configuration (empty inputs)
	if err := cc.aClusterLogForwarderWithDefaultConfiguration(); err != nil {
		return err
	}

	// Store the MaxMessageSize tuning in context for later application
	// The auto-configuration will apply this to the appropriate input type
	cc.inputTuning = &obs.ContainerInputTuningSpec{
		MaxMessageSize: resource.NewQuantity(int64(maxBytes), resource.BinarySI),
	}

	return nil
}

// aClusterLogForwarderCollectingLogs builds a ClusterLogForwarder collecting specific log types
// Note: This only builds the input spec - output is added in iCreateTheClusterLogForwarder()
func (cc *ClusterLogForwarderContext) aClusterLogForwarderCollectingLogs(logType string) error {
	// Start with default configuration
	if err := cc.aClusterLogForwarderWithDefaultConfiguration(); err != nil {
		return err
	}

	// If it's already application (default), we're done
	if logType == "application" {
		return nil
	}

	// Replace the application input with the requested log type
	var inputSpec obs.InputSpec

	switch logType {
	case "infrastructure":
		inputSpec = obs.InputSpec{
			Name:           string(obs.InputTypeInfrastructure),
			Type:           obs.InputTypeInfrastructure,
			Infrastructure: &obs.Infrastructure{},
		}
	case "audit":
		inputSpec = obs.InputSpec{
			Name:  string(obs.InputTypeAudit),
			Type:  obs.InputTypeAudit,
			Audit: &obs.Audit{},
		}
	default:
		return fmt.Errorf("unknown log type: %s (valid: application, infrastructure, audit)", logType)
	}

	// Replace the input
	cc.clf.Spec.Inputs = []obs.InputSpec{inputSpec}

	return nil
}

// iCreateTheClusterLogForwarder creates the ClusterLogForwarder CR in the cluster
// This creates receivers (if needed), ServiceAccount, binds ClusterRoles, then creates the CLF
// Inputs are auto-configured based on already-deployed workloads
func (cc *ClusterLogForwarderContext) iCreateTheClusterLogForwarder() error {
	fmt.Printf("🕐 Test started at: %s\n", time.Now().Format(time.RFC3339))

	if cc.clf == nil {
		return fmt.Errorf("no ClusterLogForwarder spec has been built - use a configuration step first")
	}

	// Step 1: Auto-configure inputs based on already-deployed log generators
	if err := cc.autoConfigureInputsFromWorkloads(); err != nil {
		return fmt.Errorf("failed to auto-configure inputs: %w", err)
	}

	// Step 2: Create receiver if needed and update CLF output URL
	if err := cc.ensureReceiver(); err != nil {
		return fmt.Errorf("failed to create receiver: %w", err)
	}

	// Step 3: Create ServiceAccount with ClusterRole bindings
	sa, err := cc.ensureServiceAccount()
	if err != nil {
		return fmt.Errorf("failed to create ServiceAccount: %w", err)
	}

	// Step 4: Associate ServiceAccount with CLF
	cc.clf.Spec.ServiceAccount = obs.ServiceAccount{
		Name: sa.Name,
	}

	// Step 5: Validate pipeline references all inputs
	if err := cc.validatePipelineInputs(); err != nil {
		return fmt.Errorf("pipeline validation failed: %w", err)
	}

	// Step 6: Create the ClusterLogForwarder
	return cc.createClusterLogForwarder(cc.clf)
}

// validatePipelineInputs ensures all pipelines reference all configured inputs
func (cc *ClusterLogForwarderContext) validatePipelineInputs() error {
	if len(cc.clf.Spec.Pipelines) == 0 {
		return fmt.Errorf("no pipelines defined - receiver configuration may have failed")
	}

	// Get all input names
	inputNames := make(map[string]bool)
	for _, input := range cc.clf.Spec.Inputs {
		inputNames[input.Name] = true
	}

	// Check each pipeline references all inputs
	for i, pipeline := range cc.clf.Spec.Pipelines {
		pipelineInputs := make(map[string]bool)
		for _, ref := range pipeline.InputRefs {
			pipelineInputs[ref] = true
		}

		// Find missing inputs
		var missing []string
		for inputName := range inputNames {
			if !pipelineInputs[inputName] {
				missing = append(missing, inputName)
			}
		}

		if len(missing) > 0 {
			return fmt.Errorf("pipeline[%d] '%s' missing input refs: %v (has: %v, expected: %v)",
				i, pipeline.Name, missing, pipeline.InputRefs, keys(inputNames))
		}
	}

	fmt.Printf("✓ Pipeline validation passed: all %d input(s) referenced\n", len(inputNames))
	return nil
}

// keys returns the keys of a map as a slice
func keys(m map[string]bool) []string {
	result := make([]string, 0, len(m))
	for k := range m {
		result = append(result, k)
	}
	return result
}

// autoConfigureInputsFromWorkloads automatically configures CLF inputs based on deployed log generators
// This creates individual inputs per generator, named after the generator and scoped to its namespace
func (cc *ClusterLogForwarderContext) autoConfigureInputsFromWorkloads() error {
	// Get deployed log generators
	generators := cc.workloadContext.GetLogGenerators()
	if len(generators) == 0 {
		// No log generators deployed yet - create a default application input
		// (will be replaced by auto-configuration when workloads are deployed)
		fmt.Println("No log generators deployed yet, creating default application input")
		defaultInput := obs.InputSpec{
			Name:        string(obs.InputTypeApplication),
			Type:        obs.InputTypeApplication,
			Application: &obs.Application{},
		}

		// Apply tuning if configured
		if cc.inputTuning != nil {
			defaultInput.Application.Tuning = cc.inputTuning
			fmt.Printf("  Applied tuning: MaxMessageSize=%s\n", cc.inputTuning.MaxMessageSize.String())
		}

		cc.clf.Spec.Inputs = []obs.InputSpec{defaultInput}
		return nil
	}

	// Build individual inputs for each generator
	var inputs []obs.InputSpec

	for _, gen := range generators {
		logType := cc.workloadContext.DetermineLogType(gen.Namespace)

		if logType == "application" {
			fmt.Printf("Adding application input '%s' for namespace %s\n", gen.Name, gen.Namespace)

			appInput := obs.InputSpec{
				Name: gen.Name,
				Type: obs.InputTypeApplication,
				Application: &obs.Application{
					Includes: []obs.NamespaceContainerSpec{
						{
							Namespace: gen.Namespace,
						},
					},
				},
			}

			// Apply tuning if configured
			if cc.inputTuning != nil {
				appInput.Application.Tuning = cc.inputTuning
				fmt.Printf("  Applied tuning: MaxMessageSize=%s\n", cc.inputTuning.MaxMessageSize.String())
			}

			inputs = append(inputs, appInput)
		} else {
			fmt.Printf("Adding infrastructure input '%s' for namespace %s\n", gen.Name, gen.Namespace)

			infraInput := obs.InputSpec{
				Name: gen.Name,
				Type: obs.InputTypeInfrastructure,
				Infrastructure: &obs.Infrastructure{
					Sources: []obs.InfrastructureSource{obs.InfrastructureSourceContainer},
				},
			}

			// Apply tuning if configured (infrastructure tuning wraps container tuning)
			if cc.inputTuning != nil {
				infraInput.Infrastructure.Tuning = &obs.InfrastructureInputTuningSpec{
					Container: cc.inputTuning,
				}
				fmt.Printf("  Applied tuning: MaxMessageSize=%s\n", cc.inputTuning.MaxMessageSize.String())
			}

			inputs = append(inputs, infraInput)
		}
	}

	// Update CLF inputs
	if len(inputs) > 0 {
		cc.clf.Spec.Inputs = inputs
		fmt.Printf("Auto-configured CLF with %d input(s)\n", len(inputs))
	}

	return nil
}

// ensureReceiver adds the output to the CLF spec using the receiver deployed in background
func (cc *ClusterLogForwarderContext) ensureReceiver() error {
	// Check if a receiver was deployed
	if cc.Receiver == nil {
		// No receiver deployed - this is fine for tests that don't use receivers
		return nil
	}

	// Let the receiver configure the CLF output
	return cc.Receiver.ConfigureOutput(cc.clf)
}

// createClusterLogForwarder creates a ClusterLogForwarder CR in the cluster and stores the reference
func (cc *ClusterLogForwarderContext) createClusterLogForwarder(clf *obs.ClusterLogForwarder) error {
	// Store the reference in context
	cc.clf = clf

	// Set TypeMeta for proper serialization
	clf.TypeMeta = metav1.TypeMeta{
		APIVersion: "observability.openshift.io/v1",
		Kind:       "ClusterLogForwarder",
	}

	// Marshal to JSON
	jsonBytes, err := runtime.Encode(scheme.Codecs.LegacyCodec(obs.GroupVersion), clf)
	if err != nil {
		// Dump CLF YAML on encode error
		if yamlBytes, yamlErr := yaml.Marshal(clf); yamlErr == nil {
			fmt.Printf("Failed to encode ClusterLogForwarder. YAML dump:\n%s\n", string(yamlBytes))
		}
		return fmt.Errorf("failed to encode CLF: %w", err)
	}

	// Use RESTClient to create the resource
	restClient := cc.K8sClient.CoreV1().RESTClient()

	result := restClient.Post().
		AbsPath("/apis/observability.openshift.io/v1/namespaces/" + defaultNamespace + "/clusterlogforwarders").
		Body(jsonBytes).
		Do(cc.Ctx)

	if err := result.Error(); err != nil {
		// Dump CLF YAML on creation error
		if yamlBytes, yamlErr := yaml.Marshal(clf); yamlErr == nil {
			fmt.Printf("Failed to create ClusterLogForwarder %s/%s. YAML dump:\n%s\n", defaultNamespace, cc.clfName, string(yamlBytes))
		}
		return fmt.Errorf("failed to create ClusterLogForwarder %s/%s: %w", defaultNamespace, cc.clfName, err)
	}

	return nil
}

// inputTuningMaxMessageSizeIsSetTo sets the MaxMessageSize on an existing ClusterLogForwarder spec
func (cc *ClusterLogForwarderContext) inputTuningMaxMessageSizeIsSetTo(maxBytes int) error {
	if cc.clf == nil {
		return fmt.Errorf("no ClusterLogForwarder spec has been built - use a configuration step first")
	}

	// Update the first application input's MaxMessageSize
	for i := range cc.clf.Spec.Inputs {
		if cc.clf.Spec.Inputs[i].Type == obs.InputTypeApplication && cc.clf.Spec.Inputs[i].Application != nil {
			if cc.clf.Spec.Inputs[i].Application.Tuning == nil {
				cc.clf.Spec.Inputs[i].Application.Tuning = &obs.ContainerInputTuningSpec{}
			}
			cc.clf.Spec.Inputs[i].Application.Tuning.MaxMessageSize = resource.NewQuantity(int64(maxBytes), resource.BinarySI)
			return nil
		}
	}

	return fmt.Errorf("no application input found in ClusterLogForwarder spec")
}

// aClusterLogForwarderWithInvalidPipeline builds a ClusterLogForwarder with a pipeline referencing a non-existent output
func (cc *ClusterLogForwarderContext) aClusterLogForwarderWithInvalidPipeline() error {
	// Start with default configuration
	if err := cc.aClusterLogForwarderWithDefaultConfiguration(); err != nil {
		return err
	}

	// Add a valid output (required by schema)
	cc.clf.Spec.Outputs = []obs.OutputSpec{
		{
			Name: "valid-output",
			Type: obs.OutputTypeHTTP,
			HTTP: &obs.HTTP{
				URLSpec: obs.URLSpec{
					URL: "http://example.com",
				},
			},
		},
	}

	// Add a pipeline that references a non-existent output
	// This will cause validation to fail and Ready condition to be false
	cc.clf.Spec.Pipelines = []obs.PipelineSpec{
		{
			Name:       "invalid-pipeline",
			InputRefs:  []string{string(obs.InputTypeApplication)},
			OutputRefs: []string{"non-existent-output"}, // This output doesn't exist
		},
	}

	return nil
}

// aClusterLogForwarderIsCollectingLogs verifies that a ClusterLogForwarder is actively collecting logs
func (cc *ClusterLogForwarderContext) aClusterLogForwarderIsCollectingLogs() error {
	// TODO: Verify CLF is actively collecting logs
	return godog.ErrPending
}
