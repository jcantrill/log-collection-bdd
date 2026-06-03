package clusterlogforwarder

import (
	"fmt"

	obs "github.com/openshift/cluster-logging-operator/api/observability/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Note: serviceAccountName is now generated per-context for parallel execution
// See ClusterLogForwarderContext.serviceAccountName

var (
	// ClusterRoles defined by cluster-logging-operator
	roleFmt                              = "collect-%s-logs"
	ClusterRoleCollectApplicationLogs    = fmt.Sprintf(roleFmt, obs.InputTypeApplication)
	ClusterRoleCollectInfrastructureLogs = fmt.Sprintf(roleFmt, obs.InputTypeInfrastructure)
	ClusterRoleCollectAuditLogs          = fmt.Sprintf(roleFmt, obs.InputTypeAudit)
	ClusterRoleAllLogsWriter             = "logging-collector-logs-writer"
	ClusterRoleAllLogsReader             = "logging-collector-logs-reader"
)

// AuthorizationBuilder builds ServiceAccount with ClusterRoleBindings
type AuthorizationBuilder struct {
	cc        *ClusterLogForwarderContext
	namespace string
	saName    string
	roleNames []string
}

// BuildAuthorizationFor creates a new AuthorizationBuilder for the given ServiceAccount
func (cc *ClusterLogForwarderContext) BuildAuthorizationFor(namespace, saName string) *AuthorizationBuilder {
	return &AuthorizationBuilder{
		cc:        cc,
		namespace: namespace,
		saName:    saName,
		roleNames: []string{},
	}
}

// AllowClusterRole adds a ClusterRole to bind to the ServiceAccount
func (b *AuthorizationBuilder) AllowClusterRole(roleName string) *AuthorizationBuilder {
	b.roleNames = append(b.roleNames, roleName)
	return b
}

// Create creates the ServiceAccount and binds the specified ClusterRoles
func (b *AuthorizationBuilder) Create() (*corev1.ServiceAccount, error) {
	// Create ServiceAccount
	sa, err := b.cc.createServiceAccount(b.namespace, b.saName)
	if err != nil && !errors.IsAlreadyExists(err) {
		return nil, err
	}

	// Create ClusterRoleBindings for each specified ClusterRole
	for _, roleName := range b.roleNames {
		crbName := fmt.Sprintf("%s-%s-%s", roleName, sa.Namespace, sa.Name)
		crb := &rbacv1.ClusterRoleBinding{
			ObjectMeta: metav1.ObjectMeta{
				Name: crbName,
				Labels: map[string]string{
					"app":     "log-collection-bdd",
					"managed": "bdd-tests",
				},
			},
			RoleRef: rbacv1.RoleRef{
				APIGroup: "rbac.authorization.k8s.io",
				Kind:     "ClusterRole",
				Name:     roleName,
			},
			Subjects: []rbacv1.Subject{
				{
					Kind:      "ServiceAccount",
					Name:      sa.Name,
					Namespace: sa.Namespace,
				},
			},
		}

		if err := b.cc.createClusterRoleBinding(crb); err != nil {
			return nil, fmt.Errorf("failed to create ClusterRoleBinding %s: %w", crbName, err)
		}
	}

	return sa, nil
}

// createServiceAccount creates a ServiceAccount in the specified namespace
func (cc *ClusterLogForwarderContext) createServiceAccount(namespace, name string) (*corev1.ServiceAccount, error) {
	sa := &corev1.ServiceAccount{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
			Labels: map[string]string{
				"app":     "log-collection-bdd",
				"managed": "bdd-tests",
			},
		},
	}

	created, err := cc.K8sClient.CoreV1().ServiceAccounts(namespace).Create(cc.Ctx, sa, metav1.CreateOptions{})
	if err != nil {
		if errors.IsAlreadyExists(err) {
			// Get existing ServiceAccount
			return cc.K8sClient.CoreV1().ServiceAccounts(namespace).Get(cc.Ctx, name, metav1.GetOptions{})
		}
		return nil, err
	}

	return created, nil
}

// createClusterRoleBinding creates a ClusterRoleBinding
func (cc *ClusterLogForwarderContext) createClusterRoleBinding(crb *rbacv1.ClusterRoleBinding) error {
	_, err := cc.K8sClient.RbacV1().ClusterRoleBindings().Create(cc.Ctx, crb, metav1.CreateOptions{})
	if err != nil && !errors.IsAlreadyExists(err) {
		return err
	}
	return nil
}

// ensureServiceAccount creates a ServiceAccount with necessary ClusterRole bindings for BDD tests
// This uses the ClusterRoles defined by cluster-logging-operator
// Uses unique ServiceAccount name (derived from CLF name) to enable parallel execution
func (cc *ClusterLogForwarderContext) ensureServiceAccount() (*corev1.ServiceAccount, error) {
	saName := cc.getServiceAccountName()
	return cc.BuildAuthorizationFor(defaultNamespace, saName).
		AllowClusterRole(ClusterRoleCollectApplicationLogs).
		AllowClusterRole(ClusterRoleCollectInfrastructureLogs).
		AllowClusterRole(ClusterRoleCollectAuditLogs).
		AllowClusterRole(ClusterRoleAllLogsWriter).
		Create()
}

// cleanupServiceAccount removes the ServiceAccount and associated ClusterRoleBindings
func (cc *ClusterLogForwarderContext) cleanupServiceAccount() error {
	saName := cc.getServiceAccountName()
	fmt.Printf("Cleaning up ServiceAccount %s and associated ClusterRoleBindings\n", saName)

	// Delete ClusterRoleBindings
	roleNames := []string{
		ClusterRoleCollectApplicationLogs,
		ClusterRoleCollectInfrastructureLogs,
		ClusterRoleCollectAuditLogs,
		ClusterRoleAllLogsWriter,
	}

	for _, roleName := range roleNames {
		crbName := fmt.Sprintf("%s-%s-%s", roleName, defaultNamespace, saName)
		err := cc.K8sClient.RbacV1().ClusterRoleBindings().Delete(cc.Ctx, crbName, metav1.DeleteOptions{})
		if err != nil && !errors.IsNotFound(err) {
			return fmt.Errorf("failed to delete ClusterRoleBinding %s: %w", crbName, err)
		}
	}

	// Delete ServiceAccount
	err := cc.K8sClient.CoreV1().ServiceAccounts(defaultNamespace).Delete(cc.Ctx, saName, metav1.DeleteOptions{})
	if err != nil && !errors.IsNotFound(err) {
		return fmt.Errorf("failed to delete ServiceAccount: %w", err)
	}

	fmt.Printf("  ServiceAccount %s cleanup complete\n", saName)
	return nil
}
